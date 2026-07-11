package torznab

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/selmant/annaindexer/internal/config"
	"github.com/selmant/annaindexer/internal/metrics"
	"github.com/selmant/annaindexer/internal/search"
	"github.com/selmant/annaindexer/internal/sources"
)

// emptySearchFallback is used when Prowlarr/*arr test indexers with a blank query.
const emptySearchFallback = "test"

type Handler struct {
	cfg    config.Config
	engine *search.Engine
}

func NewHandler(cfg config.Config, engine *search.Engine) *Handler {
	return &Handler{cfg: cfg, engine: engine}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !CheckAPIKey(r, h.cfg.APIKey) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("t"))) {
	case "caps":
		h.serveCaps(w)
	case "search", "book":
		h.serveSearch(w, r)
	default:
		http.Error(w, "unsupported t", http.StatusBadRequest)
	}
}

func (h *Handler) serveCaps(w http.ResponseWriter) {
	out, err := CapsXML(h.cfg.IndexerName)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(out)
}

func (h *Handler) serveSearch(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	searchType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("t")))
	metrics.SearchRequests.WithLabelValues(searchType).Inc()

	q := sources.Query{
		Text:     sources.BuildQueryText(sources.Query{
			Text:   strings.TrimSpace(r.URL.Query().Get("q")),
			Title:  strings.TrimSpace(r.URL.Query().Get("title")),
			Author: strings.TrimSpace(r.URL.Query().Get("author")),
		}),
		Title:    strings.TrimSpace(r.URL.Query().Get("title")),
		Author:   strings.TrimSpace(r.URL.Query().Get("author")),
		Category: ParseCategory(r.URL.Query().Get("cat")),
	}
	if q.Text == "" && q.Title == "" && q.Author == "" {
		q.Text = emptySearchFallback
	}
	if limit, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && limit > 0 {
		q.Limit = limit
	} else {
		q.Limit = h.cfg.MaxResults
	}
	q.AutoGrab = searchType == "book"

	items := h.engine.Search(r.Context(), q)
	out, err := FeedXML(h.cfg.PublicBaseURL, h.cfg.APIKey, h.cfg.IndexerName, items)
	metrics.SearchDuration.Observe(time.Since(start).Seconds())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(out)
}
