package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/selmant/shelfbridge/internal/config"
	"github.com/selmant/shelfbridge/internal/download"
	"github.com/selmant/shelfbridge/internal/logging"
	"github.com/selmant/shelfbridge/internal/model"
	"github.com/selmant/shelfbridge/internal/search"
	"github.com/selmant/shelfbridge/internal/server"
	"github.com/selmant/shelfbridge/internal/sources"
	"github.com/selmant/shelfbridge/internal/sources/annas"
	"github.com/selmant/shelfbridge/internal/sources/libgen"
	"github.com/selmant/shelfbridge/internal/sources/stub"
	"github.com/selmant/shelfbridge/internal/sources/zlib"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	// A log reader that goes away must not take the service with it.
	signal.Ignore(syscall.SIGPIPE)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("config load failed", "err", err)
		os.Exit(1)
	}
	closeLog, err := logging.Setup(cfg)
	if err != nil {
		slog.Error("logging setup failed", "err", err)
		os.Exit(1)
	}
	defer closeLog()

	httpClient := sources.NewHTTPClient(cfg)
	health := sources.NewHealth()
	registry := buildRegistry(cfg, httpClient, health)
	store := download.NewStore(cfg.DownloadTTL)
	engine := search.NewEngine(cfg, store, registry)
	dlHandler := download.NewHandler(cfg, store, registry, httpClient.Client())
	srv := server.New(cfg, engine, dlHandler, health)

	checkCtx, stopChecks := context.WithCancel(context.Background())
	defer stopChecks()
	go sources.RunHealthChecks(checkCtx, registry, health, cfg.MirrorCheckInterval)
	go dlHandler.RunCleanup(checkCtx)

	if err := dlHandler.CheckStorage(); err != nil {
		slog.Error("cannot store files, so downloads will fail: set DATA_DIR to a writable directory", "err", err)
	}
	for _, lang := range cfg.Languages {
		if !model.KnownLanguage(lang) {
			slog.Warn("LANGUAGES entry not recognised, it only matches results that spell it the same way", "entry", lang)
		}
	}

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		slog.Info("listening",
			"addr", cfg.ListenAddr,
			"indexer", cfg.IndexerName,
			"sources", sourceNames(registry),
			"webseed_mode", cfg.WebseedMode,
			"log_level", cfg.LogLevel.String(),
			"log_file", cfg.LogFile,
			"languages", cfg.Languages,
			"exclude_audiobooks", cfg.ExcludeAudiobooks,
			"mirror_check_interval", cfg.MirrorCheckInterval.String(),
		)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	sig := <-stop
	slog.Info("shutting down", "signal", sig.String())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		slog.Warn("shutdown incomplete", "err", err)
	}
}

func sourceNames(registry sources.Registry) []string {
	names := make([]string, 0, len(registry.Searchers))
	for _, src := range registry.Searchers {
		names = append(names, string(src.Name()))
	}
	return names
}

func buildRegistry(cfg config.Config, client *sources.HTTPClient, health *sources.Health) sources.Registry {
	var searchers []sources.Searcher
	resolvers := make(map[model.SourceName]sources.Resolver)

	if cfg.SourceLibgen {
		src := libgen.New(cfg, client, health)
		searchers = append(searchers, src)
		resolvers[src.Name()] = src
	}
	if cfg.SourceAnnas {
		src := annas.New(cfg, client, health)
		searchers = append(searchers, src)
		resolvers[src.Name()] = src
	}
	if cfg.SourceZLib {
		src := zlib.New(cfg, client, health)
		searchers = append(searchers, src)
		resolvers[src.Name()] = src
	}

	if len(searchers) == 0 {
		slog.Warn("no source enabled, serving stub results")
		st := stub.New()
		searchers = append(searchers, st)
		resolvers[st.Name()] = st
	}

	return sources.Registry{Searchers: searchers, Resolvers: resolvers}
}
