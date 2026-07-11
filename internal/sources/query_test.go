package sources

import "testing"

func TestBuildQueryText(t *testing.T) {
	if got := BuildQueryText(Query{Text: "dune"}); got != "dune" {
		t.Fatalf("got %q", got)
	}
	got := BuildQueryText(Query{Author: "Herbert", Title: "Dune"})
	if got != "Herbert Dune" {
		t.Fatalf("got %q", got)
	}
}
