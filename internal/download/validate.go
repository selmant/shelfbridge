package download

import (
	"bytes"
	"fmt"
	"net/http"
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

// isText needs both the header and the content to say so: some servers send
// books as text/plain.
func isText(contentType string, prefix []byte) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	return (strings.HasPrefix(ct, "text/") || strings.HasPrefix(ct, "application/json")) &&
		strings.HasPrefix(http.DetectContentType(prefix), "text/")
}

// isTextFormat is also true for an unknown format.
func isTextFormat(format string) bool {
	switch strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), ".")) {
	case "", "txt", "rtf", "md", "csv", "fb2", "html", "htm", "xml", "tex":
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
