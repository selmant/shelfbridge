package search

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/download"
	"github.com/selmant/shelfbridge/internal/metrics"
	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
)

type IndexedRelease struct {
	Release    model.Release
	DownloadID string
}

type Engine struct {
	cfg      config.Config
	store    *download.Store
	registry sources.Registry
}

func NewEngine(cfg config.Config, store *download.Store, registry sources.Registry) *Engine {
	return &Engine{cfg: cfg, store: store, registry: registry}
}

func (e *Engine) Search(ctx context.Context, q sources.Query) []IndexedRelease {
	if q.Limit <= 0 || q.Limit > e.cfg.MaxResults {
		q.Limit = e.cfg.MaxResults
	}

	ctx, cancel := context.WithTimeout(ctx, e.cfg.SearchTimeout)
	defer cancel()

	type result struct {
		items []model.Release
	}
	ch := make(chan result, len(e.registry.Searchers))
	var wg sync.WaitGroup

	for _, src := range e.registry.Searchers {
		wg.Add(1)
		go func(src sources.Searcher) {
			defer wg.Done()
			start := time.Now()
			items, err := src.Search(ctx, q)
			metrics.SourceDuration.WithLabelValues(string(src.Name())).Observe(time.Since(start).Seconds())
			if err != nil {
				metrics.SourceErrors.WithLabelValues(string(src.Name())).Inc()
				slog.Warn("source search failed", "source", src.Name(), "duration", time.Since(start).Round(time.Millisecond), "err", err)
				ch <- result{}
				return
			}
			metrics.SourceResults.WithLabelValues(string(src.Name())).Add(float64(len(items)))
			slog.Info("source search", "source", src.Name(), "results", len(items), "duration", time.Since(start).Round(time.Millisecond))
			ch <- result{items: items}
		}(src)
	}

	go func() {
		wg.Wait()
		close(ch)
	}()

	var merged []model.Release
	for r := range ch {
		merged = append(merged, r.items...)
	}

	found := len(merged)
	for i := range merged {
		merged[i] = NormalizeReleaseCategory(merged[i])
	}
	if e.cfg.ExcludeAudiobooks {
		merged = FilterOutAudiobooks(merged)
	}
	merged = FilterByMediaCategory(merged, q.Category)
	merged = FilterByLanguage(merged, e.cfg.Languages, e.cfg.LanguagesKeepUnknown)
	inLanguage := len(merged)
	if q.Title != "" || q.Author != "" {
		merged = FilterRelevant(merged, q.Title, q.Author)
	} else if q.Text != "" {
		merged = FilterRelevant(merged, q.Text, "")
	}

	relevant := len(merged)
	merged = Dedupe(merged)
	deduped := len(merged)
	Sort(merged)
	if q.AutoGrab {
		merged = FilterForAutoGrab(merged)
	}
	if len(merged) > q.Limit {
		merged = merged[:q.Limit]
	}

	out := make([]IndexedRelease, 0, len(merged))
	for _, rel := range merged {
		id, err := e.store.Put(download.PendingGrab{
			Source:    rel.Source,
			RemoteKey: rel.RemoteKey,
			Title:     rel.Title,
			Author:    rel.Author,
			Format:    rel.Format,
			SizeBytes: rel.SizeBytes,
			MD5:       rel.MD5,
			Magnet:    rel.Magnet,
			Filename:  rel.Filename(),
		})
		if err != nil {
			slog.Warn("download id not stored", "source", rel.Source, "title", rel.Title, "err", err)
			continue
		}
		out = append(out, IndexedRelease{Release: rel, DownloadID: id})
	}
	slog.Info("search pipeline",
		"found", found,
		"language", inLanguage,
		"relevant", relevant,
		"deduped", deduped,
		"auto_grab", q.AutoGrab,
		"returned", len(out),
	)
	return out
}
