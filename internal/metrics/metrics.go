package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	SearchRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "annaindexer_search_requests_total",
		Help: "Torznab search requests by type.",
	}, []string{"type"})

	SearchDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "annaindexer_search_duration_seconds",
		Help:    "End-to-end search duration.",
		Buckets: prometheus.DefBuckets,
	})

	SourceResults = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "annaindexer_source_results_total",
		Help: "Results returned per source.",
	}, []string{"source"})

	SourceErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "annaindexer_source_errors_total",
		Help: "Search errors per source.",
	}, []string{"source"})

	SourceDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "annaindexer_source_duration_seconds",
		Help:    "Per-source search duration.",
		Buckets: prometheus.DefBuckets,
	}, []string{"source"})

	DownloadRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "annaindexer_download_requests_total",
		Help: "Download requests by result.",
	}, []string{"result"})

	DownloadBuildDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "annaindexer_download_build_seconds",
		Help:    "Torrent build duration.",
		Buckets: prometheus.DefBuckets,
	})
)
