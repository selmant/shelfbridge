package annas

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/sources"
)

func TestParseSearchHTML(t *testing.T) {
	html := `
	<div class="leading-[1.2]">English [en] · EPUB · 1.5MB · 2020</div>
	<a href="/md5/0123456789abcdef0123456789abcdef">Fitzgerald, F. Scott - The Great Gatsby</a>
	<div class="leading-[1.2]">English [en] · PDF · 2.3MB · 2019</div>
	<a href="/md5/fedcba9876543210fedcba9876543210fe">Another Book Title</a>
	`
	seen := make(map[string]bool)
	items := ParseSearchHTML(html, "annas-archive.gl", seen)
	if len(items) != 2 {
		t.Fatalf("items = %d", len(items))
	}
	if items[0].MD5 != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("md5 = %q", items[0].MD5)
	}
	if items[0].Author == "" {
		t.Fatal("expected author parsed")
	}
	if !strings.EqualFold(items[0].Format, "epub") {
		t.Fatalf("format = %q", items[0].Format)
	}
	if items[0].Magnet != "" {
		t.Fatalf("search must not stamp shared magnet, got %q", items[0].Magnet)
	}
}

func TestExtractLibgenAdsURLs(t *testing.T) {
	html := `
	<a href="https://libgen.li/ads.php?md5=a221184609976c4fda562fa21c6d9315">Libgen</a>
	<a href="/fast_download/a221184609976c4fda562fa21c6d9315/0/0">fast</a>
	<a href="/slow_download/a221184609976c4fda562fa21c6d9315/0/0">slow</a>
	`
	got := extractLibgenAdsURLs(html)
	if len(got) != 1 || !strings.Contains(got[0], "libgen.li/ads.php") {
		t.Fatalf("got %#v", got)
	}
}

func TestParseFormatLang(t *testing.T) {
	cases := map[string][2]string{
		"English [en] · EPUB · 1.5MB · 2020":    {"epub", "en"},
		"Italian [it] · EPUB · 1.5MB":           {"epub", "it"},
		"German [de], English [en] · PDF · 2MB": {"pdf", "de/en"},
		"Chinese [zh-Hant] · MOBI · 2MB":        {"mobi", "zh"},
		"English · EPUB":                        {"epub", "en"},
		"EPUB · 1.5MB":                          {"epub", ""},
	}
	for meta, want := range cases {
		format, lang := parseFormatLang(meta)
		if format != want[0] || lang != want[1] {
			t.Errorf("parseFormatLang(%q) = %q, %q, want %v", meta, format, lang, want)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSearchUpdatesHealth(t *testing.T) {
	status := http.StatusOK
	cfg := config.Config{AnnasDomain: "annas.invalid", SearchTimeout: 5 * time.Second}
	client := sources.NewHTTPClient(cfg)
	client.Client().Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("<html></html>")), Request: r}, nil
	})
	health := sources.NewHealth()
	src := New(cfg, client, health)
	for _, step := range []struct {
		status int
		down   bool
	}{{http.StatusBadGateway, true}, {http.StatusOK, false}} {
		status = step.status
		_, _ = src.Search(context.Background(), sources.Query{Text: "dune"})
		if got := health.IsDown(src.Name(), "https://annas.invalid"); got != step.down {
			t.Errorf("after HTTP %d: down = %v", step.status, got)
		}
	}
}
