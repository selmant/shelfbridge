package download

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
)

func TestStorePutGet(t *testing.T) {
	store := NewStore(time.Minute)
	id, err := store.Put(PendingGrab{RemoteKey: "abc"})
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := store.Get(id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.RemoteKey != "abc" {
		t.Fatalf("RemoteKey = %q", got.RemoteKey)
	}
}

func TestStoreExpired(t *testing.T) {
	store := NewStore(time.Millisecond)
	id, _ := store.Put(PendingGrab{RemoteKey: "abc"})
	time.Sleep(2 * time.Millisecond)
	_, err := store.Get(id)
	if err != ErrNotFound {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestBuildWebseedTorrent(t *testing.T) {
	data := []byte("hello world")
	torrent, err := BuildWebseedTorrent("test.epub", "http://example.com/file.epub", int64(len(data)), data)
	if err != nil {
		t.Fatalf("BuildWebseedTorrent: %v", err)
	}
	if len(torrent) == 0 {
		t.Fatal("empty torrent")
	}
	if string(torrent)[:1] != "d" {
		t.Fatalf("expected dict, got %q", torrent[:10])
	}
}

func TestRejectHTMLResponse(t *testing.T) {
	if err := RejectHTMLResponse("text/html; charset=utf-8", nil); err == nil {
		t.Fatal("expected reject for text/html")
	}
	if err := RejectHTMLResponse("application/octet-stream", []byte("<!DOCTYPE html><html>")); err == nil {
		t.Fatal("expected reject for HTML body")
	}
	if err := RejectHTMLResponse("application/octet-stream", []byte("PK\x03\x04epub")); err != nil {
		t.Fatalf("unexpected reject: %v", err)
	}
}

func TestFetchFileDataRejectsHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<html><body>ads</body></html>")
	}))
	defer srv.Close()

	_, _, err := FetchFileData(srv.Client(), srv.URL, 1<<20)
	if err == nil || !strings.Contains(err.Error(), "HTML") {
		t.Fatalf("expected HTML error, got %v", err)
	}
}

func TestServeFileRejectsHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<!DOCTYPE html><html>wall</html>")
	}))
	defer srv.Close()

	store := NewStore(time.Minute)
	id, err := store.Put(PendingGrab{
		Source:    model.SourceLibgen,
		RemoteKey: "abc",
		Filename:  "book.epub",
		DirectURL: srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	h := NewHandler(config.Config{MaxWebseedBytes: 1 << 20}, store, sources.Registry{}, srv.Client())
	req := httptest.NewRequest(http.MethodGet, "/file/"+id, nil)
	rec := httptest.NewRecorder()
	h.ServeFile(rec, req, id)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "HTML") {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestBuildTorrentProxyModeHashesFile(t *testing.T) {
	payload := []byte("PK\x03\x04fake-epub-bytes-for-torrent")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	store := NewStore(time.Minute)
	id, err := store.Put(PendingGrab{
		Source:    model.SourceLibgen,
		RemoteKey: "abc",
		Filename:  "book.epub",
		DirectURL: srv.URL,
		SizeBytes: 1, // wrong on purpose; torrent build should use fetched size
	})
	if err != nil {
		t.Fatal(err)
	}

	h := NewHandler(config.Config{
		MaxWebseedBytes: 1 << 20,
		WebseedMode:     "proxy",
		APIKey:          "test-key",
	}, store, sources.Registry{}, srv.Client())
	req := httptest.NewRequest(http.MethodGet, "/download/"+id+"?apikey=test-key", nil)
	req.Host = "shelfbridge.test"
	rec := httptest.NewRecorder()
	h.ServeDownload(rec, req, id)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}

	want, err := BuildWebseedTorrent("book.epub", "http://shelfbridge.test/file/test-key/"+id+"/book.epub", int64(len(payload)), payload)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rec.Body.Bytes(), want) {
		t.Fatal("proxy torrent should hash fetched file, not placeholder zeros")
	}
}

func TestServeFileSupportsRange(t *testing.T) {
	payload := bytes.Repeat([]byte("abcdefghij"), 10000) // 100k
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if rg := r.Header.Get("Range"); rg == "bytes=0-1023" {
			w.Header().Set("Content-Range", "bytes 0-1023/100000")
			w.Header().Set("Content-Length", "1024")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[:1024])
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	store := NewStore(time.Minute)
	id, err := store.Put(PendingGrab{
		Source:    model.SourceLibgen,
		RemoteKey: "abc",
		Filename:  "book.epub",
		DirectURL: srv.URL,
		SizeBytes: int64(len(payload)),
	})
	if err != nil {
		t.Fatal(err)
	}

	h := NewHandler(config.Config{MaxWebseedBytes: 1 << 20}, store, sources.Registry{}, srv.Client())
	req := httptest.NewRequest(http.MethodGet, "/file/"+id, nil)
	req.Header.Set("Range", "bytes=0-1023")
	rec := httptest.NewRecorder()
	h.ServeFile(rec, req, id)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.Bytes(); len(got) != 1024 || !bytes.Equal(got, payload[:1024]) {
		t.Fatalf("range body len=%d", len(got))
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes 0-1023/100000" {
		t.Fatalf("Content-Range = %q", cr)
	}
}

func TestServeFileSlicesRangeWhenUpstreamReturnsFullFile(t *testing.T) {
	payload := bytes.Repeat([]byte("abcdefghij"), 10000) // 100k
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	store := NewStore(time.Minute)
	id, err := store.Put(PendingGrab{
		Source:    model.SourceLibgen,
		RemoteKey: "abc",
		Filename:  "book.epub",
		DirectURL: srv.URL,
		SizeBytes: int64(len(payload)),
	})
	if err != nil {
		t.Fatal(err)
	}

	h := NewHandler(config.Config{MaxWebseedBytes: 1 << 20}, store, sources.Registry{}, srv.Client())
	req := httptest.NewRequest(http.MethodGet, "/file/"+id, nil)
	req.Header.Set("Range", "bytes=1000-1999")
	rec := httptest.NewRecorder()
	h.ServeFile(rec, req, id)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.Bytes(); len(got) != 1000 || !bytes.Equal(got, payload[1000:2000]) {
		t.Fatalf("range body len=%d", len(got))
	}
}

func TestServeFilePassesBinary(t *testing.T) {
	payload := []byte("PK\x03\x04fake-epub-bytes")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	store := NewStore(time.Minute)
	id, err := store.Put(PendingGrab{
		Source:    model.SourceLibgen,
		RemoteKey: "abc",
		Filename:  "book.epub",
		DirectURL: srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	h := NewHandler(config.Config{MaxWebseedBytes: 1 << 20}, store, sources.Registry{}, srv.Client())
	req := httptest.NewRequest(http.MethodGet, "/file/"+id, nil)
	rec := httptest.NewRecorder()
	h.ServeFile(rec, req, id)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !bytes.Equal(rec.Body.Bytes(), payload) {
		t.Fatalf("body = %q want %q", rec.Body.Bytes(), payload)
	}
}

func TestServeFileRetriesWithoutRangeOn416(t *testing.T) {
	content := []byte("PK0123456789abcdefghij")
	var ranged, whole int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			ranged++
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		whole++
		w.Header().Set("Content-Type", "application/epub+zip")
		_, _ = w.Write(content)
	}))
	defer srv.Close()

	store := NewStore(time.Hour)
	id, err := store.Put(PendingGrab{DirectURL: srv.URL, Filename: "book.epub", SizeBytes: int64(len(content))})
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	h := NewHandler(config.Config{MaxWebseedBytes: 1 << 20}, store, sources.Registry{}, srv.Client())
	req := httptest.NewRequest(http.MethodGet, "/file/"+id, nil)
	req.Header.Set("Range", "bytes=2-5")
	rec := httptest.NewRecorder()
	h.ServeFile(rec, req, id)

	if rec.Code != http.StatusPartialContent || rec.Body.String() != "0123" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
	}
	if ranged != 1 || whole != 1 {
		t.Fatalf("upstream asked %d times with a range and %d without", ranged, whole)
	}
}
