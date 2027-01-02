package search

import "github.com/selmant/shelfbridge/internal/model"

// FilterByLanguage keeps releases written in one of the allowed languages
// (two-letter codes). A release that names several languages is kept when
// any of them is allowed. Releases without a language are kept only when
// keepUnknown is set. An empty allowed list keeps everything.
func FilterByLanguage(items []model.Release, allowed []string, keepUnknown bool) []model.Release {
	if len(allowed) == 0 {
		return items
	}
	want := make(map[string]bool, len(allowed))
	for _, a := range allowed {
		want[a] = true
	}
	out := make([]model.Release, 0, len(items))
	for _, item := range items {
		codes := model.LanguageCodes(item.Language)
		if len(codes) == 0 {
			if keepUnknown {
				out = append(out, item)
			}
			continue
		}
		for _, c := range codes {
			if want[c] {
				out = append(out, item)
				break
			}
		}
	}
	return out
}

// FilterOutAudiobooks drops releases in the audiobook category.
func FilterOutAudiobooks(items []model.Release) []model.Release {
	out := make([]model.Release, 0, len(items))
	for _, item := range items {
		if item.Category != model.CategoryAudiobook {
			out = append(out, item)
		}
	}
	return out
}
