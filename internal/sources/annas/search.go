package annas

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
	"github.com/selmant/shelfbridge/internal/sources/libgen"
)

type Source struct {
	cfg    config.Config
	client *sources.HTTPClient
	limit  *sources.RateLimiter
	health *sources.Health
}

// New builds the adapter. health may be nil.
func New(cfg config.Config, client *sources.HTTPClient, health *sources.Health) *Source {
	if cfg.AnnasDomain != "" {
		health.Register(model.SourceAnnas, []string{"https://" + cfg.AnnasDomain})
	}
	return &Source{
		cfg:    cfg,
		client: client,
		health: health,
		limit:  sources.NewRateLimiter(500 * time.Millisecond),
	}
}

func (s *Source) Name() model.SourceName { return model.SourceAnnas }

func (s *Source) Search(ctx context.Context, q sources.Query) ([]model.Release, error) {
	text := sources.BuildQueryText(q)
	if text == "" {
		return nil, nil
	}
	if s.cfg.AnnasDomain == "" {
		return nil, nil
	}

	s.limit.Wait()
	seen := make(map[string]bool)
	var out []model.Release
	answered, problem := false, ""

	searches := []string{"epub", ""}
	for _, ext := range searches {
		start := time.Now()
		items, err := s.doSearch(ctx, text, ext, seen)
		if err == nil {
			answered = true
		} else if sources.Conclusive(ctx, start, s.cfg.SearchTimeout) {
			problem = sources.StripURL(err).Error()
		}
		if err != nil {
			slog.Warn("annas search failed", "mirror", sources.MirrorName(s.mirror()), "ext", ext, "err", sources.StripURL(err))
			continue
		}
		out = append(out, items...)
	}
	if answered {
		s.health.Report(s.Name(), s.mirror(), true, "")
	} else if problem != "" {
		s.health.Report(s.Name(), s.mirror(), false, problem)
	}
	return out, nil
}

func (s *Source) mirror() string { return "https://" + s.cfg.AnnasDomain }

// CheckMirrors records whether the configured domain serves its search page.
func (s *Source) CheckMirrors(ctx context.Context) {
	if s.cfg.AnnasDomain == "" {
		return
	}
	s.limit.Wait()
	mirror := s.mirror()
	// The client's own timeout (SEARCH_TIMEOUT) limits the probe.
	resp, err := s.client.Get(ctx, mirror+"/search?q=test")
	if err != nil {
		if ctx.Err() == nil {
			s.health.Report(s.Name(), mirror, false, sources.StripURL(err).Error())
		}
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if ctx.Err() != nil {
		return
	}
	switch {
	case err != nil:
		s.health.Report(s.Name(), mirror, false, err.Error())
	case sources.IsChallengePage(resp.StatusCode, body):
		s.health.Report(s.Name(), mirror, false, fmt.Sprintf("answers with a browser check (HTTP %d)", resp.StatusCode))
	case resp.StatusCode != http.StatusOK:
		s.health.Report(s.Name(), mirror, false, fmt.Sprintf("HTTP %d", resp.StatusCode))
	default:
		s.health.Report(s.Name(), mirror, true, "")
	}
}

func (s *Source) doSearch(ctx context.Context, query, ext string, seen map[string]bool) ([]model.Release, error) {
	searchURL := fmt.Sprintf("https://%s/search", s.cfg.AnnasDomain)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, searchURL, nil)
	if err != nil {
		return nil, err
	}
	qv := req.URL.Query()
	qv.Set("q", query)
	if ext != "" {
		qv.Set("ext", ext)
	}
	req.URL.RawQuery = qv.Encode()

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("annas HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	items := ParseSearchHTML(string(body), s.cfg.AnnasDomain, seen)
	if len(items) == 0 {
		slog.Info("annas page had no new result rows",
			"mirror", sources.MirrorName(s.mirror()),
			"ext", ext,
			"bytes", len(body),
			"page_title", sources.PageTitle(body),
		)
	}
	return items, nil
}

func (s *Source) Resolve(ctx context.Context, remoteKey string) (string, string, error) {
	md5 := strings.ToLower(strings.TrimSpace(remoteKey))
	pageURL := fmt.Sprintf("https://%s/md5/%s", s.cfg.AnnasDomain, md5)
	resp, err := s.client.Get(ctx, pageURL)
	if err != nil {
		return "", "", sources.StripURL(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", "", fmt.Errorf("annas detail HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", err
	}
	html := string(body)

	// Prefer external LibGen ads mirrors (work without AA membership).
	adsURLs := extractLibgenAdsURLs(html)
	for _, mirror := range s.cfg.LibgenDLMirrors {
		adsURLs = append(adsURLs, fmt.Sprintf("%s/ads.php?md5=%s", strings.TrimRight(mirror, "/"), md5))
	}
	seenAds := make(map[string]bool)
	for _, adsURL := range adsURLs {
		if seenAds[adsURL] {
			continue
		}
		seenAds[adsURL] = true
		keyed, err := s.resolveLibgenAds(ctx, adsURL)
		if err != nil {
			slog.Warn("annas: libgen mirror did not resolve the download", "md5", md5, "err", sources.StripURL(err))
			continue
		}
		return keyed, md5 + ".epub", nil
	}

	if magnet := extractMagnet(html); magnet != "" {
		return magnet, md5 + ".torrent", nil
	}

	return "", "", fmt.Errorf("annas resolve failed for %s (no libgen mirror / magnet; fast_download needs membership)", md5)
}

func (s *Source) resolveLibgenAds(ctx context.Context, adsURL string) (string, error) {
	resp, err := s.client.Get(ctx, adsURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("libgen ads HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	return libgen.ExtractKeyedGetURL(string(body), adsURL)
}

var md5PathRe = regexp.MustCompile(`/md5/([a-f0-9]{32})`)
var magnetRe = regexp.MustCompile(`magnet:\?[^"'<\s]+`)
var metaLineRe = regexp.MustCompile(`leading-\[1\.2\][^>]*>([^<]+)`)

func ParseSearchHTML(html, domain string, seen map[string]bool) []model.Release {
	if seen == nil {
		seen = make(map[string]bool)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil
	}

	htmlStr, _ := doc.Html()
	metaLines := metaLineRe.FindAllStringSubmatch(htmlStr, -1)
	metaTexts := make([]string, 0, len(metaLines))
	for _, m := range metaLines {
		if len(m) >= 2 {
			metaTexts = append(metaTexts, m[1])
		}
	}

	var out []model.Release
	idx := 0
	doc.Find("a[href*='/md5/']").Each(func(_ int, sel *goquery.Selection) {
		href, ok := sel.Attr("href")
		if !ok {
			return
		}
		m := md5PathRe.FindStringSubmatch(href)
		if len(m) < 2 {
			return
		}
		md5 := strings.ToLower(m[1])
		title := strings.TrimSpace(sel.Text())
		if title == "" || seen[md5] {
			return
		}
		seen[md5] = true

		meta := ""
		if idx < len(metaTexts) {
			meta = metaTexts[idx]
		}
		idx++

		sizeHuman := parseSizeFromMeta(meta)
		format, lang := parseFormatLang(meta)
		if format == "" {
			format = "epub"
		}

		author, cleanTitle := splitAuthorTitle(title)
		out = append(out, model.Release{
			Source:    model.SourceAnnas,
			RemoteKey: md5,
			Title:     cleanTitle,
			Author:    author,
			Language:  lang,
			Format:    format,
			SizeBytes: parseSizeHuman(sizeHuman),
			MD5:       md5,
			InfoURL:   fmt.Sprintf("https://%s/md5/%s", domain, md5),
			Category:  model.CategoryForFormat(format),
		})
	})
	return out
}

func parseSizeFromMeta(meta string) string {
	re := regexp.MustCompile(`(?i)(\d+[\.\d]*[KMG]i?B)`)
	if m := re.FindStringSubmatch(meta); len(m) >= 2 {
		return m[1]
	}
	return ""
}

func parseFormatLang(meta string) (format, lang string) {
	var langs []string
	parts := strings.Split(meta, "·")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		lower := strings.ToLower(p)
		switch {
		case strings.Contains(lower, "epub"):
			format = "epub"
		case strings.Contains(lower, "pdf"):
			format = "pdf"
		case strings.Contains(lower, "mobi"):
			format = "mobi"
		case strings.Contains(lower, "azw3"):
			format = "azw3"
		case langCodeRe.MatchString(lower):
			for _, m := range langCodeRe.FindAllStringSubmatch(lower, -1) {
				langs = append(langs, m[1])
			}
		case strings.HasPrefix(lower, "english"):
			langs = append(langs, "en")
		}
	}
	return format, strings.Join(langs, "/")
}

// langCodeRe finds the codes in "English [en]" or "Chinese [zh-Hant]".
var langCodeRe = regexp.MustCompile(`\[([a-z]{2,3})(?:[-_][a-z0-9]+)*\]`)

func splitAuthorTitle(title string) (author, clean string) {
	if idx := strings.Index(title, " - "); idx > 0 {
		candidate := strings.TrimSpace(title[:idx])
		if len(candidate) < 80 && strings.Contains(candidate, ",") {
			return candidate, strings.TrimSpace(title[idx+3:])
		}
	}
	return "", title
}

func parseSizeHuman(s string) int64 {
	if s == "" {
		return 0
	}
	re := regexp.MustCompile(`(?i)([\d.]+)\s*(GB|MB|KB|B)`)
	m := re.FindStringSubmatch(s)
	if len(m) < 3 {
		return 0
	}
	val, _ := strconv.ParseFloat(m[1], 64)
	switch strings.ToUpper(m[2]) {
	case "GB":
		return int64(val * 1e9)
	case "MB":
		return int64(val * 1e6)
	case "KB":
		return int64(val * 1e3)
	default:
		return int64(val)
	}
}

func extractMagnet(html string) string {
	return magnetRe.FindString(html)
}

var libgenAdsRe = regexp.MustCompile(`(?i)https?://[^"'<\s]*libgen\.[^"'<\s]*/ads\.php\?md5=[a-f0-9]{32}`)

func extractLibgenAdsURLs(html string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, u := range libgenAdsRe.FindAllString(html, -1) {
		if seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err == nil {
		doc.Find("a[href*='ads.php'][href*='md5=']").Each(func(_ int, sel *goquery.Selection) {
			href, _ := sel.Attr("href")
			if !strings.Contains(strings.ToLower(href), "libgen") {
				return
			}
			if !strings.HasPrefix(href, "http") {
				return
			}
			if seen[href] {
				return
			}
			seen[href] = true
			out = append(out, href)
		})
	}
	return out
}

var _ sources.Searcher = (*Source)(nil)
var _ sources.Resolver = (*Source)(nil)
