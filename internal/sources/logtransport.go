package sources

import (
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// loggingTransport writes one record per upstream HTTP exchange, redirects
// included. The record is written when the response body is closed, so it
// can carry the number of bytes actually read.
type loggingTransport struct {
	next http.RoundTripper
}

func (t loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	target := RedactURL(req.URL)
	resp, err := t.next.RoundTrip(req)
	if err != nil {
		slog.Warn("upstream request failed",
			"method", req.Method,
			"url", target,
			"duration", time.Since(start).Round(time.Millisecond),
			"err", err,
		)
		return nil, err
	}
	resp.Body = &loggedBody{ReadCloser: resp.Body, done: func(n int64, readErr error) {
		attrs := []any{
			"method", req.Method,
			"url", target,
			"status", resp.StatusCode,
			"content_type", resp.Header.Get("Content-Type"),
			"bytes", n,
			"duration", time.Since(start).Round(time.Millisecond),
		}
		if loc := resp.Header.Get("Location"); loc != "" {
			if u, err := url.Parse(loc); err == nil {
				loc = RedactURL(u)
			}
			attrs = append(attrs, "location", loc)
		}
		level := slog.LevelInfo
		if readErr != nil {
			attrs = append(attrs, "err", readErr)
			level = slog.LevelWarn
		} else if resp.StatusCode >= 400 {
			level = slog.LevelWarn
		}
		slog.Log(req.Context(), level, "upstream request", attrs...)
	}}
	return resp, nil
}

type loggedBody struct {
	io.ReadCloser
	n    int64
	err  error
	once sync.Once
	done func(n int64, readErr error)
}

func (b *loggedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.n += int64(n)
	if err != nil && err != io.EOF {
		b.err = err
	}
	return n, err
}

func (b *loggedBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(func() { b.done(b.n, b.err) })
	return err
}

var secretParamRe = regexp.MustCompile(`(?i)key|token|secret|pass|auth|session|sig|credential`)

// RedactURL renders u for logs without credentials or secret-looking query
// values (for example the one-time key of a LibGen download link).
func RedactURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	c := *u
	c.User = nil
	if c.RawQuery != "" {
		q := c.Query()
		for name := range q {
			if secretParamRe.MatchString(name) {
				q.Set(name, "redacted")
			}
		}
		c.RawQuery = q.Encode()
	}
	return c.String()
}

var challengeTitleRe = regexp.MustCompile(`(?i)checking your browser|verifying|just a moment|attention required|ddos`)

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// PageTitle returns the <title> of an HTML page, shortened for logs. It is
// what tells a challenge or block page ("Just a moment...") from a real
// result page whose layout the parser no longer understands.
func PageTitle(body []byte) string {
	if len(body) > 64<<10 {
		body = body[:64<<10]
	}
	m := titleRe.FindSubmatch(body)
	if m == nil {
		return ""
	}
	title := []rune(strings.Join(strings.Fields(string(m[1])), " "))
	if len(title) > 100 {
		title = append(title[:100], '…')
	}
	return string(title)
}
