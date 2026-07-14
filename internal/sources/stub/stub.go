package stub

import (
	"context"
	"strings"

	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
)

type Source struct{}

func New() *Source {
	return &Source{}
}

func (s *Source) Name() model.SourceName {
	return model.SourceStub
}

var catalog = []model.Release{
	{
		Source: model.SourceStub, RemoteKey: "dune-epub", Title: "Dune", Author: "Frank Herbert",
		Year: "1965", Language: "en", Format: "epub", SizeBytes: 1200000,
		MD5: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Category: model.CategoryEBook,
	},
	{
		Source: model.SourceStub, RemoteKey: "dune-pdf", Title: "Dune", Author: "Frank Herbert",
		Year: "1965", Language: "en", Format: "pdf", SizeBytes: 4500000,
		Category: model.CategoryEBook,
	},
	{
		Source: model.SourceStub, RemoteKey: "wind-epub", Title: "The Name of the Wind", Author: "Patrick Rothfuss",
		Year: "2007", Language: "en", Format: "epub", SizeBytes: 980000, Category: model.CategoryEBook,
	},
	{
		Source: model.SourceStub, RemoteKey: "1984-epub", Title: "1984", Author: "George Orwell",
		Year: "1949", Language: "en", Format: "epub", SizeBytes: 420000, Category: model.CategoryEBook,
	},
	{
		Source: model.SourceStub, RemoteKey: "leagues-epub", Title: "Twenty Thousand Leagues Under the Sea", Author: "Jules Verne",
		Year: "1870", Language: "en", Format: "epub", SizeBytes: 512000,
		MD5: "0123456789abcdef0123456789abcdef", Category: model.CategoryEBook,
	},
}

func (s *Source) Search(_ context.Context, q sources.Query) ([]model.Release, error) {
	query := strings.ToLower(strings.TrimSpace(sources.BuildQueryText(q)))
	if query == "" {
		return nil, nil
	}
	var out []model.Release
	for _, book := range catalog {
		blob := strings.ToLower(book.Title + " " + book.Author)
		if strings.Contains(blob, query) || queryMatches(query, blob) {
			out = append(out, book)
		}
	}
	return out, nil
}

func queryMatches(query, blob string) bool {
	for _, w := range strings.Fields(query) {
		if len(w) < 3 {
			continue
		}
		if strings.Contains(blob, w) {
			return true
		}
	}
	return false
}

func (s *Source) Resolve(_ context.Context, remoteKey string) (string, string, error) {
	return "https://example.com/" + remoteKey + ".epub", remoteKey + ".epub", nil
}

var _ sources.Searcher = (*Source)(nil)
var _ sources.Resolver = (*Source)(nil)
