package config

import "testing"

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
