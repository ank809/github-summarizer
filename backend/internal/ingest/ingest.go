// Package ingest reads a repository and writes its memory: one note per module,
// an overview, an index, and a file tree, all as Markdown under memory/<id>/.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github-summariser/internal/config"
	"github-summariser/internal/llm"
	"github-summariser/internal/memory"
	"github-summariser/internal/repo"
)

type Ingester struct {
	cfg   config.Config
	store *memory.Store
	llm   *llm.Client

	mu   sync.Mutex
	jobs map[string]*job
}

type job struct {
	mu     sync.Mutex
	meta   *memory.Meta
	cancel context.CancelFunc
}

func New(cfg config.Config, store *memory.Store, client *llm.Client) *Ingester {
	return &Ingester{cfg: cfg, store: store, llm: client, jobs: map[string]*job{}}
}

// RecoverInterrupted marks reads that were cut off by a server restart as failed.
func (in *Ingester) RecoverInterrupted() {
	metas, err := in.store.List()
	if err != nil {
		return
	}
	for _, m := range metas {
		if m.Status.Busy() {
			m.Status = memory.StatusFailed
			m.Error = "Reading stopped because the backend restarted. Read the repository again to finish."
			m.Logf("Interrupted by a backend restart")
			in.store.SaveMeta(m)
		}
	}
}

// Snapshot returns the live state of a running job, if there is one.
func (in *Ingester) Snapshot(id string) (*memory.Meta, bool) {
	in.mu.Lock()
	j := in.jobs[id]
	in.mu.Unlock()
	if j == nil {
		return nil, false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.meta.Clone(), true
}

func (in *Ingester) Running(id string) bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.jobs[id] != nil
}

func (in *Ingester) Cancel(id string) {
	in.mu.Lock()
	j := in.jobs[id]
	in.mu.Unlock()
	if j != nil {
		j.cancel()
	}
}

// Start begins reading ref unless it is already being read, or already read and refresh is false.
func (in *Ingester) Start(ref repo.Ref, refresh bool) (*memory.Meta, error) {
	if !in.llm.HasKey {
		return nil, llm.ErrNoKey
	}
	id := ref.ID()
	in.mu.Lock()
	defer in.mu.Unlock()
	if j := in.jobs[id]; j != nil {
		j.mu.Lock()
		defer j.mu.Unlock()
		return j.meta.Clone(), nil
	}
	existing, err := in.store.LoadMeta(id)
	if err == nil && existing.Status == memory.StatusReady && !refresh {
		return existing, nil
	}

	now := time.Now().UTC()
	meta := &memory.Meta{
		ID:        id,
		Owner:     ref.Owner,
		Name:      ref.Name,
		FullName:  ref.FullName(),
		URL:       ref.HTMLURL(),
		Branch:    ref.Branch,
		Status:    memory.StatusQueued,
		Model:     in.llm.Model,
		CreatedAt: now,
		Notes:     []memory.NoteInfo{},
		Log:       []memory.LogEntry{},
	}
	if existing != nil {
		meta.CreatedAt = existing.CreatedAt
		if ref.Branch == "" {
			meta.Branch = existing.Branch
		}
	}
	meta.Logf("Queued %s", ref.FullName())
	if err := in.store.SaveMeta(meta); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	j := &job{meta: meta, cancel: cancel}
	in.jobs[id] = j
	go func() {
		defer func() {
			cancel()
			in.mu.Lock()
			delete(in.jobs, id)
			in.mu.Unlock()
		}()
		defer func() {
			if r := recover(); r != nil {
				log.Printf("ingest %s panicked: %v", id, r)
				j.update(in.store, func(m *memory.Meta) {
					m.Status = memory.StatusFailed
					m.Error = fmt.Sprintf("Unexpected error while reading: %v", r)
				})
			}
		}()
		in.run(ctx, j, ref)
	}()
	return meta.Clone(), nil
}

func (j *job) update(store *memory.Store, fn func(m *memory.Meta)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	fn(j.meta)
	if err := store.SaveMeta(j.meta); err != nil {
		log.Printf("save meta %s: %v", j.meta.ID, err)
	}
}

func (in *Ingester) fail(j *job, msg string) {
	j.update(in.store, func(m *memory.Meta) {
		m.Status = memory.StatusFailed
		m.Error = msg
		m.Logf("Stopped: %s", msg)
	})
}

func (in *Ingester) run(ctx context.Context, j *job, ref repo.Ref) {
	id := ref.ID()

	// 1. GitHub metadata and clone.
	j.update(in.store, func(m *memory.Meta) {
		m.Status = memory.StatusCloning
		m.Logf("Looking up %s on GitHub", ref.FullName())
	})
	info, err := repo.FetchInfo(ctx, ref, in.cfg.GitHubToken)
	if errors.Is(err, repo.ErrNotFound) {
		in.fail(j, fmt.Sprintf("GitHub has no public repository called %s. Check the spelling, or whether it's private.", ref.FullName()))
		return
	}
	if info != nil {
		if info.Private {
			in.fail(j, "This repository is private. Only public repositories can be read.")
			return
		}
		if parts := strings.SplitN(info.FullName, "/", 2); len(parts) == 2 {
			ref.Owner, ref.Name = parts[0], parts[1]
		}
		j.update(in.store, func(m *memory.Meta) {
			m.Owner, m.Name, m.FullName, m.URL = ref.Owner, ref.Name, ref.FullName(), ref.HTMLURL()
			m.Description = info.Description
			m.Stars = info.Stars
			m.Language = info.Language
		})
	}
	j.update(in.store, func(m *memory.Meta) { m.Logf("Downloading the latest commit") })
	cloneDir := filepath.Join(in.cfg.ReposDir, id)
	commit, branch, err := repo.Clone(ctx, ref, cloneDir)
	if err != nil {
		in.fail(j, err.Error())
		return
	}
	j.update(in.store, func(m *memory.Meta) {
		m.Commit, m.Branch = commit, branch
		m.Logf("Downloaded %s at %s", branch, shortSHA(commit))
	})

	// 2. Scan.
	j.update(in.store, func(m *memory.Meta) {
		m.Status = memory.StatusScanning
		m.Logf("Scanning files")
	})
	scan, err := repo.Scan(cloneDir, in.cfg.MaxFileBytes, in.cfg.MaxAnalyzeBytes)
	if err != nil {
		in.fail(j, "Couldn't scan the checkout: "+err.Error())
		return
	}
	if len(scan.Analyzed) == 0 {
		in.fail(j, "This repository has no readable text files.")
		return
	}
	var analyzedBytes int64
	for _, f := range scan.Analyzed {
		analyzedBytes += f.Size
	}
	overBudget := 0
	for _, f := range scan.Files {
		if f.SkipReason == "over budget" {
			overBudget++
		}
	}
	chunks := repo.PlanChunks(scan.Analyzed, in.cfg.ChunkBytes)
	sort.SliceStable(chunks, func(a, b int) bool { return chunks[a].Paths[0] < chunks[b].Paths[0] })

	if err := in.store.ResetNotes(id); err != nil {
		in.fail(j, "Couldn't clear old notes: "+err.Error())
		return
	}
	treeDoc := fmt.Sprintf("# File tree of %s\n\nCommit `%s` on `%s`. %d files; %d were read in full while indexing. Files marked \"not read\" can still be opened on request.\n\n%s",
		ref.FullName(), shortSHA(commit), branch, len(scan.Files), len(scan.Analyzed), repo.TreeMarkdown(scan.Files))
	if err := in.store.WriteNote(id, "FILE_TREE.md", treeDoc); err != nil {
		in.fail(j, "Couldn't write notes to disk: "+err.Error())
		return
	}

	j.update(in.store, func(m *memory.Meta) {
		m.Stats = memory.Stats{
			Files:         len(scan.Files),
			Analyzed:      len(scan.Analyzed),
			Skipped:       len(scan.Files) - len(scan.Analyzed),
			Bytes:         scan.TotalBytes,
			AnalyzedBytes: analyzedBytes,
			Lines:         scan.TotalLines,
			Languages:     scan.Languages,
		}
		m.Notes = []memory.NoteInfo{
			{Path: "OVERVIEW.md", Title: "Overview", Kind: "overview", Status: "pending"},
			{Path: "INDEX.md", Title: "Index", Kind: "index", Status: "pending"},
			{Path: "FILE_TREE.md", Title: "File tree", Kind: "tree", Status: "done", Summary: "Every file in the repository, marking which were read in full."},
		}
		for _, c := range chunks {
			m.Notes = append(m.Notes, memory.NoteInfo{
				Path: "modules/" + c.Slug + ".md", Title: c.Label, Kind: "module",
				Covers: c.Paths, Files: len(c.Files), Status: "pending",
			})
		}
		m.Progress = memory.Progress{NotesTotal: len(chunks) + 1}
		m.Logf("Found %d files; reading %d (%s) in %d groups", len(scan.Files), len(scan.Analyzed), humanBytes(analyzedBytes), len(chunks))
		if overBudget > 0 {
			m.Logf("%d lower-priority files were left out of indexing to stay within the size budget", overBudget)
		}
		m.Status = memory.StatusWriting
	})

	// 3. One note per chunk, in parallel.
	layout := repo.Layout(scan.Files)
	description := ""
	if info != nil {
		description = info.Description
	}
	noteCtx, stopNotes := context.WithCancel(ctx)
	defer stopNotes()
	var fatalOnce sync.Once
	var fatalErr error
	sem := make(chan struct{}, in.cfg.Concurrency)
	var wg sync.WaitGroup
	bodies := make([]string, len(chunks))
	failed := 0
	var failedMu sync.Mutex

	for i, c := range chunks {
		wg.Add(1)
		go func(i int, c *repo.Chunk) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-noteCtx.Done():
				return
			}
			defer func() { <-sem }()
			notePath := "modules/" + c.Slug + ".md"
			j.update(in.store, func(m *memory.Meta) { setNoteStatus(m, notePath, "writing", "") })

			summary, body, usage, err := in.writeModuleNote(noteCtx, ref, description, layout, c)
			j.update(in.store, func(m *memory.Meta) { m.Usage.Add(usage) })
			if err != nil {
				if llm.Fatal(err) {
					fatalOnce.Do(func() { fatalErr = err; stopNotes() })
					return
				}
				failedMu.Lock()
				failed++
				failedMu.Unlock()
				msg := llm.Describe(err)
				in.store.WriteNote(id, notePath, fmt.Sprintf("# %s\n\nThis note couldn't be written: %s\n\nAsk about these files in chat and the assistant will read the source directly.\n", c.Label, msg))
				j.update(in.store, func(m *memory.Meta) {
					setNoteStatus(m, notePath, "failed", "")
					m.Progress.NotesDone++
					m.Logf("Couldn't write the note for %s: %s", c.Label, msg)
				})
				return
			}
			doc := renderModuleNote(c, summary, body)
			if err := in.store.WriteNote(id, notePath, doc); err != nil {
				fatalOnce.Do(func() { fatalErr = err; stopNotes() })
				return
			}
			bodies[i] = doc
			j.update(in.store, func(m *memory.Meta) {
				setNoteStatus(m, notePath, "done", summary)
				m.Progress.NotesDone++
				m.Logf("Wrote notes for %s", c.Label)
			})
		}(i, c)
	}
	wg.Wait()
	if fatalErr != nil {
		in.fail(j, llm.Describe(fatalErr))
		return
	}
	if ctx.Err() != nil {
		in.fail(j, "Stopped.")
		return
	}
	if failed == len(chunks) {
		in.fail(j, "None of the module notes could be written. Check the backend log for details.")
		return
	}

	// 4. Overview and suggested questions.
	j.update(in.store, func(m *memory.Meta) {
		m.Status = memory.StatusOverview
		setNoteStatus(m, "OVERVIEW.md", "writing", "")
		m.Logf("Writing the overview")
	})
	overview, usage, err := in.writeOverview(ctx, ref, description, layout, scan, bodies)
	j.update(in.store, func(m *memory.Meta) { m.Usage.Add(usage) })
	if err != nil {
		in.fail(j, "Couldn't write the overview: "+llm.Describe(err))
		return
	}
	overviewDoc := fmt.Sprintf("# %s overview\n\n%s\n", ref.FullName(), strings.TrimSpace(overview))
	if err := in.store.WriteNote(id, "OVERVIEW.md", overviewDoc); err != nil {
		in.fail(j, "Couldn't write notes to disk: "+err.Error())
		return
	}
	j.update(in.store, func(m *memory.Meta) {
		setNoteStatus(m, "OVERVIEW.md", "done", "What the project is, how it's built, and where to start reading.")
		m.Progress.NotesDone++
	})

	questions, usage, err := in.suggestQuestions(ctx, ref, overview)
	j.update(in.store, func(m *memory.Meta) { m.Usage.Add(usage) })
	if err != nil {
		j.update(in.store, func(m *memory.Meta) { m.Logf("Skipped suggested questions: %s", llm.Describe(err)) })
	}

	// 5. Index.
	j.update(in.store, func(m *memory.Meta) {
		m.SuggestedQuestions = questions
		setNoteStatus(m, "INDEX.md", "done", "Every note in this memory and what it covers.")
		if err := in.store.WriteNote(id, "INDEX.md", renderIndex(m)); err != nil {
			m.Logf("Couldn't write INDEX.md: %v", err)
		}
		now := time.Now().UTC()
		m.CompletedAt = &now
		m.Status = memory.StatusReady
		m.Error = ""
		m.Logf("Finished. %d notes saved to memory/%s", len(m.Notes), id)
	})
}

func setNoteStatus(m *memory.Meta, p, status, summary string) {
	for i := range m.Notes {
		if m.Notes[i].Path == p {
			m.Notes[i].Status = status
			if summary != "" {
				m.Notes[i].Summary = summary
			}
			return
		}
	}
}

func (in *Ingester) writeModuleNote(ctx context.Context, ref repo.Ref, description, layout string, c *repo.Chunk) (summary, body string, usage memory.Usage, err error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Repository: %s\n", ref.FullName())
	if description != "" {
		fmt.Fprintf(&b, "Description: %s\n", description)
	}
	fmt.Fprintf(&b, "\nRepository layout:\n%s\n", layout)
	fmt.Fprintf(&b, "Write the note for: %s (%d files)\n\n<files>\n", c.Label, len(c.Files))
	for _, f := range c.Files {
		fmt.Fprintf(&b, "<file path=%q lines=\"%d\">\n%s\n</file>\n", f.Path, f.Lines, f.Content)
	}
	b.WriteString("</files>")

	msg, err := in.llm.Stream(ctx, anthropic.BetaMessageNewParams{
		MaxTokens:    32000,
		System:       []anthropic.BetaTextBlockParam{{Text: moduleSystemPrompt}},
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortMedium},
		Messages:     []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(b.String()))},
	}, llm.Callbacks{})
	if err != nil {
		return "", "", usage, err
	}
	usage = llm.UsageOf(msg)
	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return "", "", usage, errors.New("the model declined to describe these files")
	}
	text := strings.TrimSpace(llm.Text(msg))
	if text == "" {
		return "", "", usage, errors.New("the model returned an empty note")
	}
	summary, body = splitSummary(text)
	return summary, body, usage, nil
}

func splitSummary(text string) (summary, body string) {
	first, rest, _ := strings.Cut(text, "\n")
	first = strings.TrimSpace(first)
	for _, prefix := range []string{"Summary:", "**Summary:**", "**Summary**:"} {
		if strings.HasPrefix(first, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(first, prefix)), strings.TrimSpace(rest)
		}
	}
	return "", text
}

func renderModuleNote(c *repo.Chunk, summary, body string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", c.Label)
	if summary != "" {
		fmt.Fprintf(&b, "> %s\n\n", summary)
	}
	covers := make([]string, len(c.Paths))
	for i, p := range c.Paths {
		covers[i] = "`" + p + "`"
	}
	fmt.Fprintf(&b, "**Covers:** %s  \n**Files read:** %d\n\n", strings.Join(covers, ", "), len(c.Files))
	b.WriteString(body)
	b.WriteString("\n\n<details><summary>Files in this note</summary>\n\n")
	for _, f := range c.Files {
		fmt.Fprintf(&b, "- `%s` (%d lines)\n", f.Path, f.Lines)
	}
	b.WriteString("\n</details>\n")
	return b.String()
}

func (in *Ingester) writeOverview(ctx context.Context, ref repo.Ref, description, layout string, scan *repo.ScanResult, notes []string) (string, memory.Usage, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "Repository: %s\n", ref.FullName())
	if description != "" {
		fmt.Fprintf(&b, "Description: %s\n", description)
	}
	langs := make([]string, 0, len(scan.Languages))
	for i, l := range scan.Languages {
		if i == 8 {
			break
		}
		langs = append(langs, fmt.Sprintf("%s (%d files)", l.Lang, l.Files))
	}
	fmt.Fprintf(&b, "Languages: %s\nFiles: %d total, %d read\n\n", strings.Join(langs, ", "), len(scan.Files), len(scan.Analyzed))
	fmt.Fprintf(&b, "<layout>\n%s</layout>\n\n", layout)
	for _, f := range scan.Analyzed {
		base := path.Base(f.Path)
		isReadme := strings.HasPrefix(strings.ToLower(base), "readme") && path.Dir(f.Path) == "."
		isManifest := path.Dir(f.Path) == "." && isManifestName(base)
		if isReadme || isManifest {
			fmt.Fprintf(&b, "<file path=%q>\n%s\n</file>\n\n", f.Path, f.Content)
		}
	}
	b.WriteString("<module_notes>\n")
	for _, n := range notes {
		if n != "" {
			b.WriteString(n)
			b.WriteString("\n\n---\n\n")
		}
	}
	b.WriteString("</module_notes>")

	msg, err := in.llm.Stream(ctx, anthropic.BetaMessageNewParams{
		MaxTokens:    64000,
		System:       []anthropic.BetaTextBlockParam{{Text: overviewSystemPrompt}},
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortHigh},
		Messages:     []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(b.String()))},
	}, llm.Callbacks{})
	if err != nil {
		return "", memory.Usage{}, err
	}
	usage := llm.UsageOf(msg)
	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return "", usage, errors.New("the model declined to write the overview")
	}
	text := strings.TrimSpace(llm.Text(msg))
	if text == "" {
		return "", usage, errors.New("the model returned an empty overview")
	}
	return text, usage, nil
}

func (in *Ingester) suggestQuestions(ctx context.Context, ref repo.Ref, overview string) ([]string, memory.Usage, error) {
	msg, err := in.llm.Stream(ctx, anthropic.BetaMessageNewParams{
		MaxTokens:    4000,
		System:       []anthropic.BetaTextBlockParam{{Text: questionsSystemPrompt}},
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortLow},
		Messages: []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(
			fmt.Sprintf("Repository: %s\n\n<overview>\n%s\n</overview>", ref.FullName(), overview)))},
	}, llm.Callbacks{})
	if err != nil {
		return nil, memory.Usage{}, err
	}
	var out []string
	for _, line := range strings.Split(llm.Text(msg), "\n") {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "-*0123456789.) "))
		if len(line) > 8 && strings.HasSuffix(line, "?") {
			out = append(out, line)
		}
		if len(out) == 5 {
			break
		}
	}
	return out, llm.UsageOf(msg), nil
}

func isManifestName(name string) bool {
	switch name {
	case "package.json", "go.mod", "Cargo.toml", "pyproject.toml", "setup.py", "setup.cfg", "requirements.txt",
		"Gemfile", "pom.xml", "build.gradle", "build.gradle.kts", "Makefile", "Dockerfile", "docker-compose.yml",
		"docker-compose.yaml", "compose.yml", "compose.yaml", "mix.exs", "composer.json", "pubspec.yaml",
		"deno.json", "Package.swift", "justfile", "CMakeLists.txt":
		return true
	}
	return false
}

func renderIndex(m *memory.Meta) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Memory index for %s\n\n", m.FullName)
	fmt.Fprintf(&b, "Source: %s  \nCommit: `%s` on `%s`  \nRead: %s  \nFiles: %d total, %d read while indexing\n\n",
		m.URL, shortSHA(m.Commit), m.Branch, time.Now().UTC().Format("2006-01-02 15:04 MST"), m.Stats.Files, m.Stats.Analyzed)
	b.WriteString("Start with `OVERVIEW.md` for the big picture, open a module note for detail, and use `FILE_TREE.md` to find any file. Notes summarise the code; the source is the final word.\n\n")
	b.WriteString("## Notes\n\n| Note | Covers | Summary |\n|---|---|---|\n")
	for _, n := range m.Notes {
		covers := ""
		if len(n.Covers) > 0 {
			parts := make([]string, len(n.Covers))
			for i, c := range n.Covers {
				if c == "." {
					c = "whole repository"
				}
				parts[i] = "`" + c + "`"
			}
			covers = strings.Join(parts, ", ")
		}
		summary := strings.ReplaceAll(n.Summary, "|", "\\|")
		if n.Status == "failed" {
			summary = "_Not written; read the source directly._"
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", n.Path, covers, summary)
	}
	if len(m.SuggestedQuestions) > 0 {
		b.WriteString("\n## Good first questions\n\n")
		for _, q := range m.SuggestedQuestions {
			fmt.Fprintf(&b, "- %s\n", q)
		}
	}
	return b.String()
}

func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
