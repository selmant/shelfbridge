package zlib

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/sources"
)

func TestParseSearchHTML(t *testing.T) {
	html := `<z-bookcard id="12345"><div class="book-title">Twenty Thousand Leagues Under the Sea</div><div class="book-author">Jules Verne</div></z-bookcard>`
	items := ParseSearchHTML(html, "https://z-lib.gs")
	if len(items) != 1 {
		t.Fatalf("items = %d", len(items))
	}
	if items[0].RemoteKey != "12345" {
		t.Fatalf("id = %q", items[0].RemoteKey)
	}
}

func newSource(mirror string) *Source {
	cfg := config.Config{ZLibMirrors: []string{mirror}, SearchTimeout: 5 * time.Second, HTTPUserAgent: "test"}
	return New(cfg, sources.NewHTTPClient(cfg), nil)
}

func TestSearchHTMLKeepsCookieAcrossSelfRedirect(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if _, err := r.Cookie("wall"); err != nil {
			http.SetCookie(w, &http.Cookie{Name: "wall", Value: "1", Path: "/"})
			http.Redirect(w, r, r.URL.Path, http.StatusTemporaryRedirect)
			return
		}
		_, _ = w.Write([]byte(`<z-bookcard id="7"><div class="book-title">Dune</div></z-bookcard>`))
	}))
	defer srv.Close()

	items, err := newSource(srv.URL).Search(context.Background(), sources.Query{Text: "dune"})
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	if n := hits.Load(); n != 2 {
		t.Fatalf("mirror was asked %d times, want 2", n)
	}
}

func TestSearchHTMLReportsBrowserCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`<html><head><title>Checking your browser ...</title></head></html>`))
	}))
	defer srv.Close()

	_, err := newSource(srv.URL).Search(context.Background(), sources.Query{Text: "dune"})
	if err == nil || !strings.Contains(err.Error(), "browser check") || !strings.Contains(err.Error(), "ZLIB_EMAIL") {
		t.Fatalf("expected a browser-check error, got %v", err)
	}
}

func TestIsChallengePage(t *testing.T) {
	check := []byte(`<title>Checking your browser ...</title>`)
	if !IsChallengePage(503, check) {
		t.Error("503 challenge not detected")
	}
	if IsChallengePage(200, check) {
		t.Error("a 200 page must not count as a challenge")
	}
	if IsChallengePage(503, []byte(`<title>Service Unavailable</title>`)) {
		t.Error("a plain 503 must not count as a challenge")
	}
}

func TestCheckMirrorsWithCredentialsProbesTheAPI(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/eapi/book/search" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`<title>Checking your browser ...</title>`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"success":0,"error":"Access denied"}`))
	}))
	defer api.Close()
	walled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(513)
		_, _ = w.Write([]byte(`<title>Verifying your browser</title>`))
	}))
	defer walled.Close()

	cfg := config.Config{
		ZLibMirrors: []string{walled.URL, api.URL}, SearchTimeout: 5 * time.Second,
		ZLibEmail: "a@example.org", ZLibPassword: "x",
	}
	health := sources.NewHealth()
	src := New(cfg, sources.NewHTTPClient(cfg), health)
	src.CheckMirrors(context.Background())

	if got := health.Usable(src.Name(), cfg.ZLibMirrors); len(got) != 1 || got[0] != api.URL {
		t.Fatalf("usable = %v, want only the mirror whose API answers", got)
	}
	if src.apiBase() != api.URL {
		t.Fatalf("apiBase = %q, want the healthy mirror", src.apiBase())
	}
}
