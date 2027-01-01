package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
)

func TestRedactPath(t *testing.T) {
	cases := map[string]string{
		"/file/secret-key/abc123/book.epub": "/file/[redacted]/abc123/book.epub",
		"/file/secret-key/abc123/a/b.epub":  "/file/[redacted]/abc123/a/b.epub",
		"/file/abc123":                      "/file/abc123",
		"/file/abc123/book.epub":            "/file/abc123/book.epub",
		"/download/abc123":                  "/download/abc123",
		"/torznab/api":                      "/torznab/api",
	}
	for in, want := range cases {
		if got := redactPath(in); got != want {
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
	h := withAccessLog(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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
	h := withAccessLog(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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
