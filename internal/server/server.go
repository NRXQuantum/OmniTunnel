package server

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/omnitunnel/omnitunnel/internal/tunnel"
)

//go:embed web/*
var webFS embed.FS

// Server serves the embedded Web Dashboard and REST/SSE API.
type Server struct {
	mgr    *tunnel.Manager
	mux    *http.ServeMux
	server *http.Server
}

// New creates a new HTTP server wired to the tunnel Manager.
func New(mgr *tunnel.Manager) *Server {
	s := &Server{
		mgr: mgr,
		mux: http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/health", s.handleHealth)
	s.mux.HandleFunc("/api/providers", s.handleProviders)
	s.mux.HandleFunc("/api/providers/install", s.handleInstallProvider)
	s.mux.HandleFunc("/api/providers/uninstall", s.handleUninstallProvider)
	s.mux.HandleFunc("/api/auth", s.handleAuth)
	s.mux.HandleFunc("/api/tunnels", s.handleTunnels)
	s.mux.HandleFunc("/api/tunnels/", s.handleTunnelByID)
	s.mux.HandleFunc("/api/events", s.handleEvents)

	sub, _ := fs.Sub(webFS, "web")
	fileServer := http.FileServer(http.FS(sub))
	s.mux.Handle("/", fileServer)
}

// ListenAndServe starts the HTTP server on addr (e.g. "127.0.0.1:4040").
func (s *Server) ListenAndServe(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.server = &http.Server{
		Handler:           s.mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s.server.Serve(ln)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   time.Now().UTC(),
	})
}

func (s *Server) handleProviders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	diags := tunnel.CheckAllProviders(s.mgr.Config())
	writeJSON(w, http.StatusOK, map[string]any{
		"providers":        diags,
		"default_provider": s.mgr.Config().DefaultProvider,
	})
}

func (s *Server) handleInstallProvider(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Provider  tunnel.ProviderID   `json:"provider"`
		Providers []tunnel.ProviderID `json:"providers"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	targets := body.Providers
	if len(targets) == 0 && body.Provider != "" {
		targets = []tunnel.ProviderID{body.Provider}
	}
	if len(targets) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "provider or providers list is required"})
		return
	}

	results := make([]map[string]any, 0, len(targets))
	var firstErr error
	for _, pid := range targets {
		path, err := tunnel.InstallProvider(pid)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			results = append(results, map[string]any{
				"provider": pid,
				"ok":       false,
				"error":    err.Error(),
			})
			continue
		}
		diag := tunnel.CheckProvider(pid, s.mgr.Config())
		results = append(results, map[string]any{
			"provider":       pid,
			"ok":             true,
			"installed_path": path,
			"diagnostic":     diag,
		})
	}
	if len(targets) == 1 && firstErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": firstErr.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"results": results,
	})
}

func (s *Server) handleUninstallProvider(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Provider tunnel.ProviderID `json:"provider"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if err := tunnel.UninstallProvider(body.Provider); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	diag := tunnel.CheckProvider(body.Provider, s.mgr.Config())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"diagnostic": diag,
	})
}

func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var body struct {
		Provider string `json:"provider"`
		Token    string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if body.Provider == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "provider is required"})
		return
	}
	if err := s.mgr.Config().SetToken(body.Provider, strings.TrimSpace(body.Token)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	diag := tunnel.CheckProvider(tunnel.ProviderID(body.Provider), s.mgr.Config())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"diagnostic": diag,
	})
}

func (s *Server) handleTunnels(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"tunnels": s.mgr.List(),
		})
	case http.MethodPost:
		var req tunnel.StartRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		inst, err := s.mgr.Start(req)
		if err != nil {
			var missingErr *tunnel.MissingRequirementError
			if errors.As(err, &missingErr) {
				writeJSON(w, http.StatusPreconditionFailed, map[string]any{
					"error":       missingErr.Error(),
					"provider":    missingErr.Provider,
					"missing":     missingErr.Missing,
					"suggestions": missingErr.Suggestions,
				})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, inst)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleTunnelByID(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/tunnels/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	id := parts[0]

	if len(parts) == 2 && parts[1] == "stop" && r.Method == http.MethodPost {
		if err := s.mgr.Stop(id); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	switch r.Method {
	case http.MethodGet:
		inst, ok := s.mgr.Get(id)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "tunnel not found"})
			return
		}
		writeJSON(w, http.StatusOK, inst)
	case http.MethodDelete:
		if err := s.mgr.Delete(id); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := s.mgr.Subscribe()
	defer s.mgr.Unsubscribe(ch)

	fmt.Fprintf(w, "event: ping\ndata: ok\n\n")
	flusher.Flush()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		}
	}
}
