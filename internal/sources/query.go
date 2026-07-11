package sources

import "strings"

func BuildQueryText(q Query) string {
	if text := strings.TrimSpace(q.Text); text != "" {
		return text
	}
	var parts []string
	if author := strings.TrimSpace(q.Author); author != "" {
		parts = append(parts, author)
	}
	if title := strings.TrimSpace(q.Title); title != "" {
		parts = append(parts, title)
	}
	return strings.Join(parts, " ")
}
