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

	cfg, err := config.Load()
	if err != nil {
		slog.Error("config load failed", "err", err)
		os.Exit(1)
	}

	httpClient := sources.NewHTTPClient(cfg)
	registry := buildRegistry(cfg, httpClient)
	store := download.NewStore(cfg.DownloadTTL)
	engine := search.NewEngine(cfg, store, registry)
	dlHandler := download.NewHandler(cfg, store, registry, httpClient.Client())
	srv := server.New(cfg, engine, dlHandler)

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		slog.Info("listening", "addr", cfg.ListenAddr, "indexer", cfg.IndexerName)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}

func buildRegistry(cfg config.Config, client *sources.HTTPClient) sources.Registry {
	var searchers []sources.Searcher
	resolvers := make(map[model.SourceName]sources.Resolver)

	if cfg.SourceLibgen {
		src := libgen.New(cfg, client)
		searchers = append(searchers, src)
		resolvers[src.Name()] = src
	}
	if cfg.SourceAnnas {
		src := annas.New(cfg, client)
		searchers = append(searchers, src)
		resolvers[src.Name()] = src
	}
	if cfg.SourceZLib {
		src := zlib.New(cfg, client)
		searchers = append(searchers, src)
		resolvers[src.Name()] = src
	}

	if len(searchers) == 0 {
		st := stub.New()
		searchers = append(searchers, st)
		resolvers[st.Name()] = st
	}

	return sources.Registry{Searchers: searchers, Resolvers: resolvers}
}
