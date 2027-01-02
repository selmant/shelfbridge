package libgen

import (
	"context"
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
	return New(cfg, sources.NewHTTPClient(cfg)).Search(context.Background(), sources.Query{Text: "dune"})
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
