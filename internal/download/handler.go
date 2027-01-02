package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/metrics"
	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
)

type Handler struct {
	cfg      config.Config
	store    *Store
	registry sources.Registry
	files    *fileCache
}

func NewHandler(cfg config.Config, store *Store, registry sources.Registry, client *http.Client) *Handler {
	dir := cfg.DataDir
	if dir == "" {
		name := "shelfbridge"
		if uid := os.Getuid(); uid >= 0 { // -1 on Windows
			name = fmt.Sprintf("shelfbridge-%d", uid)
		}
		dir = filepath.Join(os.TempDir(), name)
	}
	// Same transport and redirect rules, but without the overall timeout of
	// the search client: the file cache has its own limits.
	transfer := *client
	transfer.Timeout = 0
	return &Handler{cfg: cfg, store: store, registry: registry, files: &fileCache{
		dir:       filepath.Join(dir, "files"),
		client:    &transfer,
		maxBytes:  cfg.MaxWebseedBytes,
		timeout:   cfg.DownloadTimeout,
		stall:     stallTimeout,
		retention: max(fileRetention, cfg.DownloadTTL),
		maxTotal:  cfg.CacheMaxBytes,
		slots:     make(chan struct{}, maxTransfers),
	}}
}

// CheckStorage reports whether fetched files can be stored; without that
// only magnet downloads work.
func (h *Handler) CheckStorage() error { return h.files.checkStorage() }

// RunCleanup deletes expired files every hour until ctx ends.
func (h *Handler) RunCleanup(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		h.files.removeOld()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (h *Handler) ServeDownload(w http.ResponseWriter, r *http.Request, id string) {
	grab, err := h.store.Get(id)
	if err != nil {
		metrics.DownloadRequests.WithLabelValues("not_found").Inc()
		slog.Warn("download id unknown or expired", "id", id)
		http.NotFound(w, r)
		return
	}

	if grab.Magnet != "" {
		metrics.DownloadRequests.WithLabelValues("magnet").Inc()
		slog.Info("download served", "kind", "magnet", "id", id, "source", grab.Source, "title", grab.Title)
		w.Header().Set("Content-Type", "application/x-bittorrent;x-scheme-handler/magnet")
		_, _ = io.WriteString(w, grab.Magnet)
		return
	}

	start := time.Now()
	torrent, err := h.buildTorrent(r, grab, id)
	metrics.DownloadBuildDuration.Observe(time.Since(start).Seconds())
	if errors.Is(err, errStillFetching) {
		metrics.DownloadRequests.WithLabelValues("pending").Inc()
		slog.Info("download still being fetched", "id", id, "source", grab.Source, "title", grab.Title)
		retryLater(w, err)
		return
	}
	if err != nil {
		metrics.DownloadRequests.WithLabelValues("error").Inc()
		slog.Error("torrent build failed", "id", id, "source", grab.Source, "title", grab.Title, "duration", time.Since(start).Round(time.Millisecond), "err", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	metrics.DownloadRequests.WithLabelValues("torrent").Inc()
	slog.Info("download served",
		"kind", "torrent",
		"id", id,
		"source", grab.Source,
		"title", grab.Title,
		"bytes", len(torrent),
		"duration", time.Since(start).Round(time.Millisecond),
	)
	w.Header().Set("Content-Type", "application/x-bittorrent")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.torrent"`, sanitize(grab.Filename)))
	_, _ = w.Write(torrent)
}

// ServeFile serves the book to the torrent client from the copy on disk. If
// that copy is gone it is fetched again.
func (h *Handler) ServeFile(w http.ResponseWriter, r *http.Request, id string) {
	grab, err := h.store.Get(id)
	if err != nil {
		slog.Warn("webseed id unknown or expired", "id", id)
		http.NotFound(w, r)
		return
	}
	f, err := h.fetch(r, grab)
	if errors.Is(err, errStillFetching) {
		retryLater(w, err)
		return
	}
	if err != nil {
		slog.Warn("webseed file failed", "id", id, "source", grab.Source, "title", grab.Title, "err", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sanitize(grab.Filename)))
	http.ServeContent(w, r, "", time.Time{}, f)
}

func retryLater(w http.ResponseWriter, err error) {
	w.Header().Set("Retry-After", "60")
	http.Error(w, err.Error(), http.StatusServiceUnavailable)
}

// fetch opens the grab's file on disk. The key is the book, not
// the download id: every search hands out new ids.
func (h *Handler) fetch(r *http.Request, grab PendingGrab) (*os.File, error) {
	key := strings.Join([]string{string(grab.Source), grab.RemoteKey, grab.DirectURL}, "\n")
	return h.files.get(r.Context(), key, h.cfg.DownloadWait, upstream{
		resolve: func(ctx context.Context) (string, error) { return h.resolveDirectURL(ctx, grab) },
		format:  grab.Format,
		md5:     grab.MD5,
		// LibGen and Anna's Archive files are addressed by their MD5. Whether
		// Z-Library always sends the exact file it lists is not known.
		strictMD5: grab.Source == model.SourceLibgen || grab.Source == model.SourceAnnas,
	})
}

func (h *Handler) buildTorrent(r *http.Request, grab PendingGrab, id string) ([]byte, error) {
	name := grab.Filename
	if name == "" {
		name = grab.RemoteKey + ".bin"
	}
	webseed := h.webseedURL(r, id, name)
	f, err := h.fetch(r, grab)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	data := make([]byte, info.Size()) // io.ReadAll would need twice the memory
	if _, err := io.ReadFull(f, data); err != nil {
		return nil, err
	}
	if h.cfg.WebseedMode == "origin" {
		origin, err := h.resolveDirectURL(r.Context(), grab)
		if err != nil {
			slog.Warn("no origin link for the webseed, serving the file from here", "id", id, "err", sources.StripURL(err))
		} else {
			webseed = origin
		}
	}
	return BuildWebseedTorrent(name, webseed, int64(len(data)), data)
}

func (h *Handler) resolveDirectURL(ctx context.Context, grab PendingGrab) (string, error) {
	if grab.DirectURL != "" {
		return grab.DirectURL, nil
	}
	res, ok := h.registry.ResolverFor(grab.Source)
	if !ok {
		return "", fmt.Errorf("no resolver for source %s", grab.Source)
	}
	url, _, err := res.Resolve(ctx, grab.RemoteKey)
	return url, err
}

func (h *Handler) webseedURL(r *http.Request, id, filename string) string {
	base := h.cfg.PublicBaseURL
	if base == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		base = fmt.Sprintf("%s://%s", scheme, r.Host)
	}
	name := sanitize(filename)
	if name == "" {
		name = "download.bin"
	}
	return fmt.Sprintf(
		"%s/file/%s/%s/%s",
		strings.TrimRight(base, "/"),
		url.PathEscape(h.cfg.APIKey),
		url.PathEscape(id),
		url.PathEscape(name),
	)
}

func sanitize(name string) string {
	name = strings.NewReplacer("/", "-", "\\", "-", `"`, "", "\r", "", "\n", "").Replace(name)
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
}
