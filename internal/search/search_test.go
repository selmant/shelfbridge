package search

import (
	"testing"

	"github.com/selmant/shelfbridge/internal/model"
)

func TestDedupePrefersMagnet(t *testing.T) {
	items := []model.Release{
		{Title: "A", Author: "B", Format: "pdf", MD5: "0123456789abcdef0123456789abcdef"},
		{Title: "A", Author: "B", Format: "epub", MD5: "0123456789abcdef0123456789abcdef", Magnet: "magnet:?xt=urn:btih:abc"},
	}
	out := Dedupe(items)
	if len(out) != 1 {
		t.Fatalf("len = %d", len(out))
	}
	if out[0].Magnet == "" {
		t.Fatal("expected magnet duplicate kept")
	}
}

func TestSortPrefersEpub(t *testing.T) {
	items := []model.Release{
		{Title: "A", Format: "pdf"},
		{Title: "B", Format: "epub"},
	}
	Sort(items)
	if items[0].Format != "epub" {
		t.Fatalf("first = %q", items[0].Format)
	}
}
