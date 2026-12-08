package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	HTTPRequestsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "bidflow_http_requests_total",
			Help: "Total HTTP requests partitioned by method, route template, and status code.",
		},
		[]string{"method", "route", "status"},
	)

	HTTPRequestDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "bidflow_http_request_duration_seconds",
			Help:    "HTTP request latency distribution in seconds.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"method", "route"},
	)

	BidsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "bidflow_bids_total",
			Help: "Total bid attempts partitioned by outcome.",
		},
		[]string{"result"},
	)

	BidTxDuration = promauto.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "bidflow_bid_tx_duration_seconds",
			Help:    "MySQL transaction duration for placing a bid.",
			Buckets: []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1},
		},
	)

	CacheRequestsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "bidflow_cache_requests_total",
			Help: "Redis cache lookups partitioned by cache name and result (hit, miss, null_hit, error).",
		},
		[]string{"cache", "result"},
	)

	RateLimitTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "bidflow_ratelimit_total",
			Help: "Rate limiter evaluations partitioned by mode (redis, local_fallback) and result (allowed, blocked).",
		},
		[]string{"mode", "result"},
	)

	SSEActiveConnections = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "bidflow_sse_active_connections",
			Help: "Current number of active SSE subscribers on this API instance.",
		},
	)

	SSEDroppedClientsTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "bidflow_sse_dropped_clients_total",
			Help: "Total slow SSE clients disconnected due to bounded queue overflow.",
		},
	)

	WorkerSettlementsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "bidflow_worker_settlements_total",
			Help: "Total auction settlement attempts partitioned by result (sold, unsold, noop, error).",
		},
		[]string{"result"},
	)

	WorkerOutboxReplayedTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "bidflow_worker_outbox_replayed_total",
			Help: "Total unpublished auction_events replayed to Redis by the Worker.",
		},
	)

	WorkerMediaGCDeletedTotal = promauto.NewCounter(
		prometheus.CounterOpts{
			Name: "bidflow_worker_media_gc_deleted_total",
			Help: "Total orphaned PENDING media objects deleted by the Worker GC.",
		},
	)
)
