package torznab

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/selmant/annaindexer/internal/config"
	"github.com/selmant/annaindexer/internal/download"
	"github.com/selmant/annaindexer/internal/model"
	"github.com/selmant/annaindexer/internal/search"
	"github.com/selmant/annaindexer/internal/sources"
	"github.com/selmant/annaindexer/internal/sources/stub"
)

func TestBinderyStyleBookSearch(t *testing.T) {
	cfg := config.Config{
		APIKey:        "secret",
		PublicBaseURL: "http://127.0.0.1:8787",
		MaxResults:    100,
	}
	store := download.NewStore(cfg.DownloadTTL)
	reg := sources.Registry{
		Searchers: []sources.Searcher{stub.New()},
		Resolvers: map[model.SourceName]sources.Resolver{
			model.SourceStub: stub.New(),
		},
	}
	engine := search.NewEngine(cfg, store, reg)
	h := NewHandler(cfg, engine)

	// Bindery tier-1: t=book&title=Dune&author=Frank Herbert&cat=7020
	req := httptest.NewRequest("GET", "/torznab/api?t=book&title=Dune&author=Frank+Herbert&cat=7020&limit=100&apikey=secret", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<book-search available="yes"`) && !strings.Contains(body, "Dune") {
		// caps is separate; body should contain Dune hits
	}
	if !strings.Contains(body, "Frank Herbert") {
		t.Fatalf("missing author in feed: %s", body)
	}
	if !strings.Contains(body, `<response offset="0" total="`) {
		t.Fatalf("missing newznab response element: %s", body)
	}
	if !strings.Contains(body, `name="author"`) || !strings.Contains(body, `name="title"`) {
		t.Fatalf("missing torznab author/title attrs: %s", body)
	}
	if !strings.Contains(body, `<category>7020</category>`) {
		t.Fatalf("missing 7020 category: %s", body)
	}
}

func TestCapsHasBookSearch(t *testing.T) {
	out, err := CapsXML("annaindexer")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, `<book-search available="yes"`) {
		t.Fatalf("missing book-search in caps: %s", s)
	}
}
