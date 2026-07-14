package search

import (
	"testing"

	"github.com/selmant/shelfbridge/internal/model"
)

func TestFilterRelevantDune(t *testing.T) {
	items := []model.Release{
		{Title: "Dune", Author: "Frank Herbert", Category: model.CategoryEBook},
		{Title: "Twenty Thousand Leagues Under the Sea", Author: "Jules Verne", Category: model.CategoryEBook},
	}
	out := FilterRelevant(items, "Dune", "Frank Herbert")
	if len(out) != 1 {
		t.Fatalf("len = %d", len(out))
	}
}

func TestFilterRelevantStopWords(t *testing.T) {
	items := []model.Release{
		{Title: "The Name of the Wind", Author: "Patrick Rothfuss", Category: model.CategoryEBook},
	}
	out := FilterRelevant(items, "The Name of the Wind", "Patrick Rothfuss")
	if len(out) != 1 {
		t.Fatalf("len = %d", len(out))
	}
}

func TestFilterByMediaCategory(t *testing.T) {
	items := []model.Release{
		{Title: "A", Format: "epub", Category: model.CategoryEBook},
		{Title: "B", Format: "mp3", Category: model.CategoryAudiobook},
	}
	out := FilterByMediaCategory(items, model.CategoryEBook)
	if len(out) != 1 || out[0].Title != "A" {
		t.Fatalf("got %#v", out)
	}
}
