package search

import (
	"testing"

	"github.com/selmant/shelfbridge/internal/model"
)

func TestIsSplitRelease(t *testing.T) {
	cases := []struct {
		title string
		want  bool
	}{
		{"Lord of Chaos", false},
		{"Lord of Chaos (Part 2/2)", true},
		{"Eye of the World part 1-2", true},
		{"Words of Radiance (1 of 5)", true},
	}
	for _, tc := range cases {
		got := IsSplitRelease(model.Release{Title: tc.title})
		if got != tc.want {
			t.Fatalf("%q: got %v want %v", tc.title, got, tc.want)
		}
	}
}

func TestFilterForAutoGrabDropsSplitsAndAzw3WhenEpubExists(t *testing.T) {
	items := []model.Release{
		{Title: "Lord of Chaos (Part 1/2)", Format: "epub"},
		{Title: "Lord of Chaos", Format: "azw3"},
		{Title: "Lord of Chaos", Format: "epub"},
	}
	out := FilterForAutoGrab(items)
	if len(out) != 1 {
		t.Fatalf("len=%d want 1: %+v", len(out), out)
	}
	if out[0].Format != "epub" {
		t.Fatalf("format=%q", out[0].Format)
	}
}

func TestSortDemotesSplitReleases(t *testing.T) {
	items := []model.Release{
		{Title: "Lord of Chaos (Part 1/2)", Format: "azw3", Language: "en"},
		{Title: "Lord of Chaos", Format: "epub", Language: "en"},
	}
	Sort(items)
	if items[0].Format != "epub" || items[0].Title != "Lord of Chaos" {
		t.Fatalf("first=%+v", items[0])
	}
}
