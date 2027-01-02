package search

import (
	"testing"

	"github.com/selmant/shelfbridge/internal/model"
)

func titles(items []model.Release) string {
	s := ""
	for _, i := range items {
		s += i.Title
	}
	return s
}

func TestFilterByLanguage(t *testing.T) {
	items := []model.Release{
		{Title: "a", Language: "en"},
		{Title: "b", Language: "Italian"},
		{Title: "c", Language: "Russian"},
		{Title: "d", Language: ""},
		{Title: "e", Language: "German; French"},
	}
	if got := titles(FilterByLanguage(items, nil, true)); got != "abcde" {
		t.Errorf("no filter: %q", got)
	}
	if got := titles(FilterByLanguage(items, []string{"en", "it", "fr"}, true)); got != "abde" {
		t.Errorf("keep unknown: %q", got)
	}
	if got := titles(FilterByLanguage(items, []string{"en", "it", "fr"}, false)); got != "abe" {
		t.Errorf("drop unknown: %q", got)
	}
}

func TestFilterOutAudiobooks(t *testing.T) {
	items := []model.Release{
		NormalizeReleaseCategory(model.Release{Title: "a", Format: "epub"}),
		NormalizeReleaseCategory(model.Release{Title: "b", Format: "m4b"}),
		NormalizeReleaseCategory(model.Release{Title: "c", Format: "mp3"}),
		NormalizeReleaseCategory(model.Release{Title: "d", Format: "pdf"}),
	}
	if got := titles(FilterOutAudiobooks(items)); got != "ad" {
		t.Fatalf("got %q", got)
	}
}
