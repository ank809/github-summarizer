// Package repo handles GitHub URLs, metadata, cloning, and scanning a checkout.
package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// Ref identifies a GitHub repository.
type Ref struct {
	Owner  string `json:"owner"`
	Name   string `json:"name"`
	Branch string `json:"branch,omitempty"`
}

// ID is the folder name used for this repository under memory/ and repos/.
func (r Ref) ID() string { return MakeID(r.Owner, r.Name) }

func (r Ref) FullName() string { return r.Owner + "/" + r.Name }

func (r Ref) HTMLURL() string { return "https://github.com/" + r.Owner + "/" + r.Name }

func MakeID(owner, name string) string {
	return strings.ToLower(owner) + "__" + strings.ToLower(name)
}

func ValidName(s string) bool {
	return s != "." && s != ".." && namePattern.MatchString(s)
}

// ParseURL accepts "https://github.com/owner/repo", "github.com/owner/repo/tree/branch",
// "git@github.com:owner/repo.git", or just "owner/repo".
func ParseURL(raw string) (Ref, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Ref{}, errors.New("Enter a GitHub repository URL, like https://github.com/owner/repo.")
	}
	if strings.HasPrefix(s, "git@github.com:") {
		s = "https://github.com/" + strings.TrimPrefix(s, "git@github.com:")
	}
	if !strings.Contains(s, "://") {
		if strings.HasPrefix(strings.ToLower(s), "github.com/") || strings.HasPrefix(strings.ToLower(s), "www.github.com/") {
			s = "https://" + s
		} else {
			s = "https://github.com/" + strings.TrimPrefix(s, "/")
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return Ref{}, errors.New("That doesn't look like a URL. Use the form https://github.com/owner/repo.")
	}
	host := strings.ToLower(strings.TrimPrefix(u.Host, "www."))
	if host != "github.com" {
		return Ref{}, errors.New("Only github.com repositories are supported.")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return Ref{}, errors.New("Include both the owner and the repository name, like github.com/owner/repo.")
	}
	ref := Ref{Owner: parts[0], Name: strings.TrimSuffix(parts[1], ".git")}
	if len(parts) >= 4 && parts[2] == "tree" {
		ref.Branch = strings.Join(parts[3:], "/")
	}
	if !ValidName(ref.Owner) || !ValidName(ref.Name) {
		return Ref{}, errors.New("The owner or repository name contains characters GitHub doesn't allow.")
	}
	return ref, nil
}

// Info is the subset of GitHub's repository metadata the app shows.
type Info struct {
	FullName      string `json:"full_name"`
	Description   string `json:"description"`
	DefaultBranch string `json:"default_branch"`
	Stars         int    `json:"stargazers_count"`
	Language      string `json:"language"`
	Private       bool   `json:"private"`
}

var ErrNotFound = errors.New("repository not found")

// FetchInfo calls the GitHub REST API. A nil Info with a nil error means the API
// couldn't be reached or rate-limited us; callers should continue with the clone.
func FetchInfo(ctx context.Context, ref Ref, token string) (*Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("https://api.github.com/repos/%s/%s", url.PathEscape(ref.Owner), url.PathEscape(ref.Name)), nil)
	if err != nil {
		return nil, nil
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "github-summariser")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	var info Info
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, nil
	}
	return &info, nil
}

// Clone does a shallow clone of ref into dest, replacing anything already there.
// It returns the checked-out commit SHA and branch name.
func Clone(ctx context.Context, ref Ref, dest string) (commit, branch string, err error) {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", "", err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", dest, time.Now().UnixNano())
	args := []string{"clone", "--depth", "1", "--single-branch", "--no-tags", "--quiet"}
	if ref.Branch != "" {
		args = append(args, "--branch", ref.Branch)
	}
	args = append(args, ref.HTMLURL()+".git", tmp)

	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_LFS_SKIP_SMUDGE=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		os.RemoveAll(tmp)
		msg := strings.TrimSpace(string(out))
		switch {
		case strings.Contains(msg, "Remote branch") && strings.Contains(msg, "not found"):
			return "", "", fmt.Errorf("Branch %q doesn't exist in this repository.", ref.Branch)
		case strings.Contains(msg, "could not read Username"), strings.Contains(msg, "not found"), strings.Contains(msg, "Authentication failed"):
			return "", "", errors.New("GitHub refused the clone. The repository may be private or may not exist.")
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return "", "", errors.New("Cloning took longer than 15 minutes and was stopped.")
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", "", fmt.Errorf("git clone failed: %s", msg)
	}
	if err := os.RemoveAll(dest); err != nil {
		os.RemoveAll(tmp)
		return "", "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.RemoveAll(tmp)
		return "", "", err
	}
	commit = gitOutput(dest, "rev-parse", "HEAD")
	branch = gitOutput(dest, "rev-parse", "--abbrev-ref", "HEAD")
	return commit, branch, nil
}

func gitOutput(dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
