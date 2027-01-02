package zlib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
)

type Source struct {
	cfg       config.Config
	client    *sources.HTTPClient
	apiClient *http.Client
	limit     *sources.RateLimiter
	mu        sync.Mutex
	sessions  map[string]int // mirror -> number of the login that is in use
	logins    int
	loginBusy map[string]chan struct{} // held while logging in to the mirror
	loginFail map[string]failedLogin   // the last login, if it failed
	links     map[string]cachedLink
	health    *sources.Health
}

// New builds the adapter. health may be nil.
func New(cfg config.Config, client *sources.HTTPClient, health *sources.Health) *Source {
	jar, _ := cookiejar.New(nil)
	apiClient := &http.Client{
		Timeout: cfg.SearchTimeout,
		Jar:     jar,
	}
	if rt := client.Client().Transport; rt != nil {
		apiClient.Transport = rt
	}
	s := &Source{
		cfg:       cfg,
		client:    client,
		apiClient: apiClient,
		health:    health,
		limit:     sources.NewRateLimiter(500 * time.Millisecond),
		sessions:  make(map[string]int),
		loginBusy: make(map[string]chan struct{}),
		loginFail: make(map[string]failedLogin),
	}
	if s.hasCredentials() {
		health.Register(s.Name(), s.apiMirrors())
	} else {
		health.Register(s.Name(), cfg.ZLibMirrors)
	}
	s.restoreSession()
	return s
}

func (s *Source) Name() model.SourceName { return model.SourceZLib }

func (s *Source) Search(ctx context.Context, q sources.Query) ([]model.Release, error) {
	text := sources.BuildQueryText(q)
	if text == "" {
		return nil, nil
	}
	s.limit.Wait()

	if s.hasCredentials() {
		items, err := s.searchAPI(ctx, text)
		if err == nil {
			return items, nil
		}
		slog.Warn("zlib api search failed, trying the html search", "err", err)
	}
	return s.searchHTML(ctx, text)
}

func (s *Source) searchAPI(ctx context.Context, query string) ([]model.Release, error) {
	var items []model.Release
	err := s.onAPI(ctx, func(base string) (err error) {
		items, err = s.searchAPIOnce(ctx, base, query)
		return err
	})
	return items, err
}

// noReplyError is the failure of a mirror to give any API reply: it cannot
// be reached, breaks off, or sends a page (a browser check, say).
type noReplyError struct{ err error }

func (e noReplyError) Error() string { return e.err.Error() }
func (e noReplyError) Unwrap() error { return e.err }

// noReply also drops the URL from err.
func noReply(err error) error { return noReplyError{sources.StripURL(err)} }

// onAPI makes an API call on the first mirror that gives a reply. An error
// the API itself reports is final: the other mirrors would say the same.
func (s *Source) onAPI(ctx context.Context, call func(base string) error) error {
	err := errors.New("no zlib api mirror configured")
	for _, base := range s.apiMirrors() {
		start := time.Now()
		err = s.withSession(ctx, base, call)
		var down noReplyError
		switch {
		case !errors.As(err, &down):
			if err == nil || ctx.Err() == nil {
				s.health.Report(s.Name(), base, true, "")
			}
			return err
		case sources.Conclusive(ctx, start, s.cfg.SearchTimeout):
			s.health.Report(s.Name(), base, false, down.Error())
		}
		if ctx.Err() != nil {
			return err
		}
		slog.Warn("zlib api mirror gave no reply", "mirror", sources.MirrorName(base), "err", err)
	}
	return err
}

// withSession runs call with a login on base. If the API refuses the
// session, it logs in and tries once more.
func (s *Source) withSession(ctx context.Context, base string, call func(base string) error) error {
	session, err := s.login(ctx, base)
	if err != nil {
		return err
	}
	if err = call(base); !errors.Is(err, errSessionRefused) {
		return err
	}
	s.dropSession(base, session)
	if _, err = s.login(ctx, base); err != nil {
		return err
	}
	return call(base)
}

func (s *Source) searchAPIOnce(ctx context.Context, base, query string) ([]model.Release, error) {
	searchURL := base + "/eapi/book/search"
	form := url.Values{}
	form.Set("message", query)
	form.Set("limit", "25")
	form.Set("page", "1")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, searchURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, noReply(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", s.cfg.HTTPUserAgent)

	resp, err := s.apiClient.Do(req)
	if err != nil {
		return nil, noReply(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, noReply(err)
	}
	if err := apiError(resp.StatusCode, body); err != nil {
		return nil, fmt.Errorf("zlib search: %w", err)
	}

	var payload struct {
		Books []struct {
			ID        flexString `json:"id"`
			Title     string     `json:"title"`
			Author    string     `json:"author"`
			Year      flexString `json:"year"`
			MD5       string     `json:"md5"`
			Href      string     `json:"href"`
			Extension string     `json:"extension"`
			Language  string     `json:"language"`
			Filesize  int64      `json:"filesize"`
			Hash      string     `json:"hash"`
			DL        string     `json:"dl"`
		} `json:"books"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}

	out := make([]model.Release, 0, len(payload.Books))
	for _, book := range payload.Books {
		ext := strings.ToLower(strings.TrimSpace(book.Extension))
		key := string(book.ID)
		if book.Hash != "" {
			key = key + ":" + book.Hash
		}
		year := string(book.Year)
		if year == "0" {
			year = ""
		}
		infoURL := book.Href
		if infoURL == "" {
			infoURL = fmt.Sprintf("%s/book/%s", base, book.ID)
		}
		out = append(out, model.Release{
			Source:    model.SourceZLib,
			RemoteKey: key,
			Title:     book.Title,
			Author:    book.Author,
			Year:      year,
			Language:  book.Language,
			Format:    ext,
			SizeBytes: book.Filesize,
			MD5:       strings.ToLower(book.MD5),
			InfoURL:   infoURL,
			Category:  model.CategoryForFormat(ext),
		})
	}
	return out, nil
}

func (s *Source) hasCredentials() bool {
	return s.cfg.ZLibEmail != "" && s.cfg.ZLibPassword != ""
}

func (s *Source) searchHTML(ctx context.Context, query string) ([]model.Release, error) {
	usable := false
	lastProblem := ""
	// With credentials the health state describes the API, not the pages.
	pageHealth := !s.hasCredentials()
	for _, mirror := range s.health.Ordered(s.Name(), s.cfg.ZLibMirrors) {
		if usable && pageHealth && s.health.IsDown(s.Name(), mirror) {
			continue // a working mirror has answered; no need for the last resort
		}
		start := time.Now()
		items, ok, problem := s.searchMirrorHTML(ctx, mirror, query)
		if pageHealth && sources.Conclusive(ctx, start, s.cfg.SearchTimeout) {
			s.health.Report(s.Name(), mirror, ok, problem)
		}
		if len(items) > 0 {
			return items, nil
		}
		if ok {
			usable = true
		} else if problem != "" {
			lastProblem = sources.MirrorName(mirror) + ": " + problem
		}
	}
	if !usable && lastProblem != "" {
		hint := ""
		if !s.hasCredentials() {
			hint = "; the html search may need ZLIB_EMAIL and ZLIB_PASSWORD (api search) or other ZLIB_MIRRORS"
		}
		return nil, fmt.Errorf("no zlib mirror returned a search page%s (last: %s)", hint, lastProblem)
	}
	return nil, nil
}

// searchMirrorHTML asks one mirror's search page. ok is true when a real
// page came back, with or without results.
func (s *Source) searchMirrorHTML(ctx context.Context, mirror, query string) (items []model.Release, ok bool, problem string) {
	u := fmt.Sprintf("%s/s/%s", strings.TrimRight(mirror, "/"), url.PathEscape(query))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, false, sources.StripURL(err).Error()
	}
	if s.cfg.ZLibCookie != "" {
		req.Header.Set("Cookie", s.cfg.ZLibCookie)
	}
	req.Header.Set("User-Agent", s.cfg.HTTPUserAgent)
	// The client with the cookie jar: mirrors set a cookie on a redirect
	// to the same URL, which loops forever without one.
	resp, err := s.apiClient.Do(req)
	if err != nil {
		return nil, false, sources.StripURL(err).Error()
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if IsChallengePage(resp.StatusCode, body) {
		slog.Warn("zlib mirror answers with a browser check",
			"mirror", sources.MirrorName(mirror),
			"status", resp.StatusCode,
			"page_title", sources.PageTitle(body),
		)
		return nil, false, fmt.Sprintf("answers with a browser check (HTTP %d, title %q)", resp.StatusCode, sources.PageTitle(body))
	}
	if err != nil || resp.StatusCode >= 400 {
		slog.Warn("zlib mirror skipped", "mirror", sources.MirrorName(mirror), "status", resp.StatusCode, "err", err)
		return nil, false, fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	items = ParseSearchHTML(string(body), mirror)
	if len(items) == 0 {
		slog.Info("zlib page had no result cards",
			"mirror", sources.MirrorName(mirror),
			"status", resp.StatusCode,
			"bytes", len(body),
			"page_title", sources.PageTitle(body),
		)
	}
	return items, true, ""
}

// CheckMirrors records which mirrors are usable: with credentials, the ones
// whose API answers in JSON; without, the ones whose search page is served.
func (s *Source) CheckMirrors(ctx context.Context) {
	mirrors := s.cfg.ZLibMirrors
	if s.hasCredentials() {
		mirrors = s.apiMirrors()
	}
	for _, mirror := range mirrors {
		s.limit.Wait()
		var ok bool
		var problem string
		mctx, cancel := context.WithTimeout(ctx, s.cfg.SearchTimeout)
		if s.hasCredentials() {
			ok, problem = s.probeAPI(mctx, mirror)
		} else {
			_, ok, problem = s.searchMirrorHTML(mctx, mirror, "test")
		}
		cancel()
		if ctx.Err() != nil {
			return
		}
		s.health.Report(s.Name(), mirror, ok, problem)
	}
}

// probeAPI checks that the mirror's API endpoint answers in JSON. It does
// not log in: an "access denied" JSON reply still shows the API is there.
func (s *Source) probeAPI(ctx context.Context, mirror string) (bool, string) {
	u := strings.TrimRight(mirror, "/") + "/eapi/book/search"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader("message=test&limit=1"))
	if err != nil {
		return false, sources.StripURL(err).Error()
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", s.cfg.HTTPUserAgent)
	resp, err := s.apiClient.Do(req)
	if err != nil {
		return false, sources.StripURL(err).Error()
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		return false, err.Error()
	}
	if IsChallengePage(resp.StatusCode, body) {
		return false, fmt.Sprintf("api answers with a browser check (HTTP %d)", resp.StatusCode)
	}
	// The same test as for searches, so that the two never disagree.
	var down noReplyError
	if errors.As(apiError(resp.StatusCode, body), &down) {
		return false, down.Error()
	}
	return true, ""
}

// IsChallengePage is sources.IsChallengePage.
var IsChallengePage = sources.IsChallengePage

func (s *Source) Resolve(ctx context.Context, remoteKey string) (string, string, error) {
	// A key with a hash came from the API and only the API can resolve it.
	// Its error (the daily limit, for example) is the one worth showing.
	if s.hasCredentials() && strings.Contains(remoteKey, ":") {
		return s.resolveAPI(ctx, remoteKey)
	}
	return s.resolveHTML(ctx, remoteKey)
}

// resolveAPI asks the API for a download link. Creating a link counts
// against the account's daily download limit (asking again for the same book
// does not), and the link is only valid for a few minutes, so it is cached
// until shortly before it expires.
func (s *Source) resolveAPI(ctx context.Context, remoteKey string) (string, string, error) {
	id, hash, ok := strings.Cut(remoteKey, ":")
	if !ok || id == "" || hash == "" {
		return "", "", fmt.Errorf("zlib key %q has no book hash (result did not come from the api)", remoteKey)
	}
	if link, name, ok := s.cachedLink(remoteKey); ok {
		return link, name, nil
	}
	var link, name string
	err := s.onAPI(ctx, func(base string) (err error) {
		link, name, err = s.requestLink(ctx, base, id, hash)
		return err
	})
	if err != nil {
		return "", "", err
	}
	s.cacheLink(remoteKey, link, name)
	slog.Info("zlib download link created", "key", remoteKey, "name", name)
	return link, name, nil
}

func (s *Source) requestLink(ctx context.Context, base, id, hash string) (string, string, error) {
	fileURL := fmt.Sprintf("%s/eapi/book/%s/%s/file", base, url.PathEscape(id), url.PathEscape(hash))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return "", "", noReply(err)
	}
	req.Header.Set("User-Agent", s.cfg.HTTPUserAgent)
	resp, err := s.apiClient.Do(req)
	if err != nil {
		return "", "", noReply(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", noReply(err)
	}
	if err := apiError(resp.StatusCode, body); err != nil {
		return "", "", fmt.Errorf("zlib file info: %w", err)
	}
	var payload struct {
		File struct {
			DownloadLink  string `json:"downloadLink"`
			Extension     string `json:"extension"`
			AllowDownload *bool  `json:"allowDownload"`
		} `json:"file"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", "", fmt.Errorf("zlib file info HTTP %d: %w", resp.StatusCode, err)
	}
	if payload.File.AllowDownload != nil && !*payload.File.AllowDownload {
		return "", "", fmt.Errorf("zlib does not allow this download (daily limit reached?)")
	}
	if payload.File.DownloadLink == "" {
		return "", "", fmt.Errorf("zlib file info HTTP %d without a download link", resp.StatusCode)
	}
	ext := strings.ToLower(strings.TrimSpace(payload.File.Extension))
	if ext == "" {
		ext = "epub"
	}
	return payload.File.DownloadLink, id + "." + ext, nil
}

type cachedLink struct {
	url, name string
	until     time.Time
}

func (s *Source) cachedLink(key string) (string, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.links[key]
	if !ok || time.Now().After(c.until) {
		delete(s.links, key)
		return "", "", false
	}
	return c.url, c.name, true
}

func (s *Source) cacheLink(key, link, name string) {
	until := time.Now().Add(2 * time.Minute)
	if u, err := url.Parse(link); err == nil {
		if secs, err := strconv.ParseInt(u.Query().Get("expires"), 10, 64); err == nil {
			// "expires" is a lifetime in seconds on current mirrors; accept a unix time too.
			exp := time.Now().Add(time.Duration(secs) * time.Second)
			if secs > 1_000_000_000 {
				exp = time.Unix(secs, 0)
			}
			if exp = exp.Add(-30 * time.Second); exp.After(time.Now()) {
				until = exp
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.links == nil {
		s.links = make(map[string]cachedLink)
	}
	for k, c := range s.links {
		if time.Now().After(c.until) {
			delete(s.links, k)
		}
	}
	s.links[key] = cachedLink{url: link, name: name, until: until}
}

// flexString reads a JSON string, number or null as text: the API sends
// numbers where it once sent strings.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	raw := strings.TrimSpace(string(b))
	switch {
	case raw == "null":
		*f = ""
	case strings.HasPrefix(raw, `"`):
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*f = flexString(v)
	default:
		*f = flexString(raw)
	}
	return nil
}

func (s *Source) resolveHTML(ctx context.Context, remoteKey string) (string, string, error) {
	id := strings.Split(remoteKey, ":")[0]
	for _, mirror := range s.health.Ordered(s.Name(), s.cfg.ZLibMirrors) {
		u := fmt.Sprintf("%s/dl/%s", strings.TrimRight(mirror, "/"), url.PathEscape(id))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		if s.cfg.ZLibCookie != "" {
			req.Header.Set("Cookie", s.cfg.ZLibCookie)
		}
		resp, err := s.client.Do(req)
		if err != nil {
			continue
		}
		finalURL := resp.Request.URL.String()
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 400 {
			return finalURL, id + ".epub", nil
		}
		slog.Warn("zlib mirror did not resolve the download", "mirror", sources.MirrorName(mirror), "key", remoteKey, "status", resp.StatusCode)
	}
	return "", "", fmt.Errorf("zlib resolve failed for %s", remoteKey)
}

// apiMirrors is ZLIB_URL, or else all mirrors, those known to be down last.
func (s *Source) apiMirrors() []string {
	if s.cfg.ZLibURL != "" {
		return []string{s.cfg.ZLibURL}
	}
	return s.health.Ordered(s.Name(), s.cfg.ZLibMirrors)
}

type loginResponse struct {
	Errors   []string `json:"errors"`
	Response struct {
		UserID  int    `json:"user_id"`
		UserKey string `json:"user_key"`
	} `json:"response"`
}

type failedLogin struct {
	at  time.Time
	err error
}

// login makes sure there is a session on base and returns its number, which
// dropSession needs. Logins wait for each other per mirror only, so one that
// hangs does not hold up the others.
func (s *Source) login(ctx context.Context, base string) (int, error) {
	start := time.Now()
	s.mu.Lock()
	busy := s.loginBusy[base]
	if busy == nil {
		busy = make(chan struct{}, 1)
		s.loginBusy[base] = busy
	}
	s.mu.Unlock()
	select {
	case busy <- struct{}{}:
		defer func() { <-busy }()
	case <-ctx.Done():
		return 0, fmt.Errorf("zlib login still running: %w", ctx.Err())
	}

	s.mu.Lock()
	n, failed := s.sessions[base], s.loginFail[base]
	s.mu.Unlock()
	if n != 0 {
		return n, nil
	}
	if failed.at.After(start) {
		return 0, failed.err // while this one waited; no need to try again
	}
	asked := time.Now()
	err := s.requestLogin(ctx, base)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		// A request that was cancelled or had little time left says nothing
		// about the mirror; those waiting then try for themselves.
		if sources.Conclusive(ctx, asked, s.cfg.SearchTimeout) {
			s.loginFail[base] = failedLogin{time.Now(), err}
		}
		return 0, err
	}
	s.logins++
	s.sessions[base] = s.logins
	s.saveSession(base)
	return s.logins, nil
}

func (s *Source) requestLogin(ctx context.Context, base string) error {
	form := url.Values{}
	form.Set("email", s.cfg.ZLibEmail)
	form.Set("password", s.cfg.ZLibPassword)
	form.Set("action", "login")
	form.Set("gg_json_mode", "1")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/rpc.php", strings.NewReader(form.Encode()))
	if err != nil {
		return noReply(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", s.cfg.HTTPUserAgent)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")

	resp, err := s.apiClient.Do(req)
	if err != nil {
		return noReply(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return noReply(err)
	}
	if resp.StatusCode >= http.StatusInternalServerError {
		return noReply(fmt.Errorf("zlib login HTTP %d (browser check?)", resp.StatusCode))
	}
	var lr loginResponse
	if err := json.Unmarshal(body, &lr); err != nil {
		return noReply(fmt.Errorf("zlib login did not answer in JSON (HTTP %d, browser check?): %w", resp.StatusCode, err))
	}
	if len(lr.Errors) > 0 {
		return fmt.Errorf("zlib login: %s", strings.Join(lr.Errors, "; "))
	}
	if lr.Response.UserID == 0 {
		return fmt.Errorf("zlib login failed")
	}
	return nil
}

var bookRe = regexp.MustCompile(`(?is)<z-bookcard[^>]+id="([^"]+)"`)

func ParseSearchHTML(html, mirror string) []model.Release {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil
	}
	var out []model.Release
	doc.Find("z-bookcard, .book-item, [data-book_id]").Each(func(_ int, sel *goquery.Selection) {
		id, ok := sel.Attr("id")
		if !ok {
			id, ok = sel.Attr("data-book_id")
		}
		if !ok || id == "" {
			if m := bookRe.FindStringSubmatch(sel.Text()); len(m) >= 2 {
				id = m[1]
			}
		}
		if id == "" {
			return
		}
		title := strings.TrimSpace(sel.Find(".book-title, h3, .title").First().Text())
		if title == "" {
			title = strings.TrimSpace(sel.Text())
		}
		author := strings.TrimSpace(sel.Find(".book-author, .authors").First().Text())
		out = append(out, model.Release{
			Source:    model.SourceZLib,
			RemoteKey: id,
			Title:     title,
			Author:    author,
			Format:    "epub",
			InfoURL:   fmt.Sprintf("%s/book/%s", strings.TrimRight(mirror, "/"), id),
			Category:  model.CategoryEBook,
		})
	})
	return out
}

var _ sources.Searcher = (*Source)(nil)
var _ sources.Resolver = (*Source)(nil)
