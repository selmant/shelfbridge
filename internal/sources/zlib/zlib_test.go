package zlib

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

	if !health.IsDown(src.Name(), walled.URL) || health.IsDown(src.Name(), api.URL) {
		t.Fatalf("state = %+v, want only the mirror whose API answers up", health.Snapshot())
	}
	if got := src.apiMirrors()[0]; got != api.URL {
		t.Fatalf("first api mirror = %q, want the healthy one", got)
	}
}

// fakeAPI imitates the parts of the account API the adapter uses.
func fakeAPI(t *testing.T, fileCalls *atomic.Int32) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/rpc.php":
			http.SetCookie(w, &http.Cookie{Name: "remix_userid", Value: "1", Path: "/"})
			_, _ = w.Write([]byte(`{"errors":[],"response":{"user_id":1,"user_key":"k"}}`))
		case r.URL.Path == "/eapi/book/search":
			if _, err := r.Cookie("remix_userid"); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"success":0,"error":"Access denied"}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":1,"books":[
				{"id":115763862,"title":"Dune","author":"Herbert, Frank","year":1965,"language":"English",
				 "filesize":1130161,"extension":"EPUB","md5":"5C04C51CE66DE8B6D996C98DB60597FC",
				 "href":"https://example.org/book/x","hash":"1d57a4","dl":"/dl/abc"},
				{"id":"42","title":"Old style","author":"A","year":"","language":"italian",
				 "filesize":10,"extension":"pdf","hash":"ffff"}]}`))
		case r.URL.Path == "/eapi/book/115763862/1d57a4/file":
			fileCalls.Add(1)
			_, _ = fmt.Fprintf(w, `{"success":1,"file":{"downloadLink":"%s/cdn/dune.epub?expires=300","extension":"epub","allowDownload":true}}`, srv.URL)
		case r.URL.Path == "/eapi/book/42/ffff/file":
			_, _ = w.Write([]byte(`{"success":1,"file":{"downloadLink":"","allowDownload":false}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"success":0,"error":"not found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newAPISource(mirror string) *Source {
	cfg := config.Config{
		ZLibMirrors: []string{mirror}, SearchTimeout: 5 * time.Second, HTTPUserAgent: "test",
		ZLibEmail: "a@example.org", ZLibPassword: "x",
	}
	return New(cfg, sources.NewHTTPClient(cfg), nil)
}

func TestSearchAPIReadsNumbersAndStrings(t *testing.T) {
	var calls atomic.Int32
	src := newAPISource(fakeAPI(t, &calls).URL)

	items, err := src.Search(context.Background(), sources.Query{Text: "dune"})
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	a, b := items[0], items[1]
	if a.RemoteKey != "115763862:1d57a4" || a.Year != "1965" || a.Format != "epub" || a.Language != "English" ||
		a.MD5 != "5c04c51ce66de8b6d996c98db60597fc" || a.SizeBytes != 1130161 || a.InfoURL != "https://example.org/book/x" {
		t.Fatalf("first book: %+v", a)
	}
	if b.RemoteKey != "42:ffff" || b.Year != "" || b.Format != "pdf" {
		t.Fatalf("second book: %+v", b)
	}
}

func TestResolveAPICachesTheLink(t *testing.T) {
	var calls atomic.Int32
	srv := fakeAPI(t, &calls)
	src := newAPISource(srv.URL)

	for i := 0; i < 3; i++ {
		link, name, err := src.Resolve(context.Background(), "115763862:1d57a4")
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if link != srv.URL+"/cdn/dune.epub?expires=300" || name != "115763862.epub" {
			t.Fatalf("link=%q name=%q", link, name)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("download link requested %d times, want 1 (each request can cost a daily download)", n)
	}
}

func TestResolveAPIReportsRefusedDownload(t *testing.T) {
	var calls atomic.Int32
	src := newAPISource(fakeAPI(t, &calls).URL)
	_, _, err := src.Resolve(context.Background(), "42:ffff")
	if err == nil || !strings.Contains(err.Error(), "daily limit") {
		t.Fatalf("expected a refusal, got %v", err)
	}
}

// The settings must come from config.Load: it used to fill ZLibURL, which
// pinned the API to the first mirror.
func TestAPIUsesHealthyMirrorWithLoadedConfig(t *testing.T) {
	var calls atomic.Int32
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	alive := fakeAPI(t, &calls).URL
	t.Setenv("API_KEY", "k")
	t.Setenv("ZLIB_URL", "")
	t.Setenv("ZLIB_MIRRORS", dead.URL+","+alive)
	t.Setenv("ZLIB_EMAIL", "a@example.org")
	t.Setenv("ZLIB_PASSWORD", "x")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	src := New(cfg, sources.NewHTTPClient(cfg), sources.NewHealth())
	items, err := src.Search(context.Background(), sources.Query{Text: "dune"})
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
}

func TestEmptyAPIResultIsNotAnError(t *testing.T) {
	var pages atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rpc.php":
			_, _ = w.Write([]byte(`{"response":{"user_id":1}}`))
		case "/eapi/book/search":
			_, _ = w.Write([]byte(`{"success":1,"books":[]}`))
		default:
			pages.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`<title>Checking your browser ...</title>`))
		}
	}))
	defer srv.Close()
	items, err := newAPISource(srv.URL).Search(context.Background(), sources.Query{Text: "dune"})
	if err != nil || len(items) != 0 || pages.Load() != 0 {
		t.Fatalf("items=%d err=%v pages=%d", len(items), err, pages.Load())
	}
}

// Whatever is wrong with the first mirror, searches and grabs must go on with
// the second, and remember it.
func TestAPIFailsOverToNextMirror(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	for name, broken := range map[string]http.HandlerFunc{
		"unreachable": nil,
		"browser check": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`<title>Checking your browser</title>`))
		},
		"json error 503": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"temporarily unavailable"}`))
		},
		"parked page": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`<html>for sale</html>`)) },
		"cut off": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte(`{"resp`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			first := dead.URL
			if broken != nil {
				srv := httptest.NewServer(broken)
				defer srv.Close()
				first = srv.URL
			}
			cfg := config.Config{
				ZLibMirrors: []string{first, fakeAPI(t, &calls).URL}, SearchTimeout: 5 * time.Second,
				ZLibEmail: "a@example.org", ZLibPassword: "x",
			}
			health := sources.NewHealth()
			src := New(cfg, sources.NewHTTPClient(cfg), health)
			if _, _, err := src.Resolve(context.Background(), "115763862:1d57a4"); err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if !health.IsDown(src.Name(), first) {
				t.Error("broken mirror not marked down")
			}
			src.CheckMirrors(context.Background())
			if !health.IsDown(src.Name(), first) {
				t.Error("the probe does not agree with the search")
			}
			health.Report(src.Name(), cfg.ZLibMirrors[1], false, "stale") // both down: all are tried
			if items, err := src.Search(context.Background(), sources.Query{Text: "dune"}); err != nil || len(items) != 2 {
				t.Fatalf("items=%d err=%v", len(items), err)
			}
		})
	}
}

func TestHangingLoginDoesNotBlockOtherMirror(t *testing.T) {
	var calls atomic.Int32
	stop := make(chan struct{})
	started := make(chan struct{}, 1)
	hang := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		started <- struct{}{}
		<-stop
	}))
	defer hang.Close()
	defer close(stop)
	good := fakeAPI(t, &calls).URL
	cfg := config.Config{
		ZLibMirrors: []string{hang.URL, good}, SearchTimeout: 5 * time.Second,
		ZLibEmail: "a@example.org", ZLibPassword: "x",
	}
	src := New(cfg, sources.NewHTTPClient(cfg), nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _, _ = src.login(ctx, hang.URL) }()
	<-started

	quick, done := context.WithTimeout(context.Background(), 2*time.Second)
	defer done()
	if _, err := src.login(quick, good); err != nil {
		t.Fatalf("other mirror blocked: %v", err)
	}
	short, done2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer done2()
	if _, err := src.login(short, hang.URL); err == nil {
		t.Fatal("waiting for a login must end with the request")
	}
}

// Grabs that queue for the login of a hanging mirror must move on together.
func TestWaitersShareAFailedLogin(t *testing.T) {
	var calls, logins atomic.Int32
	stop := make(chan struct{})
	hang := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		logins.Add(1)
		<-stop
	}))
	defer hang.Close()
	defer close(stop)
	cfg := config.Config{
		ZLibMirrors: []string{hang.URL, fakeAPI(t, &calls).URL}, SearchTimeout: 500 * time.Millisecond,
		ZLibEmail: "a@example.org", ZLibPassword: "x",
	}
	src := New(cfg, sources.NewHTTPClient(cfg), sources.NewHealth())
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := src.Resolve(context.Background(), "115763862:1d57a4"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := logins.Load(); n > 2 {
		t.Fatalf("%d logins on the hanging mirror", n)
	}
}

// A login that failed only because its request had little time left must not
// fail the requests waiting for it.
func TestWaiterLogsInAfterAnotherRanOutOfTime(t *testing.T) {
	started := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		started <- struct{}{}
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte(`{"errors":[],"response":{"user_id":1,"user_key":"k"}}`))
	}))
	defer srv.Close()
	src := newAPISource(srv.URL)
	short, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	failed := make(chan error, 1)
	go func() {
		_, err := src.login(short, srv.URL)
		failed <- err
	}()
	<-started
	if _, err := src.login(context.Background(), srv.URL); err != nil {
		t.Fatalf("waiter got the other request's failure: %v", err)
	}
	if err := <-failed; err == nil {
		t.Fatal("the first login should have run out of time")
	}
}

// Mirrors on a subdomain may set cookies for the parent domain. After a
// restart and an expired session, only the new cookie may be sent.
func TestNewLoginReplacesRestoredCookies(t *testing.T) {
	var logins, valid atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rpc.php" {
			n := logins.Add(1)
			valid.Store(n)
			http.SetCookie(w, &http.Cookie{Name: "remix_userkey", Value: fmt.Sprint(n), Path: "/", Domain: "books.test"})
			_, _ = w.Write([]byte(`{"errors":[],"response":{"user_id":1,"user_key":"k"}}`))
			return
		}
		if c := r.CookiesNamed("remix_userkey"); len(c) != 1 || c[0].Value != fmt.Sprint(valid.Load()) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"success":0,"error":"Access denied"}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":1,"books":[]}`))
	}))
	defer srv.Close()
	const mirror = "http://www.books.test"
	cfg := config.Config{
		ZLibMirrors: []string{mirror}, SearchTimeout: 5 * time.Second, DataDir: t.TempDir(),
		ZLibEmail: "a@example.org", ZLibPassword: "x",
	}
	start := func() *Source {
		src := New(cfg, sources.NewHTTPClient(cfg), nil)
		src.apiClient.Transport = &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, srv.Listener.Addr().String())
		}}
		return src
	}
	if _, err := start().login(context.Background(), mirror); err != nil {
		t.Fatal(err)
	}
	valid.Store(-1) // the saved session expires
	if _, err := start().Search(context.Background(), sources.Query{Text: "dune", Limit: 10}); err != nil {
		t.Fatalf("search after a new login: %v", err)
	}
	if n := logins.Load(); n != 2 {
		t.Fatalf("%d logins, want 2", n)
	}
}
