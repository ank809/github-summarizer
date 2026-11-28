package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github-summariser/internal/memory"
)

const (
	maxReadLines     = 600
	maxListEntries   = 400
	maxSearchResults = 120
)

func toolDefs() []anthropic.BetaToolUnionParam {
	def := func(name, desc string, props map[string]any, required []string) anthropic.BetaToolUnionParam {
		return anthropic.BetaToolUnionParam{OfTool: &anthropic.BetaToolParam{
			Name:                name,
			Description:         anthropic.String(desc),
			EagerInputStreaming: anthropic.Bool(true),
			InputSchema:         anthropic.BetaToolInputSchemaParam{Properties: props, Required: required},
		}}
	}
	return []anthropic.BetaToolUnionParam{
		def("read_note",
			"Read one note from this repository's memory. Paths come from the memory index, e.g. OVERVIEW.md, FILE_TREE.md, or modules/<name>.md. Module notes describe a directory's files, exports, and how it connects to the rest of the code.",
			map[string]any{"path": map[string]any{"type": "string", "description": "Note path relative to the memory folder, e.g. modules/src--server.md"}},
			[]string{"path"}),
		def("list_files",
			"List files and directories in the repository checkout. Use it to explore structure beyond the notes.",
			map[string]any{
				"path":  map[string]any{"type": "string", "description": "Directory relative to the repository root. Use \".\" for the root."},
				"depth": map[string]any{"type": "integer", "description": "How many levels to descend, 1-4. Defaults to 1."},
			},
			[]string{"path"}),
		def("read_file",
			fmt.Sprintf("Read a source file from the repository with line numbers. Returns at most %d lines per call; request a range for long files.", maxReadLines),
			map[string]any{
				"path":       map[string]any{"type": "string", "description": "File path relative to the repository root."},
				"start_line": map[string]any{"type": "integer", "description": "First line to return (1-based). Defaults to 1."},
				"end_line":   map[string]any{"type": "integer", "description": "Last line to return, inclusive."},
			},
			[]string{"path"}),
		def("search_code",
			"Search the repository's tracked files (git grep). Returns matching lines as path:line: text. Use it to find definitions, usages, config keys, and strings.",
			map[string]any{
				"query":          map[string]any{"type": "string", "description": "Text to find. Treated literally unless regex is true."},
				"regex":          map[string]any{"type": "boolean", "description": "Treat query as a POSIX extended regular expression."},
				"path":           map[string]any{"type": "string", "description": "Limit the search to this file or directory (relative to the repository root)."},
				"case_sensitive": map[string]any{"type": "boolean", "description": "Match case exactly. Defaults to false."},
			},
			[]string{"query"}),
	}
}

type toolEnv struct {
	repoID  string
	repoDir string
	store   *memory.Store
	ensure  func(ctx context.Context) error
}

type toolOutcome struct {
	Content string
	Summary string
	IsError bool
}

func invalid(raw string) toolOutcome {
	b, _ := json.Marshal(map[string]string{"INVALID_JSON": raw})
	return toolOutcome{Content: string(b), Summary: "Tool input was malformed", IsError: true}
}

func failed(summary string, err error) toolOutcome {
	return toolOutcome{Content: "Error: " + err.Error(), Summary: summary, IsError: true}
}

// run validates the raw tool input before executing anything: with eager input
// streaming the API no longer validates it, and a tolerant parse can be truncated.
func (e *toolEnv) run(ctx context.Context, name, raw string) toolOutcome {
	dec := func(v any) bool {
		d := json.NewDecoder(strings.NewReader(raw))
		d.DisallowUnknownFields()
		return d.Decode(v) == nil
	}
	switch name {
	case "read_note":
		var in struct {
			Path string `json:"path"`
		}
		if !dec(&in) || strings.TrimSpace(in.Path) == "" {
			return invalid(raw)
		}
		return e.readNote(in.Path)
	case "list_files":
		var in struct {
			Path  string `json:"path"`
			Depth int    `json:"depth"`
		}
		if !dec(&in) {
			return invalid(raw)
		}
		return e.listFiles(ctx, in.Path, in.Depth)
	case "read_file":
		var in struct {
			Path      string `json:"path"`
			StartLine int    `json:"start_line"`
			EndLine   int    `json:"end_line"`
		}
		if !dec(&in) || strings.TrimSpace(in.Path) == "" {
			return invalid(raw)
		}
		return e.readFile(ctx, in.Path, in.StartLine, in.EndLine)
	case "search_code":
		var in struct {
			Query         string `json:"query"`
			Regex         bool   `json:"regex"`
			Path          string `json:"path"`
			CaseSensitive bool   `json:"case_sensitive"`
		}
		if !dec(&in) || in.Query == "" {
			return invalid(raw)
		}
		return e.searchCode(ctx, in.Query, in.Regex, in.Path, in.CaseSensitive)
	}
	return toolOutcome{Content: "Error: unknown tool " + name, Summary: "Unknown tool " + name, IsError: true}
}

func (e *toolEnv) readNote(p string) toolOutcome {
	content, err := e.store.ReadNote(e.repoID, p)
	if errors.Is(err, memory.ErrNotFound) {
		return failed("Note "+p+" doesn't exist", fmt.Errorf("no note at %s; see the memory index for valid paths", p))
	}
	if err != nil {
		return failed("Couldn't read note "+p, err)
	}
	return toolOutcome{Content: content, Summary: "Read note " + p}
}

// resolve confines a model-supplied path to the checkout, following symlinks.
func (e *toolEnv) resolve(p string) (string, string, error) {
	clean := path.Clean("/" + strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"))
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" {
		rel = "."
	}
	full := filepath.Join(e.repoDir, filepath.FromSlash(rel))
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", rel, fmt.Errorf("%s doesn't exist in the repository", rel)
		}
		return "", rel, err
	}
	root, err := filepath.EvalSymlinks(e.repoDir)
	if err != nil {
		return "", rel, err
	}
	if r, err := filepath.Rel(root, real); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", rel, fmt.Errorf("%s points outside the repository", rel)
	}
	if rel == ".git" || strings.HasPrefix(rel, ".git/") {
		return "", rel, errors.New("the .git directory isn't available")
	}
	return real, rel, nil
}

func (e *toolEnv) listFiles(ctx context.Context, p string, depth int) toolOutcome {
	if err := e.ensure(ctx); err != nil {
		return failed("Source code unavailable", err)
	}
	if strings.TrimSpace(p) == "" {
		p = "."
	}
	if depth < 1 {
		depth = 1
	}
	if depth > 4 {
		depth = 4
	}
	full, rel, err := e.resolve(p)
	if err != nil {
		return failed("Couldn't list "+p, err)
	}
	info, err := os.Stat(full)
	if err != nil {
		return failed("Couldn't list "+rel, err)
	}
	if !info.IsDir() {
		return failed("Couldn't list "+rel, fmt.Errorf("%s is a file; use read_file", rel))
	}
	var lines []string
	truncated := false
	var walk func(dir, prefix string, level int)
	walk = func(dir, prefix string, level int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].IsDir() != entries[j].IsDir() {
				return entries[i].IsDir()
			}
			return entries[i].Name() < entries[j].Name()
		})
		for _, en := range entries {
			if en.Name() == ".git" {
				continue
			}
			if len(lines) >= maxListEntries {
				truncated = true
				return
			}
			if en.IsDir() {
				lines = append(lines, fmt.Sprintf("%s%s/", prefix, en.Name()))
				if level < depth {
					walk(filepath.Join(dir, en.Name()), prefix+"  ", level+1)
				}
				continue
			}
			size := ""
			if fi, err := en.Info(); err == nil {
				size = fmt.Sprintf(" (%s)", sizeLabel(fi.Size()))
			}
			lines = append(lines, fmt.Sprintf("%s%s%s", prefix, en.Name(), size))
		}
	}
	walk(full, "", 1)
	out := strings.Join(lines, "\n")
	if out == "" {
		out = "(empty directory)"
	}
	if truncated {
		out += fmt.Sprintf("\n... stopped after %d entries; list a subdirectory for more.", maxListEntries)
	}
	return toolOutcome{Content: out, Summary: "Listed " + displayPath(rel)}
}

func (e *toolEnv) readFile(ctx context.Context, p string, start, end int) toolOutcome {
	if err := e.ensure(ctx); err != nil {
		return failed("Source code unavailable", err)
	}
	full, rel, err := e.resolve(p)
	if err != nil {
		return failed("Couldn't open "+p, err)
	}
	info, err := os.Stat(full)
	if err != nil {
		return failed("Couldn't open "+rel, err)
	}
	if info.IsDir() {
		return failed("Couldn't open "+rel, fmt.Errorf("%s is a directory; use list_files", rel))
	}
	if info.Size() > 5*1024*1024 {
		return failed("Couldn't open "+rel, fmt.Errorf("%s is %s, too large to read", rel, sizeLabel(info.Size())))
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return failed("Couldn't open "+rel, err)
	}
	probe := data
	if len(probe) > 8000 {
		probe = probe[:8000]
	}
	if bytes.IndexByte(probe, 0) >= 0 || !utf8.Valid(data) {
		return failed("Couldn't open "+rel, fmt.Errorf("%s is a binary file", rel))
	}
	lines := strings.Split(string(data), "\n")
	total := len(lines)
	if start < 1 {
		start = 1
	}
	if start > total {
		return failed("Couldn't read "+rel, fmt.Errorf("%s has only %d lines", rel, total))
	}
	if end < start || end > total {
		end = total
	}
	more := ""
	if end-start+1 > maxReadLines {
		end = start + maxReadLines - 1
		more = fmt.Sprintf("\n... showing lines %d-%d of %d. Call read_file again with start_line=%d for more.", start, end, total, end+1)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%d lines total)\n", rel, total)
	for i := start; i <= end; i++ {
		line := lines[i-1]
		if len(line) > 2000 {
			line = line[:2000] + " …[line truncated]"
		}
		fmt.Fprintf(&b, "%5d  %s\n", i, line)
	}
	b.WriteString(more)
	summary := fmt.Sprintf("Read %s lines %d-%d", rel, start, end)
	if start == 1 && end == total {
		summary = "Read " + rel
	}
	return toolOutcome{Content: b.String(), Summary: summary}
}

func (e *toolEnv) searchCode(ctx context.Context, query string, regex bool, p string, caseSensitive bool) toolOutcome {
	if err := e.ensure(ctx); err != nil {
		return failed("Source code unavailable", err)
	}
	args := []string{"grep", "-n", "-I", "--no-color", "--full-name"}
	if !caseSensitive {
		args = append(args, "-i")
	}
	if regex {
		args = append(args, "-E")
	} else {
		args = append(args, "-F")
	}
	args = append(args, "-e", query, "--")
	scope := "."
	if strings.TrimSpace(p) != "" {
		_, rel, err := e.resolve(p)
		if err != nil {
			return failed(fmt.Sprintf("Couldn't search %q", query), err)
		}
		scope = rel
	}
	args = append(args, scope)

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = e.repoDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return toolOutcome{Content: "No matches.", Summary: fmt.Sprintf("Searched for %q: no matches", query)}
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return failed(fmt.Sprintf("Search for %q failed", query), errors.New(msg))
	}
	all := strings.Split(strings.TrimRight(stdout.String(), "\n"), "\n")
	shown := all
	if len(shown) > maxSearchResults {
		shown = shown[:maxSearchResults]
	}
	for i, l := range shown {
		if len(l) > 300 {
			shown[i] = l[:300] + " …"
		}
	}
	out := strings.Join(shown, "\n")
	if len(all) > len(shown) {
		out += fmt.Sprintf("\n... %d more matches not shown; narrow the query or set path.", len(all)-len(shown))
	}
	noun := "matches"
	if len(all) == 1 {
		noun = "match"
	}
	return toolOutcome{Content: out, Summary: fmt.Sprintf("Searched for %q: %d %s", query, len(all), noun)}
}

func displayPath(rel string) string {
	if rel == "." {
		return "the repository root"
	}
	return rel
}

func sizeLabel(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
