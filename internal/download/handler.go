package download

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/metrics"
	"github.com/selmant/shelfbridge/internal/sources"
)

type Handler struct {
	cfg      config.Config
	store    *Store
	registry sources.Registry
	client   *http.Client
}

func NewHandler(cfg config.Config, store *Store, registry sources.Registry, client *http.Client) *Handler {
	return &Handler{cfg: cfg, store: store, registry: registry, client: client}
}

func (h *Handler) ServeDownload(w http.ResponseWriter, r *http.Request, id string) {
	grab, err := h.store.Get(id)
	if err != nil {
		metrics.DownloadRequests.WithLabelValues("not_found").Inc()
		http.NotFound(w, r)
		return
	}

	if grab.Magnet != "" {
		metrics.DownloadRequests.WithLabelValues("magnet").Inc()
		w.Header().Set("Content-Type", "application/x-bittorrent;x-scheme-handler/magnet")
		_, _ = io.WriteString(w, grab.Magnet)
		return
	}

	start := time.Now()
	torrent, err := h.buildTorrent(r, grab, id)
	metrics.DownloadBuildDuration.Observe(time.Since(start).Seconds())
	if err != nil {
		metrics.DownloadRequests.WithLabelValues("error").Inc()
		slog.Error("torrent build failed", "id", id, "err", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	metrics.DownloadRequests.WithLabelValues("torrent").Inc()
	w.Header().Set("Content-Type", "application/x-bittorrent")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.torrent"`, sanitize(grab.Filename)))
	_, _ = w.Write(torrent)
}

func (h *Handler) ServeFile(w http.ResponseWriter, r *http.Request, id string) {
	grab, err := h.store.Get(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	url, err := h.resolveDirectURL(r, grab)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, url, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if rangeHeader := r.Header.Get("Range"); rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		http.Error(w, fmt.Sprintf("upstream status %d", resp.StatusCode), http.StatusBadGateway)
		return
	}
	ct := resp.Header.Get("Content-Type")
	if resp.StatusCode == http.StatusPartialContent {
		if err := RejectHTMLResponse(ct, nil); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if max := h.cfg.MaxWebseedBytes; max > 0 && resp.ContentLength > max {
			http.Error(w, "file exceeds max size", http.StatusBadGateway)
			return
		}
		if ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		if cr := resp.Header.Get("Content-Range"); cr != "" {
			w.Header().Set("Content-Range", cr)
		}
		if cl := resp.Header.Get("Content-Length"); cl != "" {
			w.Header().Set("Content-Length", cl)
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sanitize(grab.Filename)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.Copy(w, io.LimitReader(resp.Body, h.cfg.MaxWebseedBytes))
		return
	}
	if err := RejectHTMLResponse(ct, nil); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	prefix := make([]byte, 512)
	n, err := io.ReadFull(resp.Body, prefix)
	if n > 0 {
		prefix = prefix[:n]
	} else {
		prefix = nil
	}
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if err := RejectHTMLResponse(ct, prefix); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	var body io.Reader = resp.Body
	if len(prefix) > 0 {
		body = io.MultiReader(bytes.NewReader(prefix), resp.Body)
	}
	totalSize := SizeFromHeader(resp.Header)
	if totalSize <= 0 {
		totalSize = grab.SizeBytes
	}
	if rangeHeader := r.Header.Get("Range"); rangeHeader != "" && totalSize > 0 {
		ranges, err := parseByteRange(rangeHeader, totalSize)
		if err != nil {
			http.Error(w, err.Error(), http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if err := writeByteRange(w, ranges, totalSize, ct, grab.Filename, body); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
		}
		return
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sanitize(grab.Filename)))
	_, _ = io.Copy(w, io.LimitReader(body, h.cfg.MaxWebseedBytes))
}

func (h *Handler) buildTorrent(r *http.Request, grab PendingGrab, id string) ([]byte, error) {
	name := grab.Filename
	if name == "" {
		name = grab.RemoteKey + ".bin"
	}
	webseed := h.webseedURL(r, id, name)
	direct, err := h.resolveDirectURL(r, grab)
	if err != nil {
		return nil, err
	}
	data, size, err := FetchFileData(h.client, direct, h.cfg.MaxWebseedBytes)
	if err != nil {
		return nil, err
	}
	if h.cfg.WebseedMode == "origin" {
		webseed = direct
	}
	return BuildWebseedTorrent(name, webseed, size, data)
}

func (h *Handler) resolveDirectURL(r *http.Request, grab PendingGrab) (string, error) {
	if grab.DirectURL != "" {
		return grab.DirectURL, nil
	}
	res, ok := h.registry.ResolverFor(grab.Source)
	if !ok {
		return "", fmt.Errorf("no resolver for source %s", grab.Source)
	}
	url, _, err := res.Resolve(r.Context(), grab.RemoteKey)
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
