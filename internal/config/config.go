package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/selmant/shelfbridge/internal/model"
)

type Config struct {
	ListenAddr       string
	IndexerName      string
	APIKey           string
	PublicBaseURL    string
	SearchTimeout    time.Duration
	DownloadTTL      time.Duration
	DownloadTimeout  time.Duration
	DownloadWait     time.Duration
	DataDir          string
	CacheMaxBytes    int64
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
	LogLevel         slog.Level
	LogFile          string
	LogFileMaxBytes  int64

	MirrorCheckInterval  time.Duration
	Languages            []string
	LanguagesKeepUnknown bool
	ExcludeAudiobooks    bool
}

func Load() (Config, error) {
	cfg := Config{
		ListenAddr:       envOr("LISTEN_ADDR", ":8787"),
		IndexerName:      strings.TrimSpace(os.Getenv("INDEXER_NAME")),
		APIKey:           strings.TrimSpace(os.Getenv("API_KEY")),
		PublicBaseURL:    strings.TrimRight(envOr("PUBLIC_BASE_URL", "http://127.0.0.1:8787"), "/"),
		SearchTimeout:    envDuration("SEARCH_TIMEOUT", 15*time.Second),
		DownloadTTL:      envDuration("DOWNLOAD_TTL", time.Hour),
		DownloadTimeout:  envDuration("DOWNLOAD_TIMEOUT", 30*time.Minute),
		DownloadWait:     envDuration("DOWNLOAD_WAIT", 45*time.Second),
		DataDir:          strings.TrimSpace(os.Getenv("DATA_DIR")),
		CacheMaxBytes:    int64(envInt("CACHE_MAX_BYTES", 2_000_000_000)),
		HTTPUserAgent:    envOr("HTTP_USER_AGENT", "shelfbridge/0.1"),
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
		LogFile:          strings.TrimSpace(os.Getenv("LOG_FILE")),
		LogFileMaxBytes:  int64(envInt("LOG_FILE_MAX_BYTES", 10485760)),

		MirrorCheckInterval:  envDuration("MIRROR_CHECK_INTERVAL", 15*time.Minute),
		Languages:            model.LanguageCodes(os.Getenv("LANGUAGES")),
		LanguagesKeepUnknown: envBool("LANGUAGES_KEEP_UNKNOWN", true),
		ExcludeAudiobooks:    envBool("EXCLUDE_AUDIOBOOKS", false),
	}

	if err := cfg.LogLevel.UnmarshalText([]byte(envOr("LOG_LEVEL", "info"))); err != nil {
		return Config{}, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error")
	}
	if cfg.MirrorCheckInterval < 0 {
		return Config{}, fmt.Errorf("MIRROR_CHECK_INTERVAL must not be negative (0 disables the checks)")
	}
	if cfg.LogFileMaxBytes < 0 {
		return Config{}, fmt.Errorf("LOG_FILE_MAX_BYTES must not be negative")
	}

	if cfg.APIKey == "" {
		return Config{}, fmt.Errorf("API_KEY is required")
	}
	if cfg.WebseedMode != "proxy" && cfg.WebseedMode != "origin" {
		return Config{}, fmt.Errorf("WEBSEED_MODE must be proxy or origin")
	}
	if cfg.SearchTimeout <= 0 {
		return Config{}, fmt.Errorf("SEARCH_TIMEOUT must be positive")
	}
	if cfg.DownloadTTL <= 0 {
		return Config{}, fmt.Errorf("DOWNLOAD_TTL must be positive")
	}
	if cfg.DownloadTimeout <= 0 {
		return Config{}, fmt.Errorf("DOWNLOAD_TIMEOUT must be positive")
	}
	if cfg.DownloadWait <= 0 {
		return Config{}, fmt.Errorf("DOWNLOAD_WAIT must be positive")
	}
	if cfg.CacheMaxBytes < 0 {
		return Config{}, fmt.Errorf("CACHE_MAX_BYTES must not be negative (0 means no limit)")
	}
	if cfg.MaxResults <= 0 {
		return Config{}, fmt.Errorf("MAX_RESULTS must be positive")
	}
	if cfg.MaxWebseedBytes <= 0 {
		return Config{}, fmt.Errorf("MAX_WEBSEED_BYTES must be positive")
	}
	for name, mirrors := range map[string][]string{
		"LIBGEN_MIRRORS": cfg.LibgenMirrors, "LIBGEN_DL_MIRRORS": cfg.LibgenDLMirrors,
		"ANNAS_MIRRORS": cfg.AnnasMirrors, "ZLIB_MIRRORS": cfg.ZLibMirrors, "ZLIB_URL": {cfg.ZLibURL},
	} {
		for _, m := range mirrors {
			if _, err := url.Parse(m); err != nil { // err would show a password in the URL
				return Config{}, fmt.Errorf("%s contains an invalid URL (separate mirrors with commas, and percent-encode special characters in a password)", name)
			}
		}
	}
	if err := validateHTTPURL("PUBLIC_BASE_URL", cfg.PublicBaseURL); err != nil {
		return Config{}, err
	}
	if cfg.AnnasDomain == "" && len(cfg.AnnasMirrors) > 0 {
		if u, err := url.Parse(cfg.AnnasMirrors[0]); err == nil && u.Host != "" {
			cfg.AnnasDomain = u.Host
		}
	}
	if cfg.IndexerName == "" {
		cfg.IndexerName = defaultIndexerName(cfg)
	}
	return cfg, nil
}

func validateHTTPURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("%s must be an absolute http(s) URL", name)
	}
	if u.User != nil {
		return fmt.Errorf("%s must not contain credentials", name)
	}
	return nil
}

func defaultIndexerName(cfg Config) string {
	switch {
	case cfg.SourceLibgen && !cfg.SourceAnnas && !cfg.SourceZLib:
		return "shelfbridge-libgen"
	case cfg.SourceAnnas && !cfg.SourceLibgen && !cfg.SourceZLib:
		return "shelfbridge-annas"
	case cfg.SourceZLib && !cfg.SourceLibgen && !cfg.SourceAnnas:
		return "shelfbridge-zlib"
	default:
		return "shelfbridge"
	}
}

// EnabledSources lists the sources switched on in the configuration.
func (c Config) EnabledSources() []model.SourceName {
	var out []model.SourceName
	if c.SourceLibgen {
		out = append(out, model.SourceLibgen)
	}
	if c.SourceAnnas {
		out = append(out, model.SourceAnnas)
	}
	if c.SourceZLib {
		out = append(out, model.SourceZLib)
	}
	return out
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
