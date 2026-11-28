// Package api exposes the backend over HTTP for the Next.js frontend.
package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github-summariser/internal/chat"
	"github-summariser/internal/config"
	"github-summariser/internal/ingest"
	"github-summariser/internal/llm"
	"github-summariser/internal/memory"
	"github-summariser/internal/repo"
)

type Server struct {
	cfg      config.Config
	store    *memory.Store
	ingester *ingest.Ingester
	chats    *chat.Service
	llm      *llm.Client
}

func New(cfg config.Config, store *memory.Store, ing *ingest.Ingester, chats *chat.Service, client *llm.Client) *Server {
	return &Server{cfg: cfg, store: store, ingester: ing, chats: chats, llm: client}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/repos", s.listRepos)
	mux.HandleFunc("POST /api/repos", s.createRepo)
	mux.HandleFunc("GET /api/repos/{owner}/{name}", s.getRepo)
	mux.HandleFunc("DELETE /api/repos/{owner}/{name}", s.deleteRepo)
	mux.HandleFunc("POST /api/repos/{owner}/{name}/cancel", s.cancelRepo)
	mux.HandleFunc("GET /api/repos/{owner}/{name}/notes/{path...}", s.getNote)
	mux.HandleFunc("GET /api/repos/{owner}/{name}/source/{path...}", s.getSource)
	mux.HandleFunc("GET /api/repos/{owner}/{name}/chats", s.listChats)
	mux.HandleFunc("GET /api/repos/{owner}/{name}/chats/{chatId}", s.getChat)
	mux.HandleFunc("DELETE /api/repos/{owner}/{name}/chats/{chatId}", s.deleteChat)
	mux.HandleFunc("POST /api/repos/{owner}/{name}/chat", s.sendChat)
	return s.cors(logRequests(mux))
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && origin == s.cfg.FrontendOrigin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if r.URL.Path != "/api/health" && r.Method != http.MethodGet {
			log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func repoID(r *http.Request) (string, bool) {
	owner, name := r.PathValue("owner"), r.PathValue("name")
	if !repo.ValidName(owner) || !repo.ValidName(name) {
		return "", false
	}
	return repo.MakeID(owner, name), true
}

// meta returns the live job state when a read is running, else what's on disk.
func (s *Server) meta(id string) (*memory.Meta, error) {
	if m, ok := s.ingester.Snapshot(id); ok {
		return m, nil
	}
	return s.store.LoadMeta(id)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"model":            s.llm.Model,
		"apiKeyConfigured": s.llm.HasKey,
		"memoryDir":        s.cfg.MemoryDir,
	})
}

func (s *Server) listRepos(w http.ResponseWriter, r *http.Request) {
	metas, err := s.store.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]*memory.Meta, 0, len(metas))
	for _, m := range metas {
		if live, ok := s.ingester.Snapshot(m.ID); ok {
			m = live
		}
		m.Log = nil
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createRepo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL     string `json:"url"`
		Refresh bool   `json:"refresh"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Send JSON like {\"url\": \"https://github.com/owner/repo\"}.")
		return
	}
	ref, err := repo.ParseURL(body.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	meta, err := s.ingester.Start(ref, body.Refresh)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, llm.ErrNoKey) {
			status = http.StatusServiceUnavailable
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, meta)
}

func (s *Server) getRepo(w http.ResponseWriter, r *http.Request) {
	id, ok := repoID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid repository name.")
		return
	}
	m, err := s.meta(id)
	if errors.Is(err, memory.ErrNotFound) {
		writeError(w, http.StatusNotFound, "This repository hasn't been read yet.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) deleteRepo(w http.ResponseWriter, r *http.Request) {
	id, ok := repoID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid repository name.")
		return
	}
	s.ingester.Cancel(id)
	for i := 0; i < 50 && s.ingester.Running(id); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if err := s.store.Delete(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	os.RemoveAll(filepath.Join(s.cfg.ReposDir, id))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) cancelRepo(w http.ResponseWriter, r *http.Request) {
	id, ok := repoID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid repository name.")
		return
	}
	s.ingester.Cancel(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getNote(w http.ResponseWriter, r *http.Request) {
	id, ok := repoID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid repository name.")
		return
	}
	p := r.PathValue("path")
	content, err := s.store.ReadNote(id, p)
	if errors.Is(err, memory.ErrNotFound) {
		writeError(w, http.StatusNotFound, "That note hasn't been written yet.")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": p, "content": content})
}

// getSource returns one text file from the checkout so citations can be opened.
func (s *Server) getSource(w http.ResponseWriter, r *http.Request) {
	id, ok := repoID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid repository name.")
		return
	}
	content, rel, err := repo.ReadSource(filepath.Join(s.cfg.ReposDir, id), r.PathValue("path"), 2<<20)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "That file isn't in the checkout.")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": rel, "content": content})
}

func (s *Server) listChats(w http.ResponseWriter, r *http.Request) {
	id, ok := repoID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid repository name.")
		return
	}
	list, err := s.chats.List(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) getChat(w http.ResponseWriter, r *http.Request) {
	id, ok := repoID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid repository name.")
		return
	}
	sess, err := s.chats.Load(id, r.PathValue("chatId"))
	if errors.Is(err, chat.ErrNoChat) {
		writeError(w, http.StatusNotFound, "Conversation not found.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": sess.ID, "title": sess.Title, "createdAt": sess.CreatedAt, "updatedAt": sess.UpdatedAt,
		"commit": sess.Commit, "messages": sess.Display,
	})
}

func (s *Server) deleteChat(w http.ResponseWriter, r *http.Request) {
	id, ok := repoID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid repository name.")
		return
	}
	if err := s.chats.Delete(id, r.PathValue("chatId")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sendChat streams the agent's work as newline-delimited JSON events.
func (s *Server) sendChat(w http.ResponseWriter, r *http.Request) {
	id, ok := repoID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid repository name.")
		return
	}
	var body struct {
		ChatID  string `json:"chatId"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "Send JSON like {\"message\": \"How does routing work?\"}.")
		return
	}
	meta, err := s.meta(id)
	if errors.Is(err, memory.ErrNotFound) {
		writeError(w, http.StatusNotFound, "This repository hasn't been read yet.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !s.llm.HasKey {
		writeError(w, http.StatusServiceUnavailable, llm.ErrNoKey.Error())
		return
	}

	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	enc := json.NewEncoder(w)
	var mu sync.Mutex
	emit := func(ev map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		if err := enc.Encode(ev); err == nil {
			rc.Flush()
		}
	}
	rc.Flush()
	if err := s.chats.Send(r.Context(), meta, body.ChatID, body.Message, emit); err != nil {
		log.Printf("chat %s: %v", id, err)
		emit(map[string]any{"type": "error", "message": llm.Describe(err)})
	}
}
