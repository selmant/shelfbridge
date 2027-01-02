package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLoadRequiresAPIKey(t *testing.T) {
	t.Setenv("API_KEY", "")
	_, err := Load()
	if err == nil {
		t.Fatal("expected error when API_KEY missing")
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("API_KEY", "test-key")
	t.Setenv("SOURCE_LIBGEN", "false")
	t.Setenv("SOURCE_ANNAS", "false")
	t.Setenv("SOURCE_ZLIB", "false")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ListenAddr != ":8787" {
		t.Fatalf("ListenAddr = %q", cfg.ListenAddr)
	}
	if cfg.WebseedMode != "proxy" {
		t.Fatalf("WebseedMode = %q", cfg.WebseedMode)
	}
}

func TestDefaultIndexerName(t *testing.T) {
	t.Setenv("API_KEY", "test-key")
	t.Setenv("INDEXER_NAME", "")
	t.Setenv("SOURCE_LIBGEN", "true")
	t.Setenv("SOURCE_ANNAS", "false")
	t.Setenv("SOURCE_ZLIB", "false")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.IndexerName != "shelfbridge-libgen" {
		t.Fatalf("IndexerName = %q", cfg.IndexerName)
	}
}

func TestReady(t *testing.T) {
	cfg := Config{APIKey: "x", SourceLibgen: true}
	if !cfg.Ready() {
		t.Fatal("expected ready")
	}
	cfg.SourceLibgen = false
	if cfg.Ready() {
		t.Fatal("expected not ready without sources")
	}
}

func TestLoadLogSettings(t *testing.T) {
	t.Setenv("API_KEY", "test-key")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LogLevel != slog.LevelInfo || cfg.LogFile != "" || cfg.LogFileMaxBytes != 10485760 {
		t.Fatalf("defaults = %v %q %d", cfg.LogLevel, cfg.LogFile, cfg.LogFileMaxBytes)
	}

	t.Setenv("LOG_LEVEL", "DEBUG")
	t.Setenv("LOG_FILE", " /var/log/shelfbridge.log ")
	t.Setenv("LOG_FILE_MAX_BYTES", "0")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.LogLevel != slog.LevelDebug || cfg.LogFile != "/var/log/shelfbridge.log" || cfg.LogFileMaxBytes != 0 {
		t.Fatalf("got %v %q %d", cfg.LogLevel, cfg.LogFile, cfg.LogFileMaxBytes)
	}

	t.Setenv("LOG_LEVEL", "chatty")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for an unknown LOG_LEVEL")
	}
}

func TestLoadMirrorCheckAndLanguages(t *testing.T) {
	t.Setenv("API_KEY", "test-key")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.MirrorCheckInterval != 15*time.Minute || len(cfg.Languages) != 0 || !cfg.LanguagesKeepUnknown {
		t.Fatalf("defaults = %v %v %v", cfg.MirrorCheckInterval, cfg.Languages, cfg.LanguagesKeepUnknown)
	}

	t.Setenv("MIRROR_CHECK_INTERVAL", "0")
	t.Setenv("LANGUAGES", "English, ita,FR")
	t.Setenv("LANGUAGES_KEEP_UNKNOWN", "false")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.MirrorCheckInterval != 0 || strings.Join(cfg.Languages, ",") != "en,it,fr" || cfg.LanguagesKeepUnknown {
		t.Fatalf("got %v %v %v", cfg.MirrorCheckInterval, cfg.Languages, cfg.LanguagesKeepUnknown)
	}

	t.Setenv("MIRROR_CHECK_INTERVAL", "-1m")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for a negative interval")
	}
}

func TestLoadRejectsInvalidMirrorWithoutShowingIt(t *testing.T) {
	t.Setenv("API_KEY", "k")
	t.Setenv("ZLIB_MIRRORS", "https://bob:hunter^2@mirror.invalid")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "ZLIB_MIRRORS") || strings.Contains(err.Error(), "hunter") {
		t.Fatalf("err = %v", err)
	}
}
