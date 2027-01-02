package libgen

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/sources"
)

type Source struct {
	cfg    config.Config
	client *sources.HTTPClient
	limit  *sources.RateLimiter
	health *sources.Health
}

// New builds the adapter. health may be nil.
func New(cfg config.Config, client *sources.HTTPClient, health *sources.Health) *Source {
	health.Register(model.SourceLibgen, cfg.LibgenMirrors)
	return &Source{
		cfg:    cfg,
		client: client,
		health: health,
		limit:  sources.NewRateLimiter(500 * time.Millisecond),
	}
}

func (s *Source) Name() model.SourceName { return model.SourceLibgen }

func (s *Source) Search(ctx context.Context, q sources.Query) ([]model.Release, error) {
	text := sources.BuildQueryText(q)
	if text == "" {
		return nil, nil
	}
	s.limit.Wait()

	// A mirror that answers, but not with a LibGen search page, is a broken
	// mirror (wrong site, block page), not an empty result.
	sawSearchPage := false
	lastProblem := ""
	for _, mirror := range s.health.Ordered(s.Name(), s.cfg.LibgenMirrors) {
		if sawSearchPage && s.health.IsDown(s.Name(), mirror) {
			continue // a working mirror has answered; no need for the last resort
		}
		start := time.Now()
		items, ok, problem := s.searchMirror(ctx, mirror, text)
		if sources.Conclusive(ctx, start, s.cfg.SearchTimeout) {
			s.health.Report(s.Name(), mirror, ok, problem)
		}
		if len(items) > 0 {
			return items, nil
		}
		if ok {
			sawSearchPage = true
		} else if problem != "" {
			lastProblem = problem
		}
	}
	if !sawSearchPage && lastProblem != "" {
		return nil, fmt.Errorf("no libgen mirror returned a search page; check LIBGEN_MIRRORS (last: %s)", lastProblem)
	}
	return nil, nil
}

// CheckMirrors runs a small search against every configured mirror and
// records which ones answer with a search page.
func (s *Source) CheckMirrors(ctx context.Context) {
	for _, mirror := range s.cfg.LibgenMirrors {
		s.limit.Wait()
		mctx, cancel := context.WithTimeout(ctx, s.cfg.SearchTimeout)
		_, ok, problem := s.searchMirror(mctx, mirror, "test")
		cancel()
		if ctx.Err() != nil {
			return
		}
		s.health.Report(s.Name(), mirror, ok, problem)
	}
}

var searchPaths = []string{
	"/index.php?req=%s&open=0&res=25&view=simple&phrase=1&column=def",
	"/search.php?req=%s&open=0&res=25&view=simple&phrase=1&column=def",
}

// searchMirror asks one mirror. ok is true when it answered with a LibGen
// search page, with or without results; otherwise problem says what came.
func (s *Source) searchMirror(ctx context.Context, mirror, text string) (items []model.Release, ok bool, problem string) {
	for _, pathFmt := range searchPaths {
		u := fmt.Sprintf("%s%s", strings.TrimRight(mirror, "/"), fmt.Sprintf(pathFmt, url.QueryEscape(text)))
		page := strings.SplitN(pathFmt, "?", 2)[0]
		resp, err := s.client.Get(ctx, u)
		if err != nil {
			problem = sources.StripURL(err).Error()
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode >= 400 {
			slog.Warn("libgen mirror skipped", "mirror", sources.MirrorName(mirror), "page", page, "status", resp.StatusCode, "err", err)
			problem = fmt.Sprintf("HTTP %d", resp.StatusCode)
			continue
		}
		if items := ParseSearchHTML(string(body), mirror); len(items) > 0 {
			return items, true, ""
		}
		if IsSearchPage(string(body)) {
			ok = true
			slog.Info("libgen page had no result rows", "mirror", sources.MirrorName(mirror), "page", page, "bytes", len(body))
			continue
		}
		problem = fmt.Sprintf("%s is not a LibGen search page (title %q)", page, sources.PageTitle(body))
		slog.Warn("libgen mirror did not answer with a search page",
			"mirror", sources.MirrorName(mirror),
			"page", page,
			"status", resp.StatusCode,
			"bytes", len(body),
			"page_title", sources.PageTitle(body),
		)
	}
	if ok {
		problem = ""
	}
	return nil, ok, problem
}

// IsSearchPage reports whether html is a LibGen search page (with or
// without results) rather than some other site or a block page.
func IsSearchPage(html string) bool {
	return strings.Contains(html, "tablelibgen") ||
		searchFormRe.MatchString(html) ||
		legacyTableRe.MatchString(html)
}

var searchFormRe = regexp.MustCompile(`(?i)<input[^>]+name=["']?req["' >]`)
var legacyTableRe = regexp.MustCompile(`(?i)<table[^>]+class=["']?c["' >]`)

func (s *Source) Resolve(ctx context.Context, remoteKey string) (string, string, error) {
	md5 := strings.ToLower(strings.TrimSpace(remoteKey))
	var lastErr error
	for _, mirror := range s.health.Ordered(s.Name(), s.cfg.LibgenDLMirrors) {
		adsURL := fmt.Sprintf("%s/ads.php?md5=%s", strings.TrimRight(mirror, "/"), md5)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, adsURL, nil)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := s.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("ads.php HTTP %d", resp.StatusCode)
			continue
		}
		keyed, err := ExtractKeyedGetURL(string(body), adsURL)
		if err != nil {
			slog.Warn("libgen ads page had no download link",
				"mirror", sources.MirrorName(mirror),
				"md5", md5,
				"bytes", len(body),
				"page_title", sources.PageTitle(body),
				"err", err,
			)
			lastErr = err
			continue
		}
		return keyed, md5 + ".bin", nil
	}
	if lastErr != nil {
		return "", "", fmt.Errorf("libgen resolve failed for %s: %w", md5, sources.StripURL(lastErr))
	}
	return "", "", fmt.Errorf("libgen resolve failed for %s", md5)
}

var md5Re = regexp.MustCompile(`(?i)(?:get|ads)\.php\?md5=([a-f0-9]{32})`)
var sizeRe = regexp.MustCompile(`(?i)([\d.]+)\s*(KB|MB|GB)`)
var yearRe = regexp.MustCompile(`(\d{4})`)

func ParseSearchHTML(html, mirror string) []model.Release {
	html = strings.TrimPrefix(html, "\ufeff")
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil
	}

	var out []model.Release
	seen := make(map[string]bool)

	parseRow := func(row *goquery.Selection) {
		md5 := extractMD5(row)
		if md5 == "" || seen[md5] {
			return
		}
		cells := row.Find("td")
		if cells.Length() < 6 {
			return
		}

		title := extractTitle(cells.First())
		author := strings.TrimSpace(cells.Eq(1).Text())
		year := extractYear(cells.Eq(3).Text())
		lang := strings.TrimSpace(cells.Eq(4).Text())
		sizeText := strings.TrimSpace(cells.Eq(6).Text())
		ext := strings.ToLower(strings.TrimSpace(cells.Eq(7).Text()))
		if ext == "" && cells.Length() > 8 {
			ext = strings.ToLower(strings.TrimSpace(cells.Eq(8).Text()))
		}
		if title == "" {
			return
		}
		if author == "" && cells.Length() > 1 {
			author = guessAuthor(title, cells.Eq(1).Text())
		}

		seen[md5] = true
		mirrors := countMirrorLinks(cells.Last())
		out = append(out, model.Release{
			Source:    model.SourceLibgen,
			RemoteKey: md5,
			Title:     title,
			Author:    author,
			Year:      year,
			Language:  normalizeLang(lang),
			Format:    ext,
			SizeBytes: parseSize(sizeText),
			MD5:       md5,
			Grabs:     mirrors,
			InfoURL:   fmt.Sprintf("%s/book/index.php?md5=%s", strings.TrimRight(mirror, "/"), md5),
			Category:  model.CategoryForFormat(ext),
		})
	}

	doc.Find("#tablelibgen tbody tr").Each(func(_ int, row *goquery.Selection) {
		parseRow(row)
	})
	if len(out) > 0 {
		return out
	}

	// Legacy layout (table.c)
	doc.Find("table.c tr").Each(func(i int, row *goquery.Selection) {
		if i == 0 {
			return
		}
		md5 := extractMD5(row)
		if md5 == "" || seen[md5] {
			return
		}
		cells := row.Find("td")
		if cells.Length() < 8 {
			return
		}
		title := strings.TrimSpace(cells.Eq(2).Text())
		if title == "" {
			return
		}
		seen[md5] = true
		ext := strings.ToLower(strings.TrimSpace(cells.Eq(7).Text()))
		out = append(out, model.Release{
			Source:    model.SourceLibgen,
			RemoteKey: md5,
			Title:     title,
			Author:    strings.TrimSpace(cells.Eq(1).Text()),
			Year:      strings.TrimSpace(cells.Eq(3).Text()),
			Language:  normalizeLang(strings.TrimSpace(cells.Eq(4).Text())),
			Format:    ext,
			SizeBytes: parseSize(strings.TrimSpace(cells.Eq(6).Text())),
			MD5:       md5,
			Grabs:     countMirrorLinks(cells.Last()),
			InfoURL:   fmt.Sprintf("%s/book/index.php?md5=%s", strings.TrimRight(mirror, "/"), md5),
			Category:  model.CategoryForFormat(ext),
		})
	})
	return out
}

func extractMD5(row *goquery.Selection) string {
	var md5 string
	row.Find("a[href]").Each(func(_ int, a *goquery.Selection) {
		if md5 != "" {
			return
		}
		href, _ := a.Attr("href")
		if m := md5Re.FindStringSubmatch(href); len(m) >= 2 {
			md5 = strings.ToLower(m[1])
		}
	})
	return md5
}

func extractTitle(first *goquery.Selection) string {
	if t := strings.TrimSpace(first.Find("a[href*='edition.php'] i").First().Text()); t != "" {
		return cleanTitle(t)
	}
	if t := strings.TrimSpace(first.Find("a[href*='edition.php']").First().Text()); t != "" {
		return cleanTitle(t)
	}
	if t := strings.TrimSpace(first.Find("b").First().Text()); t != "" {
		return cleanTitle(t)
	}
	return cleanTitle(first.Text())
}

func cleanTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimSpace(s)
	return s
}

func extractYear(s string) string {
	if m := yearRe.FindStringSubmatch(s); len(m) >= 2 {
		return m[1]
	}
	return strings.TrimSpace(s)
}

func guessAuthor(title, col string) string {
	col = strings.TrimSpace(col)
	if col == "" {
		return ""
	}
	if strings.Contains(strings.ToLower(col), strings.ToLower(title)) {
		parts := strings.Split(col, " - ")
		if len(parts) > 0 {
			return strings.TrimSpace(parts[0])
		}
	}
	return col
}

func normalizeLang(lang string) string {
	lang = strings.TrimSpace(lang)
	switch strings.ToLower(lang) {
	case "english":
		return "en"
	case "french":
		return "fr"
	case "german":
		return "de"
	case "spanish":
		return "es"
	default:
		return lang
	}
}

func countMirrorLinks(cell *goquery.Selection) int {
	if cell == nil || cell.Length() == 0 {
		return 0
	}
	if n := cell.Find("a").Length(); n > 0 {
		return n
	}
	text := strings.TrimSpace(cell.Text())
	if text == "" {
		return 0
	}
	return len(strings.Fields(text))
}

func parseSize(s string) int64 {
	m := sizeRe.FindStringSubmatch(s)
	if len(m) < 3 {
		return 0
	}
	val, _ := strconv.ParseFloat(m[1], 64)
	switch strings.ToUpper(m[2]) {
	case "KB":
		return int64(val * 1024)
	case "MB":
		return int64(val * 1024 * 1024)
	case "GB":
		return int64(val * 1024 * 1024 * 1024)
	}
	return 0
}

var _ sources.Searcher = (*Source)(nil)
var _ sources.Resolver = (*Source)(nil)
