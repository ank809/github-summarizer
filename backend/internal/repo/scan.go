package repo

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// File is one file in the checkout.
type File struct {
	Path       string `json:"path"` // slash-separated, relative to the repo root
	Size       int64  `json:"size"`
	Lines      int    `json:"lines"`
	Lang       string `json:"lang,omitempty"`
	Analyzed   bool   `json:"analyzed"`
	SkipReason string `json:"skipReason,omitempty"`
	Content    string `json:"-"`
}

type LangStat struct {
	Lang  string `json:"lang"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

type ScanResult struct {
	Files      []*File
	Analyzed   []*File
	TotalBytes int64
	TotalLines int
	Languages  []LangStat
}

var ignoredDirs = map[string]bool{
	".git": true, "node_modules": true, "bower_components": true, "vendor": true, "dist": true,
	"build": true, "out": true, "target": true, ".next": true, ".nuxt": true, ".svelte-kit": true,
	"__pycache__": true, ".venv": true, "venv": true, ".tox": true, ".mypy_cache": true,
	".pytest_cache": true, ".ruff_cache": true, "coverage": true, ".gradle": true, ".idea": true,
	".vscode": true, "Pods": true, "DerivedData": true, ".terraform": true, ".cache": true,
	".turbo": true, ".parcel-cache": true, "elm-stuff": true, "_build": true, ".dart_tool": true,
	".angular": true, ".expo": true, ".yarn": true, ".pnpm-store": true,
}

var binaryExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".bmp": true, ".ico": true, ".icns": true,
	".webp": true, ".avif": true, ".tif": true, ".tiff": true, ".psd": true, ".ai": true, ".sketch": true,
	".fig": true, ".mp3": true, ".mp4": true, ".mov": true, ".avi": true, ".wav": true, ".ogg": true,
	".flac": true, ".webm": true, ".m4a": true, ".woff": true, ".woff2": true, ".ttf": true, ".otf": true,
	".eot": true, ".zip": true, ".tar": true, ".gz": true, ".tgz": true, ".bz2": true, ".xz": true,
	".7z": true, ".rar": true, ".jar": true, ".war": true, ".exe": true, ".dll": true, ".so": true,
	".dylib": true, ".a": true, ".o": true, ".obj": true, ".bin": true, ".class": true, ".pyc": true,
	".pyo": true, ".wasm": true, ".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true,
	".ppt": true, ".pptx": true, ".db": true, ".sqlite": true, ".sqlite3": true, ".map": true,
	".pem": true, ".key": true, ".p12": true, ".pfx": true, ".keystore": true, ".npy": true, ".pkl": true,
	".pt": true, ".onnx": true, ".h5": true, ".parquet": true, ".lockb": true,
}

var lockFiles = map[string]bool{
	"package-lock.json": true, "yarn.lock": true, "pnpm-lock.yaml": true, "bun.lockb": true,
	"bun.lock": true, "Cargo.lock": true, "go.sum": true, "poetry.lock": true, "Pipfile.lock": true,
	"composer.lock": true, "Gemfile.lock": true, "mix.lock": true, "flake.lock": true, "uv.lock": true,
	"Podfile.lock": true, "packages.lock.json": true, "pubspec.lock": true, "deno.lock": true,
}

var manifestNames = map[string]bool{
	"package.json": true, "go.mod": true, "Cargo.toml": true, "pyproject.toml": true, "setup.py": true,
	"setup.cfg": true, "requirements.txt": true, "Gemfile": true, "pom.xml": true, "build.gradle": true,
	"build.gradle.kts": true, "settings.gradle": true, "Makefile": true, "Dockerfile": true,
	"docker-compose.yml": true, "docker-compose.yaml": true, "compose.yml": true, "compose.yaml": true,
	"tsconfig.json": true, "CMakeLists.txt": true, "mix.exs": true, "composer.json": true,
	"pubspec.yaml": true, "deno.json": true, "Package.swift": true, "justfile": true, "Taskfile.yml": true,
}

var langByExt = map[string]string{
	".go": "Go", ".ts": "TypeScript", ".tsx": "TypeScript", ".mts": "TypeScript", ".cts": "TypeScript",
	".js": "JavaScript", ".jsx": "JavaScript", ".mjs": "JavaScript", ".cjs": "JavaScript",
	".py": "Python", ".rb": "Ruby", ".rs": "Rust", ".java": "Java", ".kt": "Kotlin", ".kts": "Kotlin",
	".scala": "Scala", ".swift": "Swift", ".m": "Objective-C", ".mm": "Objective-C", ".c": "C",
	".h": "C", ".cc": "C++", ".cpp": "C++", ".cxx": "C++", ".hpp": "C++", ".hh": "C++", ".cs": "C#",
	".fs": "F#", ".php": "PHP", ".ex": "Elixir", ".exs": "Elixir", ".erl": "Erlang", ".hs": "Haskell",
	".ml": "OCaml", ".clj": "Clojure", ".dart": "Dart", ".lua": "Lua", ".r": "R", ".jl": "Julia",
	".zig": "Zig", ".nim": "Nim", ".sol": "Solidity", ".vue": "Vue", ".svelte": "Svelte",
	".astro": "Astro", ".html": "HTML", ".css": "CSS", ".scss": "SCSS", ".sass": "SCSS", ".less": "CSS",
	".sql": "SQL", ".sh": "Shell", ".bash": "Shell", ".zsh": "Shell", ".fish": "Shell", ".ps1": "PowerShell",
	".md": "Markdown", ".mdx": "Markdown", ".rst": "reStructuredText", ".txt": "Text", ".json": "JSON",
	".yaml": "YAML", ".yml": "YAML", ".toml": "TOML", ".xml": "XML", ".proto": "Protobuf",
	".graphql": "GraphQL", ".gql": "GraphQL", ".tf": "Terraform", ".nix": "Nix", ".svg": "SVG",
	".ipynb": "Jupyter", ".gradle": "Gradle", ".cmake": "CMake",
}

var codeLangs = map[string]bool{
	"Go": true, "TypeScript": true, "JavaScript": true, "Python": true, "Ruby": true, "Rust": true,
	"Java": true, "Kotlin": true, "Scala": true, "Swift": true, "Objective-C": true, "C": true,
	"C++": true, "C#": true, "F#": true, "PHP": true, "Elixir": true, "Erlang": true, "Haskell": true,
	"OCaml": true, "Clojure": true, "Dart": true, "Lua": true, "R": true, "Julia": true, "Zig": true,
	"Nim": true, "Solidity": true, "Vue": true, "Svelte": true, "Astro": true, "SQL": true,
	"Shell": true, "PowerShell": true, "Protobuf": true, "GraphQL": true, "Terraform": true, "Nix": true,
}

// Scan walks root and decides which files to read in full while indexing.
func Scan(root string, maxFileBytes, maxAnalyzeBytes int64) (*ScanResult, error) {
	res := &ScanResult{}
	langs := map[string]*LangStat{}

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == root {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if ignoredDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		f := &File{Path: filepath.ToSlash(rel), Size: info.Size()}
		ext := strings.ToLower(path.Ext(name))
		f.Lang = langByExt[ext]
		res.Files = append(res.Files, f)
		res.TotalBytes += f.Size

		switch {
		case lockFiles[name]:
			f.SkipReason = "lockfile"
		case binaryExts[ext] || name == ".DS_Store":
			f.SkipReason = "binary"
		case strings.HasSuffix(name, ".min.js") || strings.HasSuffix(name, ".min.css"):
			f.SkipReason = "minified"
		case f.Size > maxFileBytes:
			f.SkipReason = "too large"
		case f.Size == 0:
			f.SkipReason = "empty"
		}
		if f.SkipReason != "" {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			f.SkipReason = "unreadable"
			return nil
		}
		probe := data
		if len(probe) > 8000 {
			probe = probe[:8000]
		}
		if bytes.IndexByte(probe, 0) >= 0 || !utf8.Valid(data) {
			f.SkipReason = "binary"
			return nil
		}
		f.Content = string(data)
		f.Lines = bytes.Count(data, []byte{'\n'}) + 1
		res.TotalLines += f.Lines
		if f.Lang != "" {
			ls := langs[f.Lang]
			if ls == nil {
				ls = &LangStat{Lang: f.Lang}
				langs[f.Lang] = ls
			}
			ls.Files++
			ls.Bytes += f.Size
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(res.Files, func(i, j int) bool { return res.Files[i].Path < res.Files[j].Path })

	// Choose what to read within the byte budget, most informative files first.
	candidates := make([]*File, 0, len(res.Files))
	for _, f := range res.Files {
		if f.SkipReason == "" {
			candidates = append(candidates, f)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool { return priority(candidates[i]) < priority(candidates[j]) })
	var used int64
	for _, f := range candidates {
		if used+f.Size > maxAnalyzeBytes {
			f.SkipReason = "over budget"
			f.Content = ""
			continue
		}
		used += f.Size
		f.Analyzed = true
		res.Analyzed = append(res.Analyzed, f)
	}
	sort.Slice(res.Analyzed, func(i, j int) bool { return res.Analyzed[i].Path < res.Analyzed[j].Path })

	for _, ls := range langs {
		res.Languages = append(res.Languages, *ls)
	}
	sort.Slice(res.Languages, func(i, j int) bool { return res.Languages[i].Bytes > res.Languages[j].Bytes })
	return res, nil
}

func priority(f *File) int {
	base := path.Base(f.Path)
	dir := path.Dir(f.Path)
	lower := strings.ToLower(f.Path)
	isRoot := dir == "."
	switch {
	case strings.HasPrefix(strings.ToLower(base), "readme"):
		if isRoot {
			return 0
		}
		return 2
	case manifestNames[base] && (isRoot || strings.Count(f.Path, "/") <= 1):
		return 0
	}
	inTests := containsSegment(lower, "test", "tests", "__tests__", "spec", "specs", "testdata", "e2e")
	inExtras := containsSegment(lower, "examples", "example", "fixtures", "fixture", "samples", "benchmarks", "bench", "generated", "third_party", "thirdparty", "locales", "i18n")
	isTestFile := strings.Contains(base, "_test.") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") || strings.HasPrefix(base, "test_")
	isCode := codeLangs[f.Lang]
	switch {
	case inExtras:
		return 5
	case inTests || isTestFile:
		return 4
	case isCode:
		return 1
	case f.Lang == "Markdown" || f.Lang == "reStructuredText":
		return 2
	case f.Lang == "JSON" && f.Size > 20*1024:
		return 5
	default:
		return 3
	}
}

func containsSegment(p string, segs ...string) bool {
	parts := strings.Split(p, "/")
	for _, part := range parts[:len(parts)-1] {
		for _, s := range segs {
			if part == s {
				return true
			}
		}
	}
	return false
}

// Chunk is a group of files that gets one module note.
type Chunk struct {
	Label string
	Paths []string
	Files []*File
	Bytes int64
	Slug  string
}

type dirNode struct {
	path  string
	files []*File
	dirs  map[string]*dirNode
	bytes int64
}

func (n *dirNode) all() []*File {
	out := append([]*File(nil), n.files...)
	for _, k := range sortedKeys(n.dirs) {
		out = append(out, n.dirs[k].all()...)
	}
	return out
}

// PlanChunks groups analyzed files by directory so each group fits in chunkBytes.
func PlanChunks(files []*File, chunkBytes int64) []*Chunk {
	root := &dirNode{path: ".", dirs: map[string]*dirNode{}}
	for _, f := range files {
		node := root
		node.bytes += f.Size
		dir := path.Dir(f.Path)
		if dir != "." {
			acc := ""
			for _, seg := range strings.Split(dir, "/") {
				if acc == "" {
					acc = seg
				} else {
					acc += "/" + seg
				}
				child := node.dirs[seg]
				if child == nil {
					child = &dirNode{path: acc, dirs: map[string]*dirNode{}}
					node.dirs[seg] = child
				}
				node = child
				node.bytes += f.Size
			}
		}
		node.files = append(node.files, f)
	}

	var chunks []*Chunk
	var plan func(n *dirNode)
	plan = func(n *dirNode) {
		if n.bytes <= chunkBytes {
			chunks = append(chunks, &Chunk{Paths: []string{n.path}, Files: n.all(), Bytes: n.bytes})
			return
		}
		// Files that sit directly in this directory.
		label := n.path
		if len(n.dirs) > 0 {
			label += " (files)"
		}
		var cur *Chunk
		for _, f := range n.files {
			if cur == nil || cur.Bytes+f.Size > chunkBytes {
				cur = &Chunk{Paths: []string{label}}
				chunks = append(chunks, cur)
			}
			cur.Files = append(cur.Files, f)
			cur.Bytes += f.Size
		}
		// Pack small sibling directories together; recurse into big ones.
		var pending *Chunk
		flush := func() {
			if pending != nil {
				chunks = append(chunks, pending)
				pending = nil
			}
		}
		for _, k := range sortedKeys(n.dirs) {
			sub := n.dirs[k]
			if sub.bytes > chunkBytes {
				flush()
				plan(sub)
				continue
			}
			if pending != nil && pending.Bytes+sub.bytes > chunkBytes {
				flush()
			}
			if pending == nil {
				pending = &Chunk{}
			}
			pending.Paths = append(pending.Paths, sub.path)
			pending.Files = append(pending.Files, sub.all()...)
			pending.Bytes += sub.bytes
		}
		flush()
	}
	if len(files) > 0 {
		plan(root)
	}

	// Assign display labels and unique file-name slugs.
	used := map[string]int{}
	for _, c := range chunks {
		c.Label = chunkLabel(c.Paths)
		slug := slugify(c.Paths[0])
		if len(c.Paths) > 1 {
			slug += fmt.Sprintf("-and-%d-more", len(c.Paths)-1)
		}
		used[slug]++
		if used[slug] > 1 {
			slug = fmt.Sprintf("%s-part-%d", slug, used[slug])
		}
		c.Slug = slug
	}
	return chunks
}

func chunkLabel(paths []string) string {
	display := make([]string, len(paths))
	for i, p := range paths {
		switch p {
		case ".":
			display[i] = "Whole repository"
		case ". (files)":
			display[i] = "Root files"
		default:
			display[i] = p
		}
	}
	if len(display) <= 3 {
		return strings.Join(display, ", ")
	}
	return fmt.Sprintf("%s, and %d more", strings.Join(display[:3], ", "), len(display)-3)
}

func slugify(p string) string {
	switch p {
	case ".":
		return "repository"
	case ". (files)":
		return "root-files"
	}
	p = strings.TrimSuffix(p, " (files)")
	var b strings.Builder
	for _, r := range strings.ToLower(p) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '/':
			b.WriteString("--")
		default:
			b.WriteRune('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "module"
	}
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TreeMarkdown renders every file as an indented tree, marking files that were not read.
func TreeMarkdown(files []*File) string {
	var b strings.Builder
	printed := map[string]bool{}
	for _, f := range files {
		dir := path.Dir(f.Path)
		if dir != "." {
			segs := strings.Split(dir, "/")
			for i := range segs {
				d := strings.Join(segs[:i+1], "/")
				if !printed[d] {
					printed[d] = true
					fmt.Fprintf(&b, "%s- %s/\n", strings.Repeat("  ", i), segs[i])
				}
			}
		}
		depth := 0
		if dir != "." {
			depth = strings.Count(dir, "/") + 1
		}
		note := ""
		if !f.Analyzed {
			if f.SkipReason != "" {
				note = " _(not read: " + f.SkipReason + ")_"
			}
		} else {
			note = fmt.Sprintf(" — %d lines", f.Lines)
		}
		fmt.Fprintf(&b, "%s- %s%s\n", strings.Repeat("  ", depth), path.Base(f.Path), note)
	}
	return b.String()
}

// Layout summarises the top two directory levels with file counts, for prompts.
func Layout(files []*File) string {
	counts := map[string]int{}
	var rootFiles []string
	for _, f := range files {
		segs := strings.Split(f.Path, "/")
		switch len(segs) {
		case 1:
			rootFiles = append(rootFiles, segs[0])
		case 2:
			counts[segs[0]+"/"]++
		default:
			counts[segs[0]+"/"]++
			counts[segs[0]+"/"+segs[1]+"/"]++
		}
	}
	var b strings.Builder
	for _, k := range sortedKeys(counts) {
		indent := ""
		if strings.Count(k, "/") == 2 {
			indent = "  "
		}
		fmt.Fprintf(&b, "%s%s (%d files)\n", indent, k, counts[k])
	}
	if len(rootFiles) > 0 {
		if len(rootFiles) > 40 {
			rootFiles = append(rootFiles[:40], fmt.Sprintf("... %d more", len(rootFiles)-40))
		}
		fmt.Fprintf(&b, "root files: %s\n", strings.Join(rootFiles, ", "))
	}
	return b.String()
}
