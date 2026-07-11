package download

import (
	"bytes"
	"fmt"
	"strings"
)

// RejectHTMLResponse rejects upstream responses that are HTML pages
// (ad interstitials, membership walls) rather than downloadable files.
func RejectHTMLResponse(contentType string, prefix []byte) error {
	if contentTypeIsHTML(contentType) {
		return fmt.Errorf("upstream returned HTML (%s), not a file", strings.TrimSpace(contentType))
	}
	if len(prefix) > 0 && looksLikeHTML(prefix) {
		return fmt.Errorf("upstream body looks like HTML, not a file")
	}
	return nil
}

func contentTypeIsHTML(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(ct))
	if ct == "" {
		return false
	}
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	switch ct {
	case "text/html", "application/xhtml+xml", "application/xhtml":
		return true
	default:
		return false
	}
}

func looksLikeHTML(prefix []byte) bool {
	trimmed := bytes.TrimLeft(prefix, " \t\r\n")
	if len(trimmed) == 0 {
		return false
	}
	lower := bytes.ToLower(trimmed)
	return bytes.HasPrefix(lower, []byte("<!doctype html")) ||
		bytes.HasPrefix(lower, []byte("<html")) ||
		bytes.HasPrefix(lower, []byte("<head")) ||
		bytes.HasPrefix(lower, []byte("<body"))
}
