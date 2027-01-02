package server

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
	"github.com/selmant/shelfbridge/internal/sources/libgen"
	"github.com/selmant/shelfbridge/internal/sources/zlib"
)

func TestRedactPath(t *testing.T) {
	cases := map[string]string{
		"/file/secret-key/abc123/book.epub": "/file/[redacted]/abc123/book.epub",
		"/file/secret-key/abc123/a/b.epub":  "/file/[redacted]/abc123/a/b.epub",
		"/file/abc123":                      "/file/abc123",
		"/file/abc123/book.epub":            "/file/abc123/book.epub",
		"/download/abc123":                  "/download/abc123",
		"/torznab/api":                      "/torznab/api",
		"/file/the-key/abc123":              "/file/[redacted]/abc123",
		"//file/the-key/abc123/book.epub":   "//file/[redacted]/abc123/book.epub",
	}
	for in, want := range cases {
		if got := redactPath(in, "the-key"); got != want {
			t.Errorf("redactPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func captureLogs(t *testing.T, level slog.Level) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: level})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestAccessLogNeverContainsAPIKey(t *testing.T) {
	buf := captureLogs(t, slog.LevelDebug)
	h := withAccessLog("secret-key", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("12345"))
	}))

	for _, target := range []string{
		"/file/secret-key/abc123/book.epub",
		"/torznab/api?t=search&q=dune&apikey=secret-key",
		"/download/abc123?apikey=secret-key",
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("Range", "bytes=0-4")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}

	got := buf.String()
	if strings.Contains(got, "secret-key") {
		t.Fatalf("API key leaked into the log:\n%s", got)
	}
	for _, want := range []string{
		"msg=request", "path=/file/[redacted]/abc123/book.epub", "path=/torznab/api",
		"status=206", "bytes=5", `range="bytes=0-4"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("log is missing %q:\n%s", want, got)
		}
	}
}

func TestAccessLogProbesOnlyAtDebug(t *testing.T) {
	buf := captureLogs(t, slog.LevelInfo)
	h := withAccessLog("secret-key", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/health", nil))
	if buf.Len() != 0 {
		t.Fatalf("probe logged at info level: %s", buf.String())
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/download/abc", nil))
	if !strings.Contains(buf.String(), "path=/download/abc") || !strings.Contains(buf.String(), "status=200") {
		t.Fatalf("request not logged: %s", buf.String())
	}
}

func getReady(t *testing.T, health *sources.Health) (int, string) {
	t.Helper()
	captureLogs(t, slog.LevelError)
	cfg := config.Config{APIKey: "k", SourceLibgen: true}
	rec := httptest.NewRecorder()
	New(cfg, nil, nil, health).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ready", nil))
	return rec.Code, rec.Body.String()
}

func TestReadyShowsMirrorState(t *testing.T) {
	if code, body := getReady(t, nil); code != http.StatusOK || body != "ready" {
		t.Fatalf("without health: %d %q", code, body)
	}

	health := sources.NewHealth()
	health.Register(model.SourceLibgen, []string{"https://a", "https://b"})
	health.Report(model.SourceLibgen, "https://b", false, "HTTP 500")
	health.Report(model.SourceLibgen, "https://a", false, "HTTP 500")
	code, body := getReady(t, health)
	if code != http.StatusServiceUnavailable || !strings.Contains(body, "libgen https://a down: HTTP 500") {
		t.Fatalf("all down: %d %q", code, body)
	}

	health.Report(model.SourceLibgen, "https://b", true, "")
	code, body = getReady(t, health)
	if code != http.StatusOK || !strings.HasPrefix(body, "ready\n") || !strings.Contains(body, "libgen https://b up") {
		t.Fatalf("one up: %d %q", code, body)
	}
}

func TestRedactPathKeyWithSlash(t *testing.T) {
	if got := redactPath("/file/AA/BB/abc123/book.epub", "AA/BB"); strings.Contains(got, "BB") {
		t.Fatalf("part of the key is left: %q", got)
	}
}

func TestReadyDoesNotShowSearchTerms(t *testing.T) {
	cfg := config.Config{
		APIKey: "k", SourceLibgen: true, SourceZLib: true, SearchTimeout: 5 * time.Second,
		LibgenMirrors: []string{"http://127.0.0.1:1"}, ZLibMirrors: []string{"http://127.0.0.1:2"},
	}
	captureLogs(t, slog.LevelError)
	health := sources.NewHealth()
	client := sources.NewHTTPClient(cfg)
	q := sources.Query{Text: "private book"}
	_, _ = libgen.New(cfg, client, health).Search(context.Background(), q)
	_, _ = zlib.New(cfg, client, health).Search(context.Background(), q)

	code, body := getReady(t, health)
	if code != http.StatusServiceUnavailable || strings.Count(body, "down: ") != 2 {
		t.Fatalf("%d %q", code, body)
	}
	if strings.Contains(body, "private") {
		t.Fatalf("search terms are public: %q", body)
	}
}
