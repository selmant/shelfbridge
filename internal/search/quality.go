package search

import (
	"regexp"
	"strings"

	"github.com/selmant/shelfbridge/internal/model"
)

var splitReleaseRe = regexp.MustCompile(`(?i)(?:\bpart\s*\d|\bpart\s*(?:one|two|three|1|2|3)\b|\d\s*/\s*\d|\b\d+\s+of\s+\d+\b|\bvol\.?\s*\d+\s*of\s*\d|part\s*\d-\d|\(\s*part\s*\d)`)

func IsSplitRelease(r model.Release) bool {
	blob := r.Title + " " + r.DisplayName()
	return splitReleaseRe.MatchString(blob)
}

// FilterForAutoGrab narrows results for t=book queries (Bindery auto-grab).
// Manual t=search still returns the full ranked list.
func FilterForAutoGrab(items []model.Release) []model.Release {
	out := make([]model.Release, 0, len(items))
	for _, r := range items {
		if IsSplitRelease(r) {
			continue
		}
		out = append(out, r)
	}
	out = preferFormatWhenAvailable(out, "epub", []string{"azw3", "mobi", "pdf"})
	out = preferFormatWhenAvailable(out, "m4b", []string{"mp3", "aac", "ogg"})
	return out
}

func preferFormatWhenAvailable(items []model.Release, preferred string, dropIfPreferred []string) []model.Release {
	hasPreferred := false
	for _, r := range items {
		if strings.EqualFold(strings.TrimPrefix(r.Format, "."), preferred) {
			hasPreferred = true
			break
		}
	}
	if !hasPreferred {
		return items
	}
	drop := make(map[string]bool, len(dropIfPreferred))
	for _, f := range dropIfPreferred {
		drop[strings.ToLower(f)] = true
	}
	filtered := make([]model.Release, 0, len(items))
	for _, r := range items {
		ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(r.Format), "."))
		if drop[ext] {
			continue
		}
		filtered = append(filtered, r)
	}
	return filtered
}
