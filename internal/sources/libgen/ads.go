package libgen

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

var keyedGetRe = regexp.MustCompile(`(?i)get\.php\?md5=([a-f0-9]{32})&key=([A-Za-z0-9]+)`)

// ExtractKeyedGetURL finds the ads.php "GET" link: get.php?md5=…&key=…
// and returns an absolute URL based on pageURL's scheme/host.
func ExtractKeyedGetURL(html, pageURL string) (string, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return "", err
	}
	base, err := url.Parse(pageURL)
	if err != nil {
		return "", err
	}

	var found string
	doc.Find("a[href]").Each(func(_ int, sel *goquery.Selection) {
		if found != "" {
			return
		}
		href, ok := sel.Attr("href")
		if !ok {
			return
		}
		if keyedGetRe.MatchString(href) {
			found = href
		}
	})
	if found == "" {
		// fallback: raw regex anywhere in HTML
		if m := keyedGetRe.FindString(html); m != "" {
			found = m
		}
	}
	if found == "" {
		return "", fmt.Errorf("no keyed get.php link in ads page")
	}

	ref, err := url.Parse(found)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(ref).String(), nil
}
