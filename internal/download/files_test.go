package download

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
)

func newCache(t *testing.T) *fileCache {
	return &fileCache{
		dir: t.TempDir(), client: http.DefaultClient, maxBytes: 1 << 20,
		timeout: 10 * time.Second, stall: 5 * time.Second, retention: time.Hour,
	}
}

func to(url string) upstream {
	return upstream{resolve: func(context.Context) (string, error) { return url, nil }}
}

// read gets a file from the cache and returns its content.
func read(c *fileCache, ctx context.Context, key string, wait time.Duration, from upstream) (string, error) {
	f, err := c.get(ctx, key, wait, from)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	return string(data), err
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
	if _, err := read(c, ctx, "k", time.Second, to(srv.URL)); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	finish()
	if _, err := read(c, context.Background(), "k", 5*time.Second, to("http://unused.invalid")); err != nil {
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
	if _, err := read(c, context.Background(), "k", 5*time.Second, to(srv.URL)); err == nil {
		t.Fatal("a truncated file was accepted")
	}
	if got := dirNames(t, c.dir); got != "" {
		t.Fatalf("left behind: %q", got)
	}
	if _, err := read(c, context.Background(), "k", 5*time.Second, to(srv.URL)); err != nil {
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
	_, err := read(c, context.Background(), "k", 5*time.Second, to(srv.URL))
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
	_, err := read(c, context.Background(), "k", 5*time.Second, to(srv.URL))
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

func md5Of(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// An error message or a cut-off file must not be kept as the book.
func TestWrongFileIsNotKept(t *testing.T) {
	const book = "PK the real book"
	var bad atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if s := bad.Swap("").(string); s != "" {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(s))
			return
		}
		_, _ = w.Write([]byte(book))
	}))
	defer srv.Close()

	for name, c := range map[string]struct {
		from upstream
		ok   bool
	}{
		"strict checksum":      {upstream{md5: md5Of(book), strictMD5: true, format: "epub"}, false},
		"text instead of epub": {upstream{format: "epub"}, false},
		"text, loose checksum": {upstream{md5: md5Of(book), format: "epub"}, false},
		"a text book":          {upstream{format: "txt"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			c.from.resolve = to(srv.URL).resolve
			cache := newCache(t)
			bad.Store("too many connections, try again later")
			if _, err := read(cache, context.Background(), "k", 5*time.Second, c.from); (err == nil) != c.ok {
				t.Fatalf("first grab: %v", err)
			}
			data, err := read(cache, context.Background(), "k", 5*time.Second, c.from)
			if err != nil {
				t.Fatalf("second grab: %v", err)
			}
			if !c.ok && data != book {
				t.Fatalf("kept %q", data)
			}
		})
	}
}

func TestMakeRoomDeletesLeastRecentlyUsed(t *testing.T) {
	c := newCache(t)
	c.maxTotal = 250
	for i, name := range []string{"new.book", "mid.book", "old.book"} {
		p := filepath.Join(c.dir, name)
		if err := os.WriteFile(p, make([]byte, 100), 0o600); err != nil {
			t.Fatal(err)
		}
		used := time.Now().Add(-time.Duration(i) * time.Minute)
		_ = os.Chtimes(p, used, used)
	}
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(c.dir, name))
		return err == nil
	}
	c.makeRoom("")
	if exists("old.book") || !exists("mid.book") || !exists("new.book") {
		t.Fatal("want only the oldest file gone")
	}
	c.maxTotal = 50
	c.makeRoom(filepath.Join(c.dir, "mid.book"))
	if !exists("mid.book") || exists("new.book") {
		t.Fatal("the file just fetched must stay, whatever its size")
	}
}

func TestTransfersAreLimited(t *testing.T) {
	var now, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n := now.Add(1); n > peak.Load() {
			peak.Store(n)
		}
		time.Sleep(30 * time.Millisecond)
		now.Add(-1)
		_, _ = w.Write([]byte("PK"))
	}))
	defer srv.Close()
	c := newCache(t)
	c.slots = make(chan struct{}, 2)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := read(c, context.Background(), strconv.Itoa(i), 5*time.Second, to(srv.URL)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if peak.Load() > 2 {
		t.Fatalf("%d transfers at once", peak.Load())
	}
}

func TestErrorsDoNotContainTheDownloadKey(t *testing.T) {
	_, err := read(newCache(t), context.Background(), "k", 5*time.Second, to("http://127.0.0.1:1/get.php?key=ONETIME"))
	if err == nil || strings.Contains(err.Error(), "ONETIME") {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckStorage(t *testing.T) {
	c := newCache(t)
	if err := c.checkStorage(); err != nil || dirNames(t, c.dir) != "" {
		t.Fatalf("err=%v left=%q", err, dirNames(t, c.dir))
	}
	file := filepath.Join(c.dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c.dir = filepath.Join(file, "sub")
	if c.checkStorage() == nil {
		t.Fatal("unusable directory not reported")
	}
}

// resolvesOnce stands for a source whose second lookup fails.
type resolvesOnce struct {
	url   string
	calls atomic.Int32
}

func (r *resolvesOnce) Name() model.SourceName { return "zlib" }

func (r *resolvesOnce) Resolve(context.Context, string) (string, string, error) {
	if r.calls.Add(1) > 1 {
		return "", "", errors.New("mirror down")
	}
	return r.url, "", nil
}

func TestOriginModeFallsBackToOwnWebseed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain") // wrong, but the content is a zip
		_, _ = w.Write([]byte("PK\x03\x04"))
	}))
	defer srv.Close()
	store := NewStore(time.Minute)
	id, _ := store.Put(PendingGrab{Source: "zlib", RemoteKey: "1", Filename: "b.epub", Format: "epub"})
	cfg := testConfig(t)
	cfg.WebseedMode = "origin"
	reg := sources.Registry{Resolvers: map[model.SourceName]sources.Resolver{"zlib": &resolvesOnce{url: srv.URL}}}
	rec := httptest.NewRecorder()
	NewHandler(cfg, store, reg, http.DefaultClient).ServeDownload(rec, httptest.NewRequest(http.MethodGet, "/download/"+id, nil), id)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/file/") {
		t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
	}
}

// Many grabs with room for few files: none may lose its file to another.
func TestEvictionNeverBreaksAGrab(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(append([]byte("PK"), make([]byte, 998)...))
	}))
	defer srv.Close()
	c := newCache(t)
	c.maxTotal = 2000
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 25 {
				key := strconv.Itoa((worker + i) % 6)
				if i%3 == 0 { // a request that gives up at once
					_, err := read(c, context.Background(), key, 0, to(srv.URL))
					if err != nil && !errors.Is(err, errStillFetching) {
						t.Error(err)
					}
					continue
				}
				if data, err := read(c, context.Background(), key, 5*time.Second, to(srv.URL)); err != nil || len(data) != 1000 {
					t.Errorf("%d bytes, err=%v", len(data), err)
				}
			}
		}()
	}
	wg.Wait()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		c.mu.Lock()
		running := len(c.jobs)
		c.mu.Unlock()
		if running == 0 {
			break
		}
	}
	if got := dirNames(t, c.dir); got != ".book .book" {
		t.Fatalf("over the limit with no file in use: %q", got)
	}
}

func TestMakeRoomCountsRunningTransfers(t *testing.T) {
	c := newCache(t)
	c.maxTotal = 1000
	for _, name := range []string{"a.book", "b.part"} {
		if err := os.WriteFile(filepath.Join(c.dir, name), make([]byte, 100), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	part := filepath.Join(c.dir, "b.part")
	c.reserve(part, 900)
	c.makeRoom("")
	if got := dirNames(t, c.dir); got != ".book .part" {
		t.Fatalf("exactly fits, but left: %q", got)
	}
	c.reserve(part, 950)
	c.makeRoom("")
	if got := dirNames(t, c.dir); got != ".part" {
		t.Fatalf("left: %q", got)
	}
}
