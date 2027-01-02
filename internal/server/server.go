package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/download"
	"github.com/selmant/shelfbridge/internal/search"
	"github.com/selmant/shelfbridge/internal/sources"
	"github.com/selmant/shelfbridge/internal/torznab"
)

type Server struct {
	cfg     config.Config
	torznab *torznab.Handler
	dl      *download.Handler
	health  *sources.Health
}

// New builds the HTTP server. health may be nil.
func New(cfg config.Config, engine *search.Engine, dl *download.Handler, health *sources.Health) *Server {
	return &Server{
		cfg:     cfg,
		torznab: torznab.NewHandler(cfg, engine),
		dl:      dl,
		health:  health,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		setSecurityHeaders(w)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/ready", func(w http.ResponseWriter, _ *http.Request) {
		setSecurityHeaders(w)
		if !s.cfg.Ready() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		// "ready" stays the first word; one line per known mirror follows.
		status, body := http.StatusOK, "ready"
		if !s.health.AnyUsable(s.cfg.EnabledSources()) {
			status, body = http.StatusServiceUnavailable, "not ready: no mirror is usable"
		}
		for _, st := range s.health.Snapshot() {
			state := "up"
			if !st.OK {
				state = "down: " + st.Reason
			}
			body += fmt.Sprintf("\n%s %s %s (checked %s)", st.Source, st.Mirror, state, st.CheckedAt.UTC().Format(time.RFC3339))
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
	mux.Handle("/metrics", withSecurityHeaders(promhttp.Handler()))
	mux.Handle("/torznab/api", s.torznab)
	mux.HandleFunc("/download/", s.handleDownload)
	mux.HandleFunc("/file/", s.handleFile)
	return withAccessLog(s.cfg.APIKey, withSecurityHeaders(mux))
}

// withAccessLog writes one record per request. The raw URL is never logged:
// the query string and the webseed path both carry the API key.
func withAccessLog(apiKey string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		level := slog.LevelInfo
		switch r.URL.Path {
		case "/health", "/ready", "/metrics":
			level = slog.LevelDebug
		}
		attrs := []any{
			"method", r.Method,
			"path", redactPath(r.URL.Path, apiKey),
			"status", rec.status,
			"bytes", rec.bytes,
			"duration", time.Since(start).Round(time.Millisecond),
			"remote", r.RemoteAddr,
		}
		if rng := r.Header.Get("Range"); rng != "" {
			attrs = append(attrs, "range", rng)
		}
		slog.Log(r.Context(), level, "request", attrs...)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
	wrote  bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.wrote {
		s.status, s.wrote = code, true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(p []byte) (int, error) {
	s.wrote = true
	n, err := s.ResponseWriter.Write(p)
	s.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// redactPath hides the API key wherever it is in the path, and whatever is in
// its place in /file/{apikey}/{id}/{name}: a wrong key may be a mistyped one.
func redactPath(p, apiKey string) string {
	if apiKey != "" {
		p = strings.ReplaceAll(p, apiKey, "[redacted]")
	}
	rest, ok := strings.CutPrefix(p, "/file/")
	if !ok {
		return p
	}
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) < 3 {
		return p
	}
	parts[0] = "[redacted]"
	return "/file/" + strings.Join(parts, "/")
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		next.ServeHTTP(w, r)
	})
}

func setSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	if !torznab.CheckAPIKey(r, s.cfg.APIKey) {
		slog.Warn("download request rejected: bad or missing API key", "remote", r.RemoteAddr)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/download/")
	id = strings.Trim(id, "/")
	if id == "" {
		http.NotFound(w, r)
		return
	}
	s.dl.ServeDownload(w, r, id)
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	id, pathKey := parseFilePath(strings.TrimPrefix(r.URL.Path, "/file/"))
	if id == "" {
		http.NotFound(w, r)
		return
	}
	if pathKey != s.cfg.APIKey && !torznab.CheckAPIKey(r, s.cfg.APIKey) {
		slog.Warn("webseed request rejected: bad or missing API key", "remote", r.RemoteAddr)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.dl.ServeFile(w, r, id)
}

func parseFilePath(raw string) (id, pathKey string) {
	raw = strings.Trim(raw, "/")
	if raw == "" {
		return "", ""
	}
	parts := strings.Split(raw, "/")
	if len(parts) >= 3 {
		return parts[1], parts[0]
	}
	return parts[0], ""
}
