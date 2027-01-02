package model

import (
	"regexp"
	"strings"
)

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
	"norwegian": "no", "nor": "no", "nb": "no", "nob": "no", "nn": "no", "nno": "no",
	"finnish": "fi", "fin": "fi",
	"czech": "cs", "ces": "cs", "cze": "cs",
	"hungarian": "hu", "hun": "hu",
	"romanian": "ro", "ron": "ro", "rum": "ro",
	"ukrainian": "uk", "ukr": "uk",
	"bulgarian": "bg", "bul": "bg",
	"catalan": "ca", "cat": "ca",
	"hebrew": "he", "heb": "he",
	"hindi": "hi", "hin": "hi",
	"serbian": "sr", "srp": "sr",
	"croatian": "hr", "hrv": "hr",
	"bosnian": "bs", "bos": "bs",
	"slovak": "sk", "slk": "sk", "slo": "sk",
	"slovenian": "sl", "slovene": "sl", "slv": "sl",
	"macedonian": "mk", "mkd": "mk", "mac": "mk",
	"albanian": "sq", "sqi": "sq", "alb": "sq",
	"lithuanian": "lt", "lit": "lt",
	"latvian": "lv", "lav": "lv",
	"estonian": "et", "est": "et",
	"icelandic": "is", "isl": "is", "ice": "is",
	"irish": "ga", "gle": "ga",
	"welsh": "cy", "cym": "cy", "wel": "cy",
	"basque": "eu", "eus": "eu", "baq": "eu",
	"galician": "gl", "glg": "gl",
	"belarusian": "be", "bel": "be",
	"georgian": "ka", "kat": "ka", "geo": "ka",
	"armenian": "hy", "hye": "hy", "arm": "hy",
	"azerbaijani": "az", "aze": "az",
	"kazakh": "kk", "kaz": "kk",
	"persian": "fa", "farsi": "fa", "fas": "fa", "per": "fa",
	"urdu": "ur", "urd": "ur",
	"bengali": "bn", "ben": "bn",
	"tamil": "ta", "tam": "ta",
	"vietnamese": "vi", "vie": "vi",
	"indonesian": "id", "ind": "id",
	"malay": "ms", "msa": "ms", "may": "ms",
	"thai": "th", "tha": "th",
	"afrikaans": "af", "afr": "af",
	"esperanto": "eo", "epo": "eo",
}

var knownCodes = func() map[string]bool {
	known := make(map[string]bool)
	for _, code := range languageCodes {
		known[code] = true
	}
	return known
}()

// KnownLanguage reports whether code is one LanguageCodes translates names
// to. Any other value only matches results that spell it the same way.
func KnownLanguage(code string) bool { return knownCodes[code] }

// regionRe matches the region or script of a code such as "pt-BR".
var regionRe = regexp.MustCompile(`^([a-z]{2,3})[-_][a-z0-9_-]+$`)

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
		if i := strings.IndexByte(p, '('); i > 0 {
			p = p[:i] // "Chinese (Simplified)"
		}
		p = strings.ToLower(strings.Trim(p, "[](). \t\r\n"))
		if m := regionRe.FindStringSubmatch(p); m != nil {
			p = m[1]
		}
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
