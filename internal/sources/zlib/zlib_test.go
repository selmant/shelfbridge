package zlib

import (
	"testing"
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
