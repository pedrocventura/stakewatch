package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
	"github.com/pedronauck/defi-analytics-platform/backend/indexer/internal/chain"
	"github.com/pedronauck/defi-analytics-platform/backend/indexer/internal/repository"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/config"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/logger"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	log, err := logger.New("indexer")
	if err != nil {
		fmt.Fprintf(os.Stderr, "logger error: %v\n", err)
		os.Exit(1)
	}
	defer log.Sync() //nolint:errcheck

	sqlDB, err := sqlx.Connect("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatal("failed to connect to database", zap.Error(err))
	}
	defer sqlDB.Close()

	// ── Prometheus metrics ──────────────────────────────────────────────────────

	eventsTotal := promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "defi_indexer_events_total",
		Help: "Total events processed by the indexer",
	}, []string{"type"})

	_ = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "defi_indexer_events_per_second",
		Help: "Current event throughput",
	})

	blockLag := promauto.NewGauge(prometheus.GaugeOpts{
		Name: "defi_indexer_block_lag",
		Help: "Difference between latest block and last indexed block",
	})

	workerQueueSize := promauto.NewGauge(prometheus.GaugeOpts{
		Name: "defi_indexer_worker_queue_size",
		Help: "Current size of the worker job channel",
	})

	reconnectionsTotal := promauto.NewCounter(prometheus.CounterOpts{
		Name: "defi_indexer_reconnections_total",
		Help: "Total WebSocket reconnections",
	})

	processingDuration := promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "defi_indexer_processing_duration_seconds",
		Help:    "Event processing latency in seconds",
		Buckets: prometheus.DefBuckets,
	}, []string{"type"})

	// ── Build components ────────────────────────────────────────────────────────

	repo := repository.NewPostgresEventRepository(sqlDB)

	metrics := chain.Metrics{
		EventsTotal:        eventsTotal,
		BlockLag:           blockLag,
		WorkerQueueSize:    workerQueueSize,
		Reconnections:      reconnectionsTotal,
		ProcessingDuration: processingDuration,
	}

	listener := chain.New(
		cfg.EthRPCURL,
		cfg.EtherFiContract,
		repo,
		cfg.IndexerWorkers,
		log,
		metrics,
	)

	// ── HTTP server ─────────────────────────────────────────────────────────────

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	httpServer := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.APIPort),
		Handler: r,
	}

	// ── Graceful shutdown ───────────────────────────────────────────────────────

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	g, gCtx := errgroup.WithContext(ctx)

	g.Go(func() error {
		return listener.Run(gCtx)
	})

	g.Go(func() error {
		log.Info("HTTP server starting", zap.String("addr", httpServer.Addr))
		if serveErr := httpServer.ListenAndServe(); serveErr != nil && serveErr != http.ErrServerClosed {
			return fmt.Errorf("HTTP server: %w", serveErr)
		}
		return nil
	})

	// Wait for cancellation signal, then shut down the HTTP server gracefully.
	g.Go(func() error {
		<-gCtx.Done()
		log.Info("shutting down HTTP server")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutErr := httpServer.Shutdown(shutCtx); shutErr != nil {
			return fmt.Errorf("HTTP server shutdown: %w", shutErr)
		}
		return nil
	})

	if err := g.Wait(); err != nil {
		log.Fatal("service exited with error", zap.Error(err))
	}
}
