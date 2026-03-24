package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/config"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/logger"
	"github.com/pedronauck/defi-analytics-platform/backend/tracker/internal/history"
	"github.com/pedronauck/defi-analytics-platform/backend/tracker/internal/repository"
	"github.com/pedronauck/defi-analytics-platform/backend/tracker/internal/sse"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
)

// APIError is the standard error response structure.
type APIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// isValidEthAddress reports whether s is a valid Ethereum address:
// it must start with "0x", be exactly 42 characters, and the remainder
// must be valid hexadecimal.
func isValidEthAddress(s string) bool {
	if len(s) != 42 {
		return false
	}
	if !strings.HasPrefix(s, "0x") && !strings.HasPrefix(s, "0X") {
		return false
	}
	for _, c := range s[2:] {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// Handler holds the HTTP handler dependencies.
type Handler struct {
	walletRepo    repository.WalletRepository
	eventRepo     repository.EventQueryRepository
	fetcher       *history.Fetcher
	walletsGauge  prometheus.Gauge
	logger        *zap.Logger
}

// RegisterWallet handles POST /v1/wallets.
func (h *Handler) RegisterWallet(c *gin.Context) {
	var req struct {
		Address string `json:"address" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, APIError{Code: 400, Message: "address is required"})
		return
	}

	if !isValidEthAddress(req.Address) {
		c.JSON(http.StatusBadRequest, APIError{Code: 400, Message: "invalid Ethereum address"})
		return
	}

	addr := strings.ToLower(req.Address)

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	if err := h.walletRepo.Register(ctx, addr); err != nil {
		h.logger.Error("failed to register wallet", zap.String("wallet", addr), zap.Error(err))
		c.JSON(http.StatusInternalServerError, APIError{Code: 500, Message: "failed to register wallet"})
		return
	}

	// Update walletsTracked gauge.
	if walletRepo, ok := h.walletRepo.(*repository.PostgresWalletRepository); ok {
		if count, err := walletRepo.CountWallets(ctx); err == nil {
			h.walletsGauge.Set(float64(count))
		}
	}

	// Start history fetch in background — don't block the HTTP response.
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := h.fetcher.FetchHistory(bgCtx, addr); err != nil {
			h.logger.Error("history fetch failed", zap.String("wallet", addr), zap.Error(err))
		}
	}()

	c.JSON(http.StatusCreated, gin.H{
		"address":       addr,
		"registered_at": time.Now().UTC(),
	})
}

// GetPosition handles GET /v1/wallets/:address/position.
func (h *Handler) GetPosition(c *gin.Context) {
	address := strings.ToLower(c.Param("address"))

	if !isValidEthAddress(address) {
		c.JSON(http.StatusBadRequest, APIError{Code: 400, Message: "invalid Ethereum address"})
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	exists, err := h.walletRepo.Exists(ctx, address)
	if err != nil {
		h.logger.Error("failed to check wallet existence", zap.String("wallet", address), zap.Error(err))
		c.JSON(http.StatusInternalServerError, APIError{Code: 500, Message: "internal server error"})
		return
	}
	if !exists {
		c.JSON(http.StatusNotFound, APIError{Code: 404, Message: "wallet not found"})
		return
	}

	position, err := h.eventRepo.GetPosition(ctx, address)
	if err != nil {
		h.logger.Error("failed to get position", zap.String("wallet", address), zap.Error(err))
		c.JSON(http.StatusInternalServerError, APIError{Code: 500, Message: "failed to get position"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"address":             position.Address,
		"total_deposited_eth": position.TotalDepositedETH,
		"total_withdrawn_eth": position.TotalWithdrawnETH,
		"net_position_eth":    position.NetPositionETH,
		"event_count":         position.EventCount,
	})
}

// Health handles GET /health.
func (h *Handler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// pollNewEvents polls all tracked wallets for new staking events and publishes them
// to the SSE broker. It runs every 2 seconds until ctx is cancelled.
func pollNewEvents(ctx context.Context, walletRepo repository.WalletRepository, eventRepo repository.EventQueryRepository, broker *sse.Broker, log *zap.Logger) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			wallets, err := walletRepo.List(ctx)
			if err != nil {
				log.Error("pollNewEvents: failed to list wallets", zap.Error(err))
				continue
			}

			for _, wallet := range wallets {
				lastBlock, err := walletRepo.GetLastSyncedBlock(ctx, wallet)
				if err != nil {
					log.Error("pollNewEvents: failed to get last synced block",
						zap.String("wallet", wallet), zap.Error(err))
					continue
				}

				events, err := eventRepo.GetNewSince(ctx, wallet, lastBlock)
				if err != nil {
					log.Error("pollNewEvents: failed to get new events",
						zap.String("wallet", wallet), zap.Error(err))
					continue
				}

				for _, event := range events {
					broker.Publish(wallet, event)
				}

				if len(events) > 0 {
					newBlock := events[len(events)-1].BlockNumber
					if err := walletRepo.UpdateLastSyncedBlock(ctx, wallet, newBlock); err != nil {
						log.Error("pollNewEvents: failed to update last synced block",
							zap.String("wallet", wallet), zap.Error(err))
					}
				}
			}
		}
	}
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	log, err := logger.New("tracker")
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

	// Connect to Ethereum RPC.
	ethClient, err := ethclient.DialContext(context.Background(), cfg.EthRPCURL)
	if err != nil {
		log.Fatal("failed to connect to Ethereum RPC", zap.Error(err))
	}
	defer ethClient.Close()

	// ── Prometheus metrics ──────────────────────────────────────────────────────

	walletsTracked := promauto.NewGauge(prometheus.GaugeOpts{
		Name: "defi_tracker_wallets_tracked",
		Help: "Number of wallets currently being tracked",
	})

	sseConnectionsActive := promauto.NewGauge(prometheus.GaugeOpts{
		Name: "defi_tracker_sse_connections_active",
		Help: "Active SSE connections",
	})

	historyFetchDuration := promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "defi_tracker_history_fetch_duration_seconds",
		Help:    "Time to fetch wallet history via eth_getLogs",
		Buckets: prometheus.DefBuckets,
	})

	eventsStreamed := promauto.NewCounter(prometheus.CounterOpts{
		Name: "defi_tracker_events_streamed_total",
		Help: "Total events sent via SSE",
	})

	// ── Build components ────────────────────────────────────────────────────────

	walletRepo := repository.NewPostgresWalletRepository(sqlDB)
	eventRepo := repository.NewPostgresEventQueryRepository(sqlDB)
	eventSaveRepo := repository.NewPostgresEventSaveRepository(sqlDB)

	contractAddr := common.HexToAddress(cfg.EtherFiContract)

	fetcher := history.New(
		ethClient,
		contractAddr,
		walletRepo,
		eventSaveRepo,
		log,
		historyFetchDuration,
	)

	broker := sse.NewBroker(sseConnectionsActive, eventsStreamed)

	handler := &Handler{
		walletRepo:   walletRepo,
		eventRepo:    eventRepo,
		fetcher:      fetcher,
		walletsGauge: walletsTracked,
		logger:       log,
	}

	// ── HTTP server ─────────────────────────────────────────────────────────────

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())

	v1 := r.Group("/v1")
	{
		v1.POST("/wallets", handler.RegisterWallet)
		v1.GET("/wallets/:address/stream", broker.StreamWallet)
		v1.GET("/wallets/:address/position", handler.GetPosition)
	}

	r.GET("/health", handler.Health)
	r.GET("/metrics", gin.WrapH(promhttp.Handler()))

	httpServer := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.TrackerPort),
		Handler: r,
	}

	// ── Graceful shutdown ───────────────────────────────────────────────────────

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	g, gCtx := errgroup.WithContext(ctx)

	// Background poller goroutine.
	g.Go(func() error {
		pollNewEvents(gCtx, walletRepo, eventRepo, broker, log)
		return nil
	})

	g.Go(func() error {
		log.Info("tracker HTTP server starting", zap.String("addr", httpServer.Addr))
		if serveErr := httpServer.ListenAndServe(); serveErr != nil && serveErr != http.ErrServerClosed {
			return fmt.Errorf("HTTP server: %w", serveErr)
		}
		return nil
	})

	g.Go(func() error {
		<-gCtx.Done()
		log.Info("shutting down tracker HTTP server")
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutErr := httpServer.Shutdown(shutCtx); shutErr != nil {
			return fmt.Errorf("HTTP server shutdown: %w", shutErr)
		}
		return nil
	})

	if err := g.Wait(); err != nil {
		log.Fatal("tracker service exited with error", zap.Error(err))
	}
}
