package sources

import (
	"context"

	"github.com/selmant/annaindexer/internal/model"
)

type Query struct {
	Text     string
	Author   string
	Title    string
	Limit    int
	Category model.Category
}

type Searcher interface {
	Name() model.SourceName
	Search(ctx context.Context, q Query) ([]model.Release, error)
}

type Resolver interface {
	Name() model.SourceName
	Resolve(ctx context.Context, remoteKey string) (directURL string, filename string, err error)
}

type Registry struct {
	Searchers []Searcher
	Resolvers map[model.SourceName]Resolver
}

func (r Registry) ResolverFor(source model.SourceName) (Resolver, bool) {
	if r.Resolvers == nil {
		return nil, false
	}
	res, ok := r.Resolvers[source]
	return res, ok
}
