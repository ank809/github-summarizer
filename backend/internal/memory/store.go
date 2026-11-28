// Package memory persists what the app learns about a repository as Markdown notes
// plus a meta.json file, under MEMORY_DIR/<owner>__<repo>/.
package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github-summariser/internal/repo"
)

type Status string

const (
	StatusQueued   Status = "queued"
	StatusCloning  Status = "cloning"
	StatusScanning Status = "scanning"
	StatusWriting  Status = "writing"
	StatusOverview Status = "overview"
	StatusReady    Status = "ready"
	StatusFailed   Status = "error"
)

func (s Status) Busy() bool { return s != StatusReady && s != StatusFailed }

type Stats struct {
	Files         int             `json:"files"`
	Analyzed      int             `json:"analyzed"`
	Skipped       int             `json:"skipped"`
	Bytes         int64           `json:"bytes"`
	AnalyzedBytes int64           `json:"analyzedBytes"`
	Lines         int             `json:"lines"`
	Languages     []repo.LangStat `json:"languages"`
}

type Progress struct {
	NotesTotal int `json:"notesTotal"`
	NotesDone  int `json:"notesDone"`
}

type NoteInfo struct {
	Path    string   `json:"path"`
	Title   string   `json:"title"`
	Summary string   `json:"summary,omitempty"`
	Kind    string   `json:"kind"` // overview | index | tree | module
	Covers  []string `json:"covers,omitempty"`
	Files   int      `json:"files,omitempty"`
	Status  string   `json:"status"` // pending | writing | done | failed
}

type Usage struct {
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
}

func (u *Usage) Add(o Usage) {
	u.InputTokens += o.InputTokens
	u.OutputTokens += o.OutputTokens
	u.CacheReadTokens += o.CacheReadTokens
	u.CacheWriteTokens += o.CacheWriteTokens
}

type LogEntry struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}

type Meta struct {
	ID                 string     `json:"id"`
	Owner              string     `json:"owner"`
	Name               string     `json:"name"`
	FullName           string     `json:"fullName"`
	URL                string     `json:"url"`
	Branch             string     `json:"branch,omitempty"`
	Commit             string     `json:"commit,omitempty"`
	Description        string     `json:"description,omitempty"`
	Stars              int        `json:"stars,omitempty"`
	Language           string     `json:"language,omitempty"`
	Status             Status     `json:"status"`
	Error              string     `json:"error,omitempty"`
	Model              string     `json:"model"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	CompletedAt        *time.Time `json:"completedAt,omitempty"`
	Stats              Stats      `json:"stats"`
	Progress           Progress   `json:"progress"`
	Notes              []NoteInfo `json:"notes"`
	SuggestedQuestions []string   `json:"suggestedQuestions,omitempty"`
	Usage              Usage      `json:"usage"`
	Log                []LogEntry `json:"log"`
}

func (m *Meta) Logf(format string, args ...any) {
	m.Log = append(m.Log, LogEntry{At: time.Now().UTC(), Message: fmt.Sprintf(format, args...)})
	if len(m.Log) > 120 {
		m.Log = m.Log[len(m.Log)-120:]
	}
}

// Clone returns a deep-enough copy for handing to HTTP responses.
func (m *Meta) Clone() *Meta {
	c := *m
	c.Notes = append([]NoteInfo(nil), m.Notes...)
	c.Log = append([]LogEntry(nil), m.Log...)
	c.SuggestedQuestions = append([]string(nil), m.SuggestedQuestions...)
	c.Stats.Languages = append([]repo.LangStat(nil), m.Stats.Languages...)
	return &c
}

type Store struct {
	Root string
	mu   sync.Mutex
}

func NewStore(root string) (*Store, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	return &Store{Root: root}, nil
}

func (s *Store) Dir(id string) string { return filepath.Join(s.Root, id) }

func (s *Store) ChatsDir(id string) string { return filepath.Join(s.Root, id, "chats") }

var ErrNotFound = errors.New("not found")

func (s *Store) LoadMeta(id string) (*Meta, error) {
	data, err := os.ReadFile(filepath.Join(s.Dir(id), "meta.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("meta.json for %s is unreadable: %w", id, err)
	}
	return &m, nil
}

func (s *Store) SaveMeta(m *Meta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(filepath.Join(s.Dir(m.ID), "meta.json"), data)
}

func (s *Store) List() ([]*Meta, error) {
	entries, err := os.ReadDir(s.Root)
	if err != nil {
		return nil, err
	}
	var out []*Meta
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		m, err := s.LoadMeta(e.Name())
		if err != nil {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (s *Store) Delete(id string) error {
	return os.RemoveAll(s.Dir(id))
}

// ResetNotes removes previously written notes before a fresh read; chats are kept.
func (s *Store) ResetNotes(id string) error {
	dir := s.Dir(id)
	for _, name := range []string{"OVERVIEW.md", "INDEX.md", "FILE_TREE.md"} {
		os.Remove(filepath.Join(dir, name))
	}
	return os.RemoveAll(filepath.Join(dir, "modules"))
}

func (s *Store) WriteNote(id, rel, content string) error {
	p, err := s.notePath(id, rel)
	if err != nil {
		return err
	}
	return WriteFileAtomic(p, []byte(content))
}

func (s *Store) ReadNote(id, rel string) (string, error) {
	p, err := s.notePath(id, rel)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrNotFound
	}
	return string(data), err
}

// notePath confines rel to Markdown files inside the repository's memory folder.
func (s *Store) notePath(id, rel string) (string, error) {
	clean := path.Clean("/" + strings.ReplaceAll(rel, "\\", "/"))
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." || !strings.HasSuffix(clean, ".md") || strings.HasPrefix(clean, "chats/") {
		return "", fmt.Errorf("%q is not a memory note; note paths look like OVERVIEW.md or modules/<name>.md", rel)
	}
	return filepath.Join(s.Dir(id), filepath.FromSlash(clean)), nil
}

func WriteFileAtomic(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", p, time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
