// Command server is the Go backend for GitHub Summariser: it reads a public
// GitHub repository, writes Markdown memory notes about it, and answers
// questions about it through a streaming chat API.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github-summariser/internal/api"
	"github-summariser/internal/chat"
	"github-summariser/internal/config"
	"github-summariser/internal/ingest"
	"github-summariser/internal/llm"
	"github-summariser/internal/memory"
)

func main() {
	config.LoadDotEnv(".env")
	cfg := config.Load()

	store, err := memory.NewStore(cfg.MemoryDir)
	if err != nil {
		log.Fatalf("memory dir %s: %v", cfg.MemoryDir, err)
	}
	if err := os.MkdirAll(cfg.ReposDir, 0o755); err != nil {
		log.Fatalf("repos dir %s: %v", cfg.ReposDir, err)
	}

	client := llm.New(cfg.AnthropicKey, cfg.Model)
	ing := ingest.New(cfg, store, client)
	ing.RecoverInterrupted()
	chats := chat.New(cfg, store, client)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           api.New(cfg, store, ing, chats, client).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("backend listening on http://localhost:%s", cfg.Port)
		log.Printf("model %s, memory in %s, checkouts in %s", cfg.Model, cfg.MemoryDir, cfg.ReposDir)
		if !client.HasKey {
			log.Printf("WARNING: ANTHROPIC_API_KEY is not set. Add it to backend/.env and restart.")
		}
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
}
