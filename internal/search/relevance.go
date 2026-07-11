package search

import (
	"strings"
	"unicode"

	"github.com/selmant/annaindexer/internal/model"
)

var stopWords = map[string]bool{
	"the": true, "a": true, "an": true, "of": true, "and": true, "or": true,
	"in": true, "on": true, "at": true, "to": true, "for": true, "from": true,
}

func SigWords(s string) []string {
	s = strings.ToLower(strings.TrimSpace(s))
	var out []string
	for _, w := range strings.Fields(s) {
		w = strings.Trim(w, ".,;:!?\"'()[]{}")
		if w == "" || stopWords[w] || len(w) < 2 {
			continue
		}
		out = append(out, w)
	}
	return out
}

// FilterRelevant keeps releases matching Bindery-style title/author checks.
func FilterRelevant(items []model.Release, title, author string) []model.Release {
	title = strings.TrimSpace(title)
	author = strings.TrimSpace(author)
	if title == "" && author == "" {
		return items
	}

	titleWords := SigWords(title)
	authorWords := SigWords(author)
	if len(titleWords) == 0 && len(authorWords) == 0 {
		return items
	}

	out := make([]model.Release, 0, len(items))
	for _, item := range items {
		if releaseMatches(item, titleWords, authorWords) {
			out = append(out, item)
		}
	}
	return out
}

func releaseMatches(r model.Release, titleWords, authorWords []string) bool {
	blob := strings.ToLower(r.Title + " " + r.Author + " " + r.DisplayName())
	for _, w := range titleWords {
		if !containsWord(blob, w) {
			return false
		}
	}
	if len(authorWords) == 0 {
		return true
	}
	authorBlob := strings.ToLower(r.Author)
	for _, w := range authorWords {
		if containsWord(authorBlob, w) || containsWord(blob, w) {
			return true
		}
	}
	return false
}

func containsWord(text, word string) bool {
	if word == "" {
		return true
	}
	for _, tok := range strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		if tok == word {
			return true
		}
	}
	return strings.Contains(text, word)
}

func FilterByMediaCategory(items []model.Release, cat model.Category) []model.Release {
	if cat == 0 {
		return items
	}
	out := make([]model.Release, 0, len(items))
	for _, item := range items {
		if item.Category == 0 {
			item.Category = model.CategoryEBook
		}
		switch {
		case cat == model.CategoryAudiobook && item.Category == model.CategoryAudiobook:
			out = append(out, item)
		case cat != model.CategoryAudiobook && item.Category != model.CategoryAudiobook:
			out = append(out, item)
		}
	}
	return out
}

func NormalizeReleaseCategory(r model.Release) model.Release {
	if r.Category == 0 {
		r.Category = model.CategoryForFormat(r.Format)
	}
	if r.Category == 0 {
		r.Category = model.CategoryEBook
	}
	return r
}
