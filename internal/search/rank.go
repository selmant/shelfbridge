package search

import (
	"sort"
	"strings"

	"github.com/selmant/annaindexer/internal/model"
)

var ebookFormatOrder = map[string]int{
	"epub": 100,
	"azw3": 40,
	"mobi": 35,
	"fb2":  30,
	"djvu": 25,
	"pdf":  20,
}

var audioFormatOrder = map[string]int{
	"m4b":  100,
	"mp3":  90,
	"flac": 80,
	"aac":  70,
	"ogg":  60,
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
		as := isSplit(a)
		bs := isSplit(b)
		if as != bs {
			return !as
		}
		afs := formatScore(a.Format)
		bfs := formatScore(b.Format)
		if afs != bfs {
			return afs > bfs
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

func isSplit(r model.Release) bool {
	return IsSplitRelease(r)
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
