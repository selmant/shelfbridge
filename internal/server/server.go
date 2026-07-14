package server

import (
	"net/http"
	"strings"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/download"
	"github.com/selmant/shelfbridge/internal/search"
	"github.com/selmant/shelfbridge/internal/torznab"
)

type Server struct {
	cfg     config.Config
	torznab *torznab.Handler
	dl      *download.Handler
}

func New(cfg config.Config, engine *search.Engine, dl *download.Handler) *Server {
	return &Server{
		cfg:     cfg,
		torznab: torznab.NewHandler(cfg, engine),
		dl:      dl,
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
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready"))
	})
	mux.Handle("/metrics", withSecurityHeaders(promhttp.Handler()))
	mux.Handle("/torznab/api", s.torznab)
	mux.HandleFunc("/download/", s.handleDownload)
	mux.HandleFunc("/file/", s.handleFile)
	return withSecurityHeaders(mux)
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
