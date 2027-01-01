package download

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/selmant/shelfbridge/internal/sources"
)

func newCache(t *testing.T) *fileCache {
	return &fileCache{
		dir: t.TempDir(), client: http.DefaultClient, maxBytes: 1 << 20,
		timeout: 10 * time.Second, stall: 5 * time.Second, retention: time.Hour,
	}
}

func to(url string) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return url, nil }
}

func dirNames(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, filepath.Ext(e.Name()))
	}
	return strings.Join(names, " ")
}

// A grab that gives up must not stop the transfer, even past the search
// client's timeout, and the next grab, with a new id, must get the torrent.
func TestSlowGrabFinishesInTheBackground(t *testing.T) {
	release := make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("PK first half " + strings.Repeat("x", 600)))
		w.(http.Flusher).Flush()
		<-release
		_, _ = w.Write([]byte("second half"))
	}))
	defer srv.Close()
	defer finish() // before Close, which waits for the handler

	store := NewStore(time.Minute)
	grab := PendingGrab{Source: "libgen", RemoteKey: "abc", Filename: "book.epub", DirectURL: srv.URL}
	first, _ := store.Put(grab)
	second, _ := store.Put(grab)
	cfg := testConfig(t)
	cfg.DownloadWait = 100 * time.Millisecond
	client := &http.Client{Timeout: 50 * time.Millisecond}
	h := NewHandler(cfg, store, sources.Registry{}, client)

	rec := httptest.NewRecorder()
	h.ServeDownload(rec, httptest.NewRequest(http.MethodGet, "/download/"+first, nil), first)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("slow grab: status %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if got := dirNames(t, filepath.Join(cfg.DataDir, "files")); got != ".part" {
		t.Errorf("files during the transfer: %q", got)
	}
	finish()

	h.cfg.DownloadWait = 5 * time.Second
	rec = httptest.NewRecorder()
	h.ServeDownload(rec, httptest.NewRequest(http.MethodGet, "/download/"+second, nil), second)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "6:lengthi625e") {
		t.Fatalf("second grab: status %d body %q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/file/"+second, nil)
	req.Header.Set("Range", "bytes=3-7")
	h.ServeFile(rec, req, second)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "first" {
		t.Fatalf("webseed: status %d body %q", rec.Code, rec.Body.String())
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("source was asked %d times, want 1", n)
	}
}

func TestCancelledRequestDoesNotStopTheTransfer(t *testing.T) {
	release := make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-release
		_, _ = w.Write([]byte("PK"))
	}))
	defer srv.Close()
	defer finish()
	c := newCache(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.get(ctx, "k", time.Second, to(srv.URL)); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	finish()
	if _, err := c.get(context.Background(), "k", 5*time.Second, to("http://unused.invalid")); err != nil {
		t.Fatalf("the first transfer should have finished: %v", err)
	}
}

func TestFailedTransferIsRetriedAndLeavesNoFile(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("Content-Length", "100") // cut short
		}
		_, _ = w.Write([]byte("PK data"))
	}))
	defer srv.Close()
	c := newCache(t)
	if _, err := c.get(context.Background(), "k", 5*time.Second, to(srv.URL)); err == nil {
		t.Fatal("a truncated file was accepted")
	}
	if got := dirNames(t, c.dir); got != "" {
		t.Fatalf("left behind: %q", got)
	}
	if _, err := c.get(context.Background(), "k", 5*time.Second, to(srv.URL)); err != nil {
		t.Fatalf("second try: %v", err)
	}
}

func TestStalledTransferIsGivenUp(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, 600))
		w.(http.Flusher).Flush()
		<-stop
	}))
	defer srv.Close()
	defer close(stop)
	c := newCache(t)
	c.stall = 100 * time.Millisecond
	_, err := c.get(context.Background(), "k", 5*time.Second, to(srv.URL))
	if err == nil || !strings.Contains(err.Error(), "no data for") {
		t.Fatalf("err = %v", err)
	}
}

func TestOversizedFileIsRefusedWithoutContentLength(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, 600))
		w.(http.Flusher).Flush()
		_, _ = w.Write(make([]byte, 600))
	}))
	defer srv.Close()
	c := newCache(t)
	c.maxBytes = 1000
	_, err := c.get(context.Background(), "k", 5*time.Second, to(srv.URL))
	if err == nil || !strings.Contains(err.Error(), "max size") {
		t.Fatalf("err = %v", err)
	}
}

func TestRemoveOldOnlyDeletesItsOwnExpiredFiles(t *testing.T) {
	c := newCache(t)
	old := time.Now().Add(-2 * time.Hour)
	for _, name := range []string{"a.book", "b.part", "keep.txt", "fresh.book"} {
		p := filepath.Join(c.dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if name != "fresh.book" {
			_ = os.Chtimes(p, old, old)
		}
	}
	c.removeOld()
	if got := dirNames(t, c.dir); got != ".book .txt" {
		t.Fatalf("left: %q", got)
	}
}
