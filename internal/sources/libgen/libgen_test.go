package libgen

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
)

func TestParseSearchHTMLLegacy(t *testing.T) {
	html, err := os.ReadFile(filepath.Join("testdata", "search.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	items := ParseSearchHTML(string(html), "https://libgen.li")
	if len(items) == 0 {
		t.Fatal("expected items")
	}
	if items[0].MD5 == "" {
		t.Fatalf("missing md5: %+v", items[0])
	}
}

func TestParseSearchHTMLModern(t *testing.T) {
	html, err := os.ReadFile(filepath.Join("testdata", "search_live.html"))
	if err != nil {
		t.Skip("live fixture missing")
	}
	items := ParseSearchHTML(string(html), "https://libgen.li")
	if len(items) < 5 {
		t.Fatalf("expected many items, got %d", len(items))
	}
	var hasDune bool
	for _, item := range items {
		if strings.Contains(strings.ToLower(item.Title), "dune") {
			hasDune = true
		}
		if item.Source != model.SourceLibgen {
			t.Fatalf("wrong source: %s", item.Source)
		}
		if item.MD5 == "" {
			t.Fatalf("missing md5 on %+v", item)
		}
	}
	if !hasDune {
		t.Fatal("expected dune in results")
	}
}

func TestExtractKeyedGetURL(t *testing.T) {
	html, err := os.ReadFile(filepath.Join("testdata", "ads.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	got, err := ExtractKeyedGetURL(string(html), "https://libgen.li/ads.php?md5=3396318c97ba9cda5cce7792ccb1ccf4")
	if err != nil {
		t.Fatalf("ExtractKeyedGetURL: %v", err)
	}
	if !strings.Contains(got, "get.php?md5=3396318c97ba9cda5cce7792ccb1ccf4&key=") {
		t.Fatalf("unexpected url: %s", got)
	}
	if !strings.HasPrefix(got, "https://libgen.li/") {
		t.Fatalf("expected absolute libgen.li url, got %s", got)
	}
}

func searchAgainst(t *testing.T, page string) ([]model.Release, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(page))
	}))
	t.Cleanup(srv.Close)
	cfg := config.Config{LibgenMirrors: []string{srv.URL}, SearchTimeout: 5 * time.Second}
	return New(cfg, sources.NewHTTPClient(cfg), nil).Search(context.Background(), sources.Query{Text: "dune"})
}

func TestSearchReportsMirrorThatIsNotLibgen(t *testing.T) {
	_, err := searchAgainst(t, `<html><head><title>Libgen</title></head><body><div id="__nuxt"></div></body></html>`)
	if err == nil || !strings.Contains(err.Error(), "LIBGEN_MIRRORS") {
		t.Fatalf("expected a mirror error, got %v", err)
	}
}

func TestSearchEmptyResultIsNotAnError(t *testing.T) {
	items, err := searchAgainst(t, `<html><head><title>Library Genesis</title></head><body><form><input name="req" value="dune"></form></body></html>`)
	if err != nil || len(items) != 0 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
}

func TestIsSearchPageFixtures(t *testing.T) {
	for _, name := range []string{"search.html", "search_live.html"} {
		html, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			continue
		}
		if !IsSearchPage(string(html)) {
			t.Errorf("%s not recognised as a search page", name)
		}
	}
}

func TestSearchSkipsMirrorKnownDownAndCheckRevivesIt(t *testing.T) {
	page := `<html><body><form><input name="req"></form></body></html>`
	var hitsA, hitsB int
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hitsA++; _, _ = w.Write([]byte(page)) }))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hitsB++; _, _ = w.Write([]byte(page)) }))
	defer b.Close()

	cfg := config.Config{LibgenMirrors: []string{a.URL, b.URL}, SearchTimeout: 5 * time.Second}
	health := sources.NewHealth()
	src := New(cfg, sources.NewHTTPClient(cfg), health)

	health.Report(model.SourceLibgen, a.URL, false, "was down")
	if _, err := src.Search(context.Background(), sources.Query{Text: "dune"}); err != nil {
		t.Fatalf("Search: %v", err)
	}
	if hitsA != 0 || hitsB == 0 {
		t.Fatalf("down mirror asked %d times, healthy one %d", hitsA, hitsB)
	}

	src.CheckMirrors(context.Background())
	if hitsA == 0 {
		t.Fatal("the check must probe mirrors that are down")
	}
	if health.IsDown(model.SourceLibgen, a.URL) {
		t.Fatal("mirror not revived by the check")
	}
}

func TestLogsHideMirrorCredentials(t *testing.T) {
	var log bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(prev)
	url := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<title>other</title>")) })
	for _, mirror := range []string{strings.Replace(url, "//", "//bob:hunter2@", 1), "http://bob:hunter2@127.0.0.1:1"} {
		cfg := config.Config{LibgenMirrors: []string{mirror}, LibgenDLMirrors: []string{mirror}, SearchTimeout: 5 * time.Second}
		src := New(cfg, sources.NewHTTPClient(cfg), sources.NewHealth())
		_, err1 := src.Search(context.Background(), sources.Query{Text: "x"})
		_, _, err2 := src.Resolve(context.Background(), "abc")
		if all := fmt.Sprint(log.String(), err1, err2); err2 == nil || strings.Contains(all, "bob") || strings.Contains(all, "hunter2") {
			t.Fatalf("credentials shown: %s", all)
		}
	}
}

const emptyPage = `<html><body><form><input name="req"></form></body></html>`

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func hang(t *testing.T) string {
	t.Helper()
	stop := make(chan struct{})
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(stop) })
	return url
}

func fixture(t *testing.T) []byte {
	t.Helper()
	page, err := os.ReadFile(filepath.Join("testdata", "search.html"))
	if err != nil {
		t.Fatal(err)
	}
	return page
}

// A stale "down" must not cost results when the other mirror fails.
func TestSearchFallsBackToDownMirror(t *testing.T) {
	page := fixture(t)
	a := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(page) })
	b := serve(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	cfg := config.Config{LibgenMirrors: []string{a, b}, SearchTimeout: 5 * time.Second}
	health := sources.NewHealth()
	health.Report(model.SourceLibgen, a, false, "was down")
	items, err := New(cfg, sources.NewHTTPClient(cfg), health).Search(context.Background(), sources.Query{Text: "x"})
	if err != nil || len(items) == 0 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	if health.IsDown(model.SourceLibgen, a) || !health.IsDown(model.SourceLibgen, b) {
		t.Fatal("state not updated by the search")
	}
}

func TestCheckMirrorsGetsPastHangingMirror(t *testing.T) {
	a := hang(t)
	b := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(emptyPage)) })
	cfg := config.Config{LibgenMirrors: []string{a, b}, SearchTimeout: 200 * time.Millisecond}
	health := sources.NewHealth()
	health.Report(model.SourceLibgen, b, false, "was down")
	New(cfg, sources.NewHTTPClient(cfg), health).CheckMirrors(context.Background())
	if !health.IsDown(model.SourceLibgen, a) || health.IsDown(model.SourceLibgen, b) {
		t.Fatalf("state: %+v", health.Snapshot())
	}
}

// The first search runs out of time on the hanging mirror; the next one must
// start with the other.
func TestSearchLearnsFromHangingMirror(t *testing.T) {
	page := fixture(t)
	b := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(page) })
	cfg := config.Config{LibgenMirrors: []string{hang(t), b}, SearchTimeout: 300 * time.Millisecond}
	src := New(cfg, sources.NewHTTPClient(cfg), sources.NewHealth())
	search := func() int {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.SearchTimeout)
		defer cancel()
		items, _ := src.Search(ctx, sources.Query{Text: "x"})
		return len(items)
	}
	search()
	time.Sleep(500 * time.Millisecond) // the rate limit would eat the short timeout
	if search() == 0 {
		t.Fatal("the hanging mirror was asked first again")
	}
}
