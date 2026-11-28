package repo

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// ReadSource reads a text file inside root, refusing paths that escape it.
func ReadSource(root, p string, maxBytes int64) (content, rel string, err error) {
	clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(p, "\\", "/")), "/")
	if clean == "" || clean == "." || clean == ".git" || strings.HasPrefix(clean, ".git/") {
		return "", clean, errors.New("not a source file path")
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", clean, os.ErrNotExist
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(clean)))
	if err != nil {
		return "", clean, os.ErrNotExist
	}
	if r, err := filepath.Rel(realRoot, real); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", clean, errors.New("path points outside the repository")
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", clean, os.ErrNotExist
	}
	if info.IsDir() {
		return "", clean, fmt.Errorf("%s is a directory", clean)
	}
	if info.Size() > maxBytes {
		return "", clean, fmt.Errorf("%s is too large to show here", clean)
	}
	data, err := os.ReadFile(real)
	if err != nil {
		return "", clean, err
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", clean, fmt.Errorf("%s is a binary file", clean)
	}
	return string(data), clean, nil
}
