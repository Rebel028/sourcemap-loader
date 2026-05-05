// Package server wires HTTP routes and handlers for the sourcemap loader API.
package server

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"

	"sourcemap-loader/internal/config"
)

// nameRegex restricts project_name and release_ver to filesystem-safe chars.
// No path separators, no leading dots, no spaces.
var nameRegex = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// Server wraps the HTTP handler and dependencies.
type Server struct {
	cfg    *config.Config
	logger *slog.Logger
	mux    *http.ServeMux
}

// New constructs a Server with routes registered.
func New(cfg *config.Config, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{cfg: cfg, logger: logger, mux: http.NewServeMux()}
	s.routes()
	return s
}

// Handler returns the http.Handler for the server.
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.Handle("POST /api/v1/sourcemaps", s.authMiddleware(http.HandlerFunc(s.handleUpload)))
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// authMiddleware enforces X-Api-Token only when a token is configured.
// Health endpoint does not pass through this middleware.
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.APIToken == "" {
			next.ServeHTTP(w, r)
			return
		}
		got := r.Header.Get("X-Api-Token")
		want := s.cfg.APIToken
		// Equal length check guards against timing leak via length.
		if len(got) != len(want) || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			writeError(w, http.StatusUnauthorized, "invalid or missing API token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// uploadResponse is returned on successful extraction.
type uploadResponse struct {
	Status         string `json:"status"`
	Path           string `json:"path"`
	FilesExtracted int    `json:"files_extracted"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorResponse{Error: msg})
}

// validateName ensures the value is safe to use as a single path segment.
func validateName(field, v string) error {
	if v == "" {
		return fmt.Errorf("%s is required", field)
	}
	if v == "." || v == ".." {
		return fmt.Errorf("%s must not be %q", field, v)
	}
	if !nameRegex.MatchString(v) {
		return fmt.Errorf("%s contains invalid characters; allowed: letters, digits, '.', '_', '-' (no leading dot)", field)
	}
	return nil
}
