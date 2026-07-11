package model

import (
	"fmt"
	"strings"
)

type SourceName string

const (
	SourceLibgen SourceName = "libgen"
	SourceAnnas  SourceName = "annas"
	SourceZLib   SourceName = "zlib"
	SourceStub   SourceName = "stub"
)

type Category int

const (
	CategoryBooks     Category = 7000
	CategoryEBook     Category = 7020
	CategoryAudiobook Category = 3030
)

type Release struct {
	Source    SourceName
	RemoteKey string
	Title     string
	Author    string
	Year      string
	Language  string
	Format    string
	SizeBytes int64
	MD5       string
	Magnet    string
	InfoURL   string
	Category  Category
	Grabs     int // popularity proxy: AA download totals, libgen mirror count, etc.
}

func (r Release) Fingerprint() string {
	if md5 := strings.ToLower(strings.TrimSpace(r.MD5)); md5 != "" {
		return "md5:" + md5
	}
	return fmt.Sprintf("fp:%s|%s|%d|%s",
		normalize(r.Title),
		normalize(r.Author),
		r.SizeBytes,
		normalize(r.Format),
	)
}

func (r Release) DisplayName() string {
	name := strings.TrimSpace(r.Title)
	if author := strings.TrimSpace(r.Author); author != "" {
		name = author + " - " + name
	}
	if year := strings.TrimSpace(r.Year); year != "" {
		name += " (" + year + ")"
	}
	meta := make([]string, 0, 2)
	if format := strings.ToUpper(strings.TrimSpace(r.Format)); format != "" {
		meta = append(meta, format)
	}
	if lang := strings.ToUpper(strings.TrimSpace(r.Language)); lang != "" {
		meta = append(meta, lang)
	}
	if len(meta) > 0 {
		name += " [" + strings.Join(meta, "/") + "]"
	}
	return name
}

func (r Release) Filename() string {
	ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(r.Format)), ".")
	if ext == "" {
		ext = "bin"
	}
	base := sanitizeFilename(r.DisplayName())
	if !strings.HasSuffix(strings.ToLower(base), "."+ext) {
		base += "." + ext
	}
	return base
}

func normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
}

func sanitizeFilename(name string) string {
	replacer := strings.NewReplacer(
		"/", "-",
		"\\", "-",
		":", "-",
		"*", "-",
		"?", "",
		"\"", "",
		"<", "",
		">", "",
		"|", "-",
	)
	return strings.TrimSpace(replacer.Replace(name))
}

func CategoryForFormat(format string) Category {
	ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), "."))
	switch ext {
	case "mp3", "m4b", "flac", "aac", "ogg":
		return CategoryAudiobook
	default:
		return CategoryEBook
	}
}
