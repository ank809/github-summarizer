// Package config loads runtime settings from the environment (and an optional .env file).
package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Port           string
	AnthropicKey   string
	Model          string
	MemoryDir      string
	ReposDir       string
	GitHubToken    string
	FrontendOrigin string

	// Indexing limits.
	MaxFileBytes    int64 // files larger than this are listed but not read
	MaxAnalyzeBytes int64 // total bytes of source sent to the model while indexing
	ChunkBytes      int64 // target size of one module note's input
	Concurrency     int   // parallel note-writing requests
}

// LoadDotEnv reads KEY=VALUE lines from path into the process environment.
// Variables already set in the environment win.
func LoadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 && (val[0] == '"' && val[len(val)-1] == '"' || val[0] == '\'' && val[len(val)-1] == '\'') {
			val = val[1 : len(val)-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, val)
		}
	}
}

func Load() Config {
	c := Config{
		Port:            env("PORT", "8080"),
		AnthropicKey:    os.Getenv("ANTHROPIC_API_KEY"),
		Model:           env("ANTHROPIC_MODEL", "claude-haiku-5-5"),
		MemoryDir:       absPath(env("MEMORY_DIR", "../memory")),
		ReposDir:        absPath(env("REPOS_DIR", "../repos")),
		GitHubToken:     os.Getenv("GITHUB_TOKEN"),
		FrontendOrigin:  env("FRONTEND_ORIGIN", "http://localhost:3000"),
		MaxFileBytes:    envInt("MAX_FILE_BYTES", 256*1024),
		MaxAnalyzeBytes: envInt("MAX_ANALYZE_BYTES", 4*1024*1024),
		ChunkBytes:      envInt("CHUNK_BYTES", 120*1024),
		Concurrency:     int(envInt("SUMMARY_CONCURRENCY", 4)),
	}
	if c.Concurrency < 1 {
		c.Concurrency = 1
	}
	return c
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int64) int64 {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func absPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
