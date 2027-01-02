package sources

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
)

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestClientLogsUpstreamRequests(t *testing.T) {
	buf := captureLogs(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, "/get.php?md5=abc&key=ONETIME", http.StatusFound)
		case "/blocked":
			http.Error(w, "go away", http.StatusForbidden)
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "0123456789")
		}
	}))
	defer srv.Close()

	client := NewHTTPClient(config.Config{SearchTimeout: 5 * time.Second, HTTPUserAgent: "test"})
	for _, path := range []string{"/moved?key=FIRSTKEY", "/blocked"} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}

	got := buf.String()
	if strings.Contains(got, "ONETIME") || strings.Contains(got, "FIRSTKEY") {
		t.Fatalf("secret query value leaked:\n%s", got)
	}
	for _, want := range []string{
		"status=302", "location=\"/get.php?key=redacted&md5=abc\"",
		"status=200", "bytes=10", "content_type=text/html",
		"level=WARN", "status=403",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("log is missing %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "msg=\"upstream request\""); n != 3 {
		t.Errorf("got %d records, want 3 (redirect, target, blocked):\n%s", n, got)
	}
}

func TestClientLogsTransportFailure(t *testing.T) {
	buf := captureLogs(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.URL
	srv.Close()

	client := NewHTTPClient(config.Config{SearchTimeout: 2 * time.Second})
	req, _ := http.NewRequest(http.MethodGet, addr+"/x", nil)
	if _, err := client.Do(req); err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(buf.String(), `msg="upstream request failed"`) {
		t.Fatalf("failure not logged: %s", buf.String())
	}
}

func TestRedactURL(t *testing.T) {
	u, _ := url.Parse("https://user:pw@example.org/get.php?md5=abc&key=K1&apikey=K2&q=dune")
	got := RedactURL(u)
	for _, bad := range []string{"K1", "K2", "user", "pw"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q left in %q", bad, got)
		}
	}
	if !strings.Contains(got, "md5=abc") || !strings.Contains(got, "q=dune") {
		t.Errorf("harmless values lost: %q", got)
	}
}

func TestPageTitle(t *testing.T) {
	cases := map[string]string{
		"<html><head><TITLE>\n Just a   moment... </TITLE></head>": "Just a moment...",
		"<html><body>no title</body></html>":                       "",
		"<title>" + strings.Repeat("x", 150) + "</title>":          strings.Repeat("x", 100) + "…",
	}
	for in, want := range cases {
		if got := PageTitle([]byte(in)); got != want {
			t.Errorf("PageTitle(%.30q) = %q, want %q", in, got, want)
		}
	}
}
