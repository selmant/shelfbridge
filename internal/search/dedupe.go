package search

import (
	"github.com/selmant/annaindexer/internal/model"
)

func Dedupe(items []model.Release) []model.Release {
	seen := make(map[string]int, len(items))
	out := make([]model.Release, 0, len(items))
	for _, item := range items {
		key := item.Fingerprint()
		if idx, ok := seen[key]; ok {
			if dedupeScore(item) > dedupeScore(out[idx]) {
				out[idx] = item
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, item)
	}
	return out
}

func dedupeScore(r model.Release) int {
	s := formatScore(r.Format)
	if r.Magnet != "" {
		s += 100
	}
	return s
}
