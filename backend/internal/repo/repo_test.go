package repo

import (
	"strings"
	"testing"
)

func TestParseURL(t *testing.T) {
	cases := map[string]Ref{
		"https://github.com/vercel/swr":                 {Owner: "vercel", Name: "swr"},
		"github.com/vercel/swr.git":                     {Owner: "vercel", Name: "swr"},
		"vercel/swr":                                    {Owner: "vercel", Name: "swr"},
		"git@github.com:vercel/swr.git":                 {Owner: "vercel", Name: "swr"},
		"https://www.github.com/a/b/tree/feature/x":     {Owner: "a", Name: "b", Branch: "feature/x"},
		"https://github.com/pallets/flask/blob/main/x":  {Owner: "pallets", Name: "flask"},
	}
	for in, want := range cases {
		got, err := ParseURL(in)
		if err != nil || got != want {
			t.Errorf("ParseURL(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "https://gitlab.com/a/b", "https://github.com/onlyowner", "https://github.com/a/../b"} {
		if _, err := ParseURL(bad); err == nil {
			t.Errorf("ParseURL(%q) should fail", bad)
		}
	}
}

func TestPlanChunks(t *testing.T) {
	mk := func(p string, size int64) *File { return &File{Path: p, Size: size, Analyzed: true} }
	files := []*File{
		mk("README.md", 10), mk("go.mod", 5),
		mk("cmd/a.go", 40), mk("cmd/b.go", 40),
		mk("internal/x/x.go", 60), mk("internal/y/y.go", 30), mk("internal/z/z.go", 30),
		mk("web/app.ts", 200),
	}
	chunks := PlanChunks(files, 100)
	seen := map[string]bool{}
	total := 0
	for _, c := range chunks {
		if c.Bytes > 100 && len(c.Files) > 1 {
			t.Errorf("chunk %s has %d bytes over budget with %d files", c.Label, c.Bytes, len(c.Files))
		}
		if seen[c.Slug] {
			t.Errorf("duplicate slug %s", c.Slug)
		}
		seen[c.Slug] = true
		total += len(c.Files)
		t.Logf("%-40s %-30s %d files %d bytes", c.Label, c.Slug, len(c.Files), c.Bytes)
	}
	if total != len(files) {
		t.Errorf("chunks cover %d files, want %d", total, len(files))
	}
	small := PlanChunks(files[:4], 1000)
	if len(small) != 1 || !strings.Contains(small[0].Label, "Whole repository") {
		t.Errorf("small repo should be one chunk, got %d", len(small))
	}
}
