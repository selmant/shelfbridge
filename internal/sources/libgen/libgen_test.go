package libgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/selmant/shelfbridge/internal/model"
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
