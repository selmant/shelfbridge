package torznab

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/search"
)

type RSS struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	NS      string   `xml:"xmlns:torznab,attr"`
	Channel Channel  `xml:"channel"`
}

type Channel struct {
	Title       string   `xml:"title"`
	Description string   `xml:"description"`
	Link        string   `xml:"link"`
	Response    Response `xml:"response"`
	Items       []Item   `xml:"item"`
}

type Response struct {
	Offset int `xml:"offset,attr"`
	Total  int `xml:"total,attr"`
}

type Item struct {
	Title       string    `xml:"title"`
	GUID        GUID      `xml:"guid"`
	Link        string    `xml:"link,omitempty"`
	PubDate     string    `xml:"pubDate"`
	Category    string    `xml:"category"`
	Attrs       []Attr    `xml:"torznab:attr"`
	Description string    `xml:"description"`
	Enclosure   Enclosure `xml:"enclosure"`
}

type GUID struct {
	Value       string `xml:",chardata"`
	IsPermaLink string `xml:"isPermaLink,attr"`
}

type Attr struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type Enclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

func FeedXML(baseURL, apiKey, indexerName string, items []search.IndexedRelease) ([]byte, error) {
	if indexerName == "" {
		indexerName = "shelfbridge"
	}
	channel := Channel{
		Title:       indexerName,
		Description: "ShelfBridge Torznab feed",
		Link:        baseURL,
		Response:    Response{Offset: 0, Total: len(items)},
	}
	for _, item := range items {
		channel.Items = append(channel.Items, buildItem(baseURL, apiKey, item))
	}
	rss := RSS{
		Version: "2.0",
		NS:      "http://torznab.com/schemas/2015/feed",
		Channel: channel,
	}
	out, err := xml.MarshalIndent(rss, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), out...), nil
}

func buildItem(baseURL, apiKey string, item search.IndexedRelease) Item {
	rel := item.Release
	if rel.Category == 0 {
		rel.Category = model.CategoryEBook
	}
	downloadURL := fmt.Sprintf("%s/download/%s?apikey=%s", strings.TrimRight(baseURL, "/"), url.PathEscape(item.DownloadID), url.QueryEscape(apiKey))
	desc := fmt.Sprintf("source=%s format=%s lang=%s md5=%s", rel.Source, rel.Format, rel.Language, rel.MD5)

	attrs := []Attr{
		{Name: "size", Value: strconv.FormatInt(rel.SizeBytes, 10)},
		{Name: "category", Value: strconv.Itoa(int(rel.Category))},
		{Name: "author", Value: rel.Author},
		{Name: "title", Value: rel.Title},
	}
	if rel.Language != "" {
		attrs = append(attrs, Attr{Name: "language", Value: rel.Language})
	}
	if rel.Magnet != "" {
		attrs = append(attrs, Attr{Name: "magneturl", Value: rel.Magnet})
	}
	if rel.Grabs > 0 {
		attrs = append(attrs, Attr{Name: "grabs", Value: strconv.Itoa(rel.Grabs)})
	}

	infoURL := rel.InfoURL
	if infoURL == "" {
		infoURL = downloadURL
	}

	return Item{
		Title:       rel.DisplayName(),
		GUID:        GUID{Value: item.DownloadID, IsPermaLink: "false"},
		Link:        infoURL,
		PubDate:     time.Now().UTC().Format(time.RFC1123Z),
		Category:    strconv.Itoa(int(rel.Category)),
		Attrs:       attrs,
		Description: desc,
		Enclosure: Enclosure{
			URL:    downloadURL,
			Length: rel.SizeBytes,
			Type:   "application/x-bittorrent",
		},
	}
}

func ParseCategory(raw string) model.Category {
	if raw == "" {
		return 0
	}
	wantAudio := false
	wantBook := false
	for _, p := range strings.Split(raw, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			continue
		}
		switch {
		case n == int(model.CategoryAudiobook) || (n >= 3030 && n <= 3039):
			wantAudio = true
		case n == int(model.CategoryEBook) || (n >= 7020 && n <= 7029) || n == int(model.CategoryBooks):
			wantBook = true
		}
	}
	if wantAudio && !wantBook {
		return model.CategoryAudiobook
	}
	if wantBook {
		return model.CategoryEBook
	}
	return 0
}
