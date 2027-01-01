package torznab

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/selmant/shelfbridge/internal/config"
)

func TestCapsXML(t *testing.T) {
	out, err := CapsXML("shelfbridge-libgen")
	if err != nil {
		t.Fatalf("CapsXML: %v", err)
	}
	if !strings.Contains(string(out), `<book-search available="yes"`) {
		t.Fatalf("missing book-search: %s", out)
	}
	if !strings.Contains(string(out), `title="shelfbridge-libgen"`) {
		t.Fatalf("missing indexer title: %s", out)
	}
}

func TestHandlerUnauthorized(t *testing.T) {
	cfg := config.Config{APIKey: "secret", PublicBaseURL: "http://127.0.0.1:8787", MaxResults: 100}
	h := NewHandler(cfg, nil)
	req := httptest.NewRequest("GET", "/torznab/api?t=caps", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestCapsXMLWithoutAudiobooks(t *testing.T) {
	out, err := CapsXMLFor("shelfbridge", false)
	if err != nil {
		t.Fatalf("CapsXMLFor: %v", err)
	}
	if strings.Contains(string(out), "3030") || !strings.Contains(string(out), "7020") {
		t.Fatalf("unexpected categories: %s", out)
	}
}
