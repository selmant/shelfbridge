package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ListenAddr       string
	IndexerName      string
	APIKey           string
	PublicBaseURL    string
	SearchTimeout    time.Duration
	DownloadTTL      time.Duration
	HTTPUserAgent    string
	HTTPProxy        string
	MaxResults       int
	MaxWebseedBytes  int64
	WebseedMode      string
	SourceLibgen     bool
	SourceAnnas      bool
	SourceZLib       bool
	LibgenMirrors    []string
	LibgenDLMirrors  []string
	AnnasMirrors     []string
	AnnasPreferredEx []string
	ZLibMirrors      []string
	ZLibURL          string
	ZLibEmail        string
	ZLibPassword     string
	ZLibCookie       string
	AnnasDomain      string
}

func Load() (Config, error) {
	cfg := Config{
		ListenAddr:       envOr("LISTEN_ADDR", ":8787"),
		IndexerName:      strings.TrimSpace(os.Getenv("INDEXER_NAME")),
		APIKey:           strings.TrimSpace(os.Getenv("API_KEY")),
		PublicBaseURL:    strings.TrimRight(envOr("PUBLIC_BASE_URL", "http://127.0.0.1:8787"), "/"),
		SearchTimeout:    envDuration("SEARCH_TIMEOUT", 15*time.Second),
		DownloadTTL:      envDuration("DOWNLOAD_TTL", time.Hour),
		HTTPUserAgent:    envOr("HTTP_USER_AGENT", "annaindexer/0.1"),
		HTTPProxy:        strings.TrimSpace(os.Getenv("HTTP_PROXY")),
		MaxResults:       envInt("MAX_RESULTS", 100),
		MaxWebseedBytes:  int64(envInt("MAX_WEBSEED_BYTES", 524288000)),
		WebseedMode:      envOr("WEBSEED_MODE", "proxy"),
		SourceLibgen:     envBool("SOURCE_LIBGEN", true),
		SourceAnnas:      envBool("SOURCE_ANNAS", true),
		SourceZLib:       envBool("SOURCE_ZLIB", true),
		LibgenMirrors:    envCSV("LIBGEN_MIRRORS", []string{"https://libgen.li", "https://libgen.gl"}),
		LibgenDLMirrors:  envCSV("LIBGEN_DL_MIRRORS", []string{"https://libgen.li", "https://libgen.gl"}),
		AnnasMirrors:     envCSV("ANNAS_MIRRORS", []string{"https://annas-archive.gl"}),
		AnnasPreferredEx: envCSV("ANNAS_PREFERRED_EXTS", []string{"epub", "azw3", "mobi", "pdf"}),
		AnnasDomain:      strings.TrimSpace(os.Getenv("ANNAS_DOMAIN")),
		ZLibMirrors:      envCSV("ZLIB_MIRRORS", []string{"https://z-lib.gs"}),
		ZLibURL:          strings.TrimRight(envOr("ZLIB_URL", ""), "/"),
		ZLibEmail:        strings.TrimSpace(os.Getenv("ZLIB_EMAIL")),
		ZLibPassword:     strings.TrimSpace(os.Getenv("ZLIB_PASSWORD")),
		ZLibCookie:       strings.TrimSpace(os.Getenv("ZLIB_COOKIE")),
	}

	if cfg.APIKey == "" {
		return Config{}, fmt.Errorf("API_KEY is required")
	}
	if cfg.WebseedMode != "proxy" && cfg.WebseedMode != "origin" {
		return Config{}, fmt.Errorf("WEBSEED_MODE must be proxy or origin")
	}
	if cfg.AnnasDomain == "" && len(cfg.AnnasMirrors) > 0 {
		if u, err := url.Parse(cfg.AnnasMirrors[0]); err == nil && u.Host != "" {
			cfg.AnnasDomain = u.Host
		}
	}
	if cfg.ZLibURL == "" && len(cfg.ZLibMirrors) > 0 {
		cfg.ZLibURL = cfg.ZLibMirrors[0]
	}
	if cfg.IndexerName == "" {
		cfg.IndexerName = defaultIndexerName(cfg)
	}
	return cfg, nil
}

func defaultIndexerName(cfg Config) string {
	switch {
	case cfg.SourceLibgen && !cfg.SourceAnnas && !cfg.SourceZLib:
		return "annaindexer-libgen"
	case cfg.SourceAnnas && !cfg.SourceLibgen && !cfg.SourceZLib:
		return "annaindexer-annas"
	case cfg.SourceZLib && !cfg.SourceLibgen && !cfg.SourceAnnas:
		return "annaindexer-zlib"
	default:
		return "annaindexer"
	}
}

func (c Config) Ready() bool {
	return c.APIKey != "" && (c.SourceLibgen || c.SourceAnnas || c.SourceZLib)
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envCSV(key string, fallback []string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, strings.TrimRight(p, "/"))
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}

func envBool(key string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}
	return v
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

func envDuration(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return fallback
	}
	return v
}
