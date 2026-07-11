package search

import (
	"sort"
	"strings"

	"github.com/selmant/annaindexer/internal/model"
)

var ebookFormatOrder = map[string]int{
	"epub": 100,
	"azw3": 90,
	"mobi": 80,
	"fb2":  70,
	"djvu": 60,
	"pdf":  50,
}

var audioFormatOrder = map[string]int{
	"m4b": 100,
	"mp3": 90,
	"flac": 80,
	"aac": 70,
	"ogg": 60,
}

var sourceOrder = map[model.SourceName]int{
	model.SourceLibgen: 30,
	model.SourceAnnas:  20,
	model.SourceZLib:   10,
	model.SourceStub:   0,
}

func Sort(items []model.Release) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		as := formatScore(a.Format)
		bs := formatScore(b.Format)
		if as != bs {
			return as > bs
		}
		if a.SizeBytes != b.SizeBytes {
			return a.SizeBytes > b.SizeBytes
		}
		if sourceOrder[a.Source] != sourceOrder[b.Source] {
			return sourceOrder[a.Source] > sourceOrder[b.Source]
		}
		return a.DisplayName() < b.DisplayName()
	})
}

func formatScore(format string) int {
	ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), "."))
	if v, ok := ebookFormatOrder[ext]; ok {
		return v
	}
	if v, ok := audioFormatOrder[ext]; ok {
		return v
	}
	return 0
}
