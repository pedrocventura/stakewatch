package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"github.com/pedronauck/defi-analytics-platform/backend/aggregator/internal/cache"
	"github.com/pedronauck/defi-analytics-platform/backend/aggregator/internal/protocols"
	"github.com/pedronauck/defi-analytics-platform/backend/aggregator/internal/repository"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/config"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/db"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/logger"
)

// ---------------------------------------------------------------------------
// Prometheus metrics
// ---------------------------------------------------------------------------

var (
	fetchDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "defi_aggregator_fetch_duration_seconds",
		Help:    "APY fetch latency per protocol",
		Buckets: prometheus.DefBuckets,
	}, []string{"protocol"})

	fetchErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "defi_aggregator_fetch_errors_total",
		Help: "APY fetch errors per protocol",
	}, []string{"protocol"})

	apyCurrent = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "defi_aggregator_apy_current",
		Help: "Current APY per protocol",
	}, []string{"protocol"})

	cacheHits = promauto.NewCounter(prometheus.CounterOpts{
		Name: "defi_aggregator_cache_hits_total",
		Help: "Cache hits",
	})

	cacheMisses = promauto.NewCounter(prometheus.CounterOpts{
		Name: "defi_aggregator_cache_misses_total",
		Help: "Cache misses",
	})
)

// ---------------------------------------------------------------------------
// API types
// ---------------------------------------------------------------------------

// APIError is the structured error response body.
type APIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// SnapshotResponse is a single protocol entry in the /current response.
type SnapshotResponse struct {
	Protocol  string    `json:"protocol"`
	APY       float64   `json:"apy"`
	FetchedAt time.Time `json:"fetched_at"`
}

// CurrentResponse is the response body for GET /v1/yields/current.
type CurrentResponse struct {
	Data []SnapshotResponse `json:"data"`
	Best string             `json:"best"`
}

// HistoryEntry is a single APY reading in the /history response.
type HistoryEntry struct {
	APY       float64   `json:"apy"`
	FetchedAt time.Time `json:"fetched_at"`
}

// HistoryResponse is the response body for GET /v1/yields/history.
type HistoryResponse struct {
	Protocol string         `json:"protocol"`
	History  []HistoryEntry `json:"history"`
}

// ProtocolResult holds a single protocol fetch result.
type ProtocolResult struct {
	Protocol string
	APY      float64
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// Service holds the application state: protocol clients, cache, repository, logger.
type Service struct {
	clients []protocols.ProtocolClient
	cache   *cache.TTLCache[string, float64]
	repo    repository.YieldRepository
	log     *zap.Logger
}

// fetchAll concurrently fetches APY from all registered protocol clients,
// updates the cache and Prometheus gauges, and persists results to the DB.
func (s *Service) fetchAll(ctx context.Context) {
	results := make([]ProtocolResult, len(s.clients))

	g, gctx := errgroup.WithContext(ctx)
	for i, client := range s.clients {
		i, client := i, client
		g.Go(func() error {
			start := time.Now()
			apy, err := client.FetchAPY(gctx)
			fetchDuration.WithLabelValues(client.Name()).Observe(time.Since(start).Seconds())

			if err != nil {
				s.log.Error("failed to fetch APY",
					zap.String("protocol", client.Name()),
					zap.Error(err),
				)
				fetchErrors.WithLabelValues(client.Name()).Inc()
				return nil // don't abort other goroutines
			}

			results[i] = ProtocolResult{Protocol: client.Name(), APY: apy}
			s.cache.Set(client.Name(), apy)
			apyCurrent.WithLabelValues(client.Name()).Set(apy)

			s.log.Info("fetched APY",
				zap.String("protocol", client.Name()),
				zap.Float64("apy", apy),
			)
			return nil
		})
	}
	_ = g.Wait()

	// Persist non-zero results to the database.
	for _, r := range results {
		if r.APY > 0 {
			snap := &db.APYSnapshot{
				Protocol:  r.Protocol,
				APY:       r.APY,
				FetchedAt: time.Now().UTC(),
			}
			if err := s.repo.SaveSnapshot(ctx, snap); err != nil {
				s.log.Error("failed to save snapshot",
					zap.String("protocol", r.Protocol),
					zap.Error(err),
				)
			}
		}
	}
}

// startFetchLoop runs fetchAll on the given interval until ctx is cancelled.
func (s *Service) startFetchLoop(ctx context.Context, interval time.Duration) {
	// Run once immediately, then on interval.
	s.fetchAll(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			s.log.Info("fetch loop stopped")
			return
		case <-ticker.C:
			s.fetchAll(ctx)
		}
	}
}

// ---------------------------------------------------------------------------
// HTTP handlers
// ---------------------------------------------------------------------------

// Handler holds handler dependencies.
type Handler struct {
	repo repository.YieldRepository
	log  *zap.Logger
}

// GetCurrent handles GET /v1/yields/current.
func (h *Handler) GetCurrent(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	snapshots, err := h.repo.GetLatest(ctx)
	if err != nil {
		h.log.Error("GetLatest failed", zap.Error(err))
		c.JSON(http.StatusInternalServerError, APIError{Code: 500, Message: "internal server error"})
		return
	}

	data := make([]SnapshotResponse, 0, len(snapshots))
	var best string
	var bestAPY float64

	for _, s := range snapshots {
		data = append(data, SnapshotResponse{
			Protocol:  s.Protocol,
			APY:       s.APY,
			FetchedAt: s.FetchedAt,
		})
		if s.APY > bestAPY {
			bestAPY = s.APY
			best = s.Protocol
		}
	}

	c.JSON(http.StatusOK, CurrentResponse{Data: data, Best: best})
}

// validProtocols is the set of known protocol names.
var validProtocols = map[string]struct{}{
	"etherfi":    {},
	"lido":       {},
	"rocketpool": {},
}

// GetHistory handles GET /v1/yields/history?protocol=<name>&days=<n>.
func (h *Handler) GetHistory(c *gin.Context) {
	protocol := c.Query("protocol")
	if protocol == "" {
		c.JSON(http.StatusBadRequest, APIError{Code: 400, Message: "protocol query param is required"})
		return
	}
	if _, ok := validProtocols[protocol]; !ok {
		c.JSON(http.StatusBadRequest, APIError{
			Code:    400,
			Message: fmt.Sprintf("unknown protocol %q; must be one of: etherfi, lido, rocketpool", protocol),
		})
		return
	}

	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days <= 0 {
		days = 30
	}
	if days > 90 {
		days = 90
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	snapshots, err := h.repo.GetHistory(ctx, protocol, days)
	if err != nil {
		h.log.Error("GetHistory failed",
			zap.String("protocol", protocol),
			zap.Int("days", days),
			zap.Error(err),
		)
		c.JSON(http.StatusInternalServerError, APIError{Code: 500, Message: "internal server error"})
		return
	}

	history := make([]HistoryEntry, 0, len(snapshots))
	for _, s := range snapshots {
		history = append(history, HistoryEntry{APY: s.APY, FetchedAt: s.FetchedAt})
	}

	c.JSON(http.StatusOK, HistoryResponse{Protocol: protocol, History: history})
}

// ---------------------------------------------------------------------------
// main
// ---------------------------------------------------------------------------

func main() {
	// Load configuration.
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	// Init logger.
	log, err := logger.New("aggregator")
	if err != nil {
		fmt.Fprintf(os.Stderr, "logger error: %v\n", err)
		os.Exit(1)
	}
	defer log.Sync() //nolint:errcheck

	// Connect to DB.
	sqlDB, err := sqlx.Connect("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatal("failed to connect to database", zap.Error(err))
	}
	defer sqlDB.Close()

	// Build components.
	httpClient := &http.Client{Timeout: 15 * time.Second}

	lidoClient := protocols.NewLidoClient(httpClient)
	rocketPoolClient := protocols.NewRocketPoolClient(httpClient)
	etherFiClient := protocols.NewEtherFiClient(httpClient, cfg.DuneAPIKey).WithLogger(log)

	apyCache := cache.New[string, float64](
		cfg.AggregatorCacheTTL,
		func() { cacheHits.Inc() },
		func() { cacheMisses.Inc() },
	)

	repo := repository.NewPostgresYieldRepository(sqlDB)

	svc := &Service{
		clients: []protocols.ProtocolClient{lidoClient, rocketPoolClient, etherFiClient},
		cache:   apyCache,
		repo:    repo,
		log:     log,
	}

	// Graceful shutdown context.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Start fetch loop in background.
	go svc.startFetchLoop(ctx, cfg.AggregatorInterval)

	// Set up HTTP server.
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	h := &Handler{repo: repo, log: log}

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	v1 := r.Group("/v1")
	{
		yields := v1.Group("/yields")
		{
			yields.GET("/current", h.GetCurrent)
			yields.GET("/history", h.GetHistory)
		}
	}

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.APIPort),
		Handler: r,
	}

	// Start HTTP server in background.
	go func() {
		log.Info("aggregator listening", zap.Int("port", cfg.APIPort))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal("server error", zap.Error(err))
		}
	}()

	// Wait for shutdown signal.
	<-ctx.Done()
	log.Info("shutting down aggregator")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", zap.Error(err))
	}
}
