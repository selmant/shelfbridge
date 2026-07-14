package torznab

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

func CheckAPIKey(r *http.Request, expected string) bool {
	key := strings.TrimSpace(r.URL.Query().Get("apikey"))
	if key == "" {
		key = strings.TrimSpace(r.Header.Get("X-Api-Key"))
	}
	expected = strings.TrimSpace(expected)
	return key != "" && expected != "" && subtle.ConstantTimeCompare([]byte(key), []byte(expected)) == 1
}
