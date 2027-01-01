package model

import "strings"

var languageCodes = map[string]string{
	"english": "en", "eng": "en",
	"italian": "it", "italiano": "it", "ita": "it",
	"french": "fr", "français": "fr", "francais": "fr", "fra": "fr", "fre": "fr",
	"german": "de", "deutsch": "de", "deu": "de", "ger": "de",
	"spanish": "es", "español": "es", "espanol": "es", "castellano": "es", "spa": "es",
	"portuguese": "pt", "português": "pt", "portugues": "pt", "por": "pt",
	"russian": "ru", "rus": "ru",
	"dutch": "nl", "nederlands": "nl", "nld": "nl", "dut": "nl",
	"polish": "pl", "pol": "pl",
	"chinese": "zh", "zho": "zh", "chi": "zh",
	"japanese": "ja", "jpn": "ja",
	"korean": "ko", "kor": "ko",
	"latin": "la", "lat": "la",
	"greek": "el", "ell": "el", "gre": "el",
	"turkish": "tr", "tur": "tr",
	"arabic": "ar", "ara": "ar",
	"swedish": "sv", "swe": "sv",
	"danish": "da", "dan": "da",
	"norwegian": "no", "nor": "no",
	"finnish": "fi", "fin": "fi",
	"czech": "cs", "ces": "cs", "cze": "cs",
	"hungarian": "hu", "hun": "hu",
	"romanian": "ro", "ron": "ro", "rum": "ro",
	"ukrainian": "uk", "ukr": "uk",
	"bulgarian": "bg", "bul": "bg",
	"catalan": "ca", "cat": "ca",
	"hebrew": "he", "heb": "he",
	"hindi": "hi", "hin": "hi",
}

// LanguageCodes turns a language field as sources write it ("English",
// "ita", "English; Russian", "en") into lower-case two-letter codes where
// the language is known, and the lower-cased text otherwise.
func LanguageCodes(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '/' || r == '|' || r == '&' || r == '+'
	})
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool)
	for _, p := range parts {
		p = strings.ToLower(strings.Trim(strings.TrimSpace(p), "[]()."))
		if p == "" {
			continue
		}
		if code, ok := languageCodes[p]; ok {
			p = code
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}
