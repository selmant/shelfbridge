package torznab

import (
	"net/http"
	"strings"
)

func CheckAPIKey(r *http.Request, expected string) bool {
	key := strings.TrimSpace(r.URL.Query().Get("apikey"))
	if key == "" {
		key = strings.TrimSpace(r.Header.Get("X-Api-Key"))
	}
	return key != "" && key == expected
}
