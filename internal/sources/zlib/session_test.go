package zlib

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/sources"
)

func TestSessionSurvivesARestartUntilRefused(t *testing.T) {
	var logins atomic.Int32
	var valid atomic.Value
	valid.Store("s1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rpc.php" {
			logins.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "remix_userkey", Value: valid.Load().(string), Path: "/"})
			_, _ = w.Write([]byte(`{"response":{"user_id":1}}`))
			return
		}
		if c, err := r.Cookie("remix_userkey"); err != nil || c.Value != valid.Load().(string) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"success":0,"error":"Access denied"}`))
			return
		}
		_, _ = w.Write([]byte(`{"books":[{"id":1,"title":"Dune","hash":"a"}]}`))
	}))
	defer srv.Close()

	cfg := config.Config{
		ZLibMirrors: []string{srv.URL}, ZLibURL: srv.URL, SearchTimeout: 5 * time.Second,
		ZLibEmail: "a@example.org", ZLibPassword: "x", DataDir: t.TempDir(),
	}
	search := func(cfg config.Config, want int32) {
		t.Helper()
		items, err := New(cfg, sources.NewHTTPClient(cfg), nil).Search(context.Background(), sources.Query{Text: "dune"})
		if err != nil || len(items) != 1 {
			t.Fatalf("items=%d err=%v", len(items), err)
		}
		if n := logins.Load(); n != want {
			t.Fatalf("logins = %d, want %d", n, want)
		}
	}
	search(cfg, 1)
	search(cfg, 1) // a new process reuses the saved session
	valid.Store("s2")
	search(cfg, 2) // refused: logs in once more
	search(cfg, 2) // and saves the new session
	cfg.ZLibEmail = "b@example.org"
	search(cfg, 3) // another account never gets the old session
}

func TestRefusedSessionIsTriedOnlyTwice(t *testing.T) {
	var searches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rpc.php" {
			_, _ = w.Write([]byte(`{"response":{"user_id":1}}`))
			return
		}
		searches.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := newAPISource(srv.URL).searchAPI(context.Background(), "dune")
	if err == nil || !strings.Contains(err.Error(), "401") || searches.Load() != 2 {
		t.Fatalf("err=%v after %d searches", err, searches.Load())
	}
}

func TestAPIError(t *testing.T) {
	for _, c := range []struct {
		status        int
		body          string
		fails, refuse bool
	}{
		{200, `{"success":1,"books":[]}`, false, false},
		{200, `{"books":[]}`, false, false},
		{200, `{"success":0,"error":"Please login"}`, true, true},
		{200, `{"success":0}`, true, false},
		{400, `{"success":0,"error":"Access denied"}`, true, true},
		{400, ``, true, true},
		{400, `{"success":0,"error":"Book not found"}`, true, false},
		{401, `<html>`, true, true},
		{403, `{"error":"Access denied"}`, true, true},
		{503, `<html>`, true, false},
		{400, `<html>`, true, false},
	} {
		err := apiError(c.status, []byte(c.body))
		if (err != nil) != c.fails || errors.Is(err, errSessionRefused) != c.refuse {
			t.Errorf("apiError(%d, %s) = %v", c.status, c.body, err)
		}
	}
}

// A request refused on an old session must not discard the login that
// another request has made since.
func TestDropSessionKeepsNewerLogin(t *testing.T) {
	var logins atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		logins.Add(1)
		_, _ = w.Write([]byte(`{"response":{"user_id":1}}`))
	}))
	defer srv.Close()
	src := newAPISource(srv.URL)
	login := func() int {
		t.Helper()
		n, err := src.login(context.Background(), srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	old := login()
	src.dropSession(srv.URL, old)
	login()
	src.dropSession(srv.URL, old) // the second request on the old session
	login()
	if n := logins.Load(); n != 2 {
		t.Fatalf("logins = %d, want 2", n)
	}
}

// A request the API always refuses must cost one login each, not two.
func TestRefusedRequestKeepsNewSession(t *testing.T) {
	var logins atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rpc.php" {
			logins.Add(1)
			_, _ = w.Write([]byte(`{"response":{"user_id":1}}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	src := newAPISource(srv.URL)
	for range 5 {
		if _, _, err := src.Resolve(context.Background(), "1:a"); !errors.Is(err, errSessionRefused) {
			t.Fatal(err)
		}
	}
	if n := logins.Load(); n != 6 {
		t.Fatalf("logins = %d, want 6", n)
	}
}
