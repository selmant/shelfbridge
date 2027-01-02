package search

import (
	"github.com/selmant/shelfbridge/internal/model"
)

func Dedupe(items []model.Release) []model.Release {
	seen := make(map[string]int, len(items))
	out := make([]model.Release, 0, len(items))
	for _, item := range items {
		key := item.Fingerprint()
		if idx, ok := seen[key]; ok {
			if better(item, out[idx]) {
				out[idx] = item
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, item)
	}
	return out
}

// better prefers the more useful format, and between equal copies the source
// with fewer limits: Z-Library accounts have a small daily download quota.
func better(a, b model.Release) bool {
	if as, bs := dedupeScore(a), dedupeScore(b); as != bs {
		return as > bs
	}
	return sourceOrder[a.Source] > sourceOrder[b.Source]
}

func dedupeScore(r model.Release) int {
	s := formatScore(r.Format)
	if r.Magnet != "" {
		s += 100
	}
	return s
}
