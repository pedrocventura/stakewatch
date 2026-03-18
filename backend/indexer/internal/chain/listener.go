package chain

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/pedronauck/defi-analytics-platform/backend/indexer/internal/repository"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/db"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
)

// contractABI is the minimal ABI for the Ether.fi staking contract,
// covering only the events we need to index.
const contractABI = `[
  {
    "anonymous": false,
    "inputs": [
      {"indexed": true,  "name": "wallet", "type": "address"},
      {"indexed": false, "name": "amount", "type": "uint256"}
    ],
    "name": "Deposited",
    "type": "event"
  },
  {
    "anonymous": false,
    "inputs": [
      {"indexed": true,  "name": "wallet", "type": "address"},
      {"indexed": false, "name": "amount", "type": "uint256"}
    ],
    "name": "Withdrawn",
    "type": "event"
  }
]`

// Listener subscribes to Ethereum contract events and persists them via the
// EventRepository. It manages a worker pool for concurrent event processing,
// reconnects on WebSocket errors, and exposes Prometheus metrics.
type Listener struct {
	rpcURL       string
	contractAddr common.Address
	repo         repository.EventRepository
	workers      int
	logger       *zap.Logger

	// Prometheus metrics
	eventsTotal         *prometheus.CounterVec
	blockLag            prometheus.Gauge
	workerQueueSize     prometheus.Gauge
	reconnections       prometheus.Counter
	processingDuration  *prometheus.HistogramVec

	// lastIndexedBlock is updated atomically after each successful Save.
	lastIndexedBlock atomic.Uint64
}

// Metrics groups all Prometheus metrics required by the Listener.
type Metrics struct {
	EventsTotal        *prometheus.CounterVec
	BlockLag           prometheus.Gauge
	WorkerQueueSize    prometheus.Gauge
	Reconnections      prometheus.Counter
	ProcessingDuration *prometheus.HistogramVec
}

// New creates a Listener. Pass Metrics from cmd/main.go where they were
// registered with promauto so the registry stays in one place.
func New(
	rpcURL string,
	contractAddr string,
	repo repository.EventRepository,
	workers int,
	logger *zap.Logger,
	m Metrics,
) *Listener {
	return &Listener{
		rpcURL:             rpcURL,
		contractAddr:       common.HexToAddress(contractAddr),
		repo:               repo,
		workers:            workers,
		logger:             logger,
		eventsTotal:        m.EventsTotal,
		blockLag:           m.BlockLag,
		workerQueueSize:    m.WorkerQueueSize,
		reconnections:      m.Reconnections,
		processingDuration: m.ProcessingDuration,
	}
}

// Run connects to the Ethereum WebSocket, subscribes to contract logs, and
// starts the worker pool. It blocks until ctx is cancelled.
func (l *Listener) Run(ctx context.Context) error {
	parsedABI, err := abi.JSON(strings.NewReader(contractABI))
	if err != nil {
		return fmt.Errorf("chain.Listener.Run: parse ABI: %w", err)
	}

	client, sub, logsChan, err := l.connect(ctx)
	if err != nil {
		return fmt.Errorf("chain.Listener.Run: initial connect: %w", err)
	}

	jobsChan := make(chan types.Log, l.workers*10)

	// Start worker pool.
	var wg workerGroup
	for i := 0; i < l.workers; i++ {
		wg.start(func() {
			l.worker(ctx, client, jobsChan, parsedABI)
		})
	}

	// Background goroutine: update blockLag every 30 s.
	go l.trackBlockLag(ctx, client)

	attempt := 0

	defer func() {
		// Drain and close jobs channel, then wait for workers.
		close(jobsChan)
		wg.wait()
	}()

	for {
		select {
		case <-ctx.Done():
			return nil

		case subErr := <-sub.Err():
			if subErr == nil {
				continue
			}
			l.logger.Warn("subscription error, reconnecting",
				zap.Int("attempt", attempt),
				zap.Error(subErr),
			)
			l.reconnections.Inc()
			sub.Unsubscribe()

			select {
			case <-ctx.Done():
				return nil
			case <-time.After(l.backoff(attempt)):
			}

			attempt++
			client, sub, logsChan, err = l.connect(ctx)
			if err != nil {
				l.logger.Error("reconnect failed", zap.Error(err))
				// Keep trying on next subscription error.
				continue
			}
			// Reset attempt counter on success.
			attempt = 0
			// Restart block-lag tracker with new client.
			go l.trackBlockLag(ctx, client)

		case rawLog := <-logsChan:
			l.workerQueueSize.Set(float64(len(jobsChan)))
			select {
			case jobsChan <- rawLog:
			default:
				l.logger.Warn("worker queue full, dropping log",
					zap.String("tx_hash", rawLog.TxHash.Hex()),
					zap.Uint64("block", rawLog.BlockNumber),
				)
			}
		}
	}
}

// connect dials the RPC endpoint and subscribes to contract logs.
func (l *Listener) connect(ctx context.Context) (*ethclient.Client, ethereum.Subscription, chan types.Log, error) {
	client, err := ethclient.DialContext(ctx, l.rpcURL)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("ethclient.Dial: %w", err)
	}

	query := ethereum.FilterQuery{
		Addresses: []common.Address{l.contractAddr},
	}
	logsChan := make(chan types.Log, 64)
	sub, err := client.SubscribeFilterLogs(ctx, query, logsChan)
	if err != nil {
		client.Close()
		return nil, nil, nil, fmt.Errorf("SubscribeFilterLogs: %w", err)
	}
	l.logger.Info("subscribed to contract logs", zap.String("contract", l.contractAddr.Hex()))
	return client, sub, logsChan, nil
}

// worker reads raw logs from jobsChan, parses them, and saves them to the repo.
func (l *Listener) worker(ctx context.Context, client *ethclient.Client, jobsChan <-chan types.Log, parsedABI abi.ABI) {
	for {
		select {
		case <-ctx.Done():
			return
		case rawLog, ok := <-jobsChan:
			if !ok {
				return
			}
			start := time.Now()

			event, err := parseLog(ctx, rawLog, parsedABI, client)
			if err != nil {
				l.logger.Error("failed to parse log",
					zap.String("tx_hash", rawLog.TxHash.Hex()),
					zap.Error(err),
				)
				continue
			}

			if err := l.repo.Save(ctx, event); err != nil {
				l.logger.Error("failed to save event",
					zap.String("tx_hash", event.TxHash),
					zap.Error(err),
				)
				continue
			}

			l.lastIndexedBlock.Store(event.BlockNumber)
			l.eventsTotal.WithLabelValues(event.EventType).Inc()
			l.processingDuration.WithLabelValues(event.EventType).Observe(time.Since(start).Seconds())

			l.logger.Info("event processed",
				zap.String("tx_hash", event.TxHash),
				zap.Uint64("block_number", event.BlockNumber),
				zap.String("wallet", event.Wallet),
				zap.Float64("amount_eth", event.AmountETH),
				zap.String("event_type", event.EventType),
				zap.Int64("latency_ms", time.Since(start).Milliseconds()),
			)
		}
	}
}

// trackBlockLag periodically compares the latest chain block with the last
// indexed block and updates the blockLag gauge.
func (l *Listener) trackBlockLag(ctx context.Context, client *ethclient.Client) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			header, err := client.HeaderByNumber(ctx, nil)
			if err != nil {
				l.logger.Warn("failed to fetch latest header for block lag", zap.Error(err))
				continue
			}
			lag := header.Number.Int64() - int64(l.lastIndexedBlock.Load())
			l.blockLag.Set(float64(lag))
		}
	}
}

// parseLog converts a raw Ethereum log into a StakingEvent.
// It fetches the block timestamp from the client.
func parseLog(ctx context.Context, rawLog types.Log, parsedABI abi.ABI, client *ethclient.Client) (*db.StakingEvent, error) {
	if len(rawLog.Topics) < 2 {
		return nil, fmt.Errorf("parseLog: expected at least 2 topics, got %d", len(rawLog.Topics))
	}

	depositedSig := parsedABI.Events["Deposited"].ID
	withdrawnSig := parsedABI.Events["Withdrawn"].ID

	var eventType string
	switch rawLog.Topics[0] {
	case depositedSig:
		eventType = "deposit"
	case withdrawnSig:
		eventType = "withdraw"
	default:
		return nil, fmt.Errorf("parseLog: unknown event signature %s", rawLog.Topics[0].Hex())
	}

	// topics[1] is the indexed `wallet` address.
	wallet := common.HexToAddress(rawLog.Topics[1].Hex()).Hex()

	// Unpack the non-indexed `amount` from Data.
	amountArg := abi.Arguments{parsedABI.Events["Deposited"].Inputs[1]}
	if eventType == "withdraw" {
		amountArg = abi.Arguments{parsedABI.Events["Withdrawn"].Inputs[1]}
	}
	values, err := amountArg.Unpack(rawLog.Data)
	if err != nil {
		return nil, fmt.Errorf("parseLog: unpack amount: %w", err)
	}
	amount, ok := values[0].(*big.Int)
	if !ok {
		return nil, fmt.Errorf("parseLog: amount is not *big.Int")
	}

	amountWei := amount.String()

	// Convert wei to ETH: divide by 1e18 using big.Float for precision.
	eth18 := new(big.Float).SetInt(big.NewInt(1e18))
	amountFloat, _ := new(big.Float).Quo(new(big.Float).SetInt(amount), eth18).Float64()

	// Fetch block timestamp.
	var blockTime time.Time
	if client != nil {
		header, err := client.HeaderByNumber(ctx, big.NewInt(int64(rawLog.BlockNumber)))
		if err == nil {
			blockTime = time.Unix(int64(header.Time), 0).UTC()
		}
	}
	if blockTime.IsZero() {
		blockTime = time.Now().UTC()
	}

	return &db.StakingEvent{
		TxHash:      rawLog.TxHash.Hex(),
		BlockNumber: rawLog.BlockNumber,
		EventType:   eventType,
		Wallet:      strings.ToLower(wallet),
		AmountWei:   amountWei,
		AmountETH:   amountFloat,
		Timestamp:   blockTime,
	}, nil
}

// backoff returns an exponential back-off duration with ±10% jitter.
// base=1s, multiplier=2, max=60s.
func (l *Listener) backoff(attempt int) time.Duration {
	const (
		base   = float64(time.Second)
		maxDur = float64(60 * time.Second)
	)
	d := base * math.Pow(2, float64(attempt))
	if d > maxDur {
		d = maxDur
	}
	// Apply ±10% jitter.
	jitter := d * 0.1 * (2*rand.Float64() - 1)
	return time.Duration(d + jitter)
}

// workerGroup is a minimal wait-group wrapper for worker goroutines.
type workerGroup struct {
	ch chan struct{}
	n  int
}

func (wg *workerGroup) start(fn func()) {
	if wg.ch == nil {
		wg.ch = make(chan struct{}, 64)
	}
	wg.n++
	go func() {
		defer func() { wg.ch <- struct{}{} }()
		fn()
	}()
}

func (wg *workerGroup) wait() {
	for i := 0; i < wg.n; i++ {
		<-wg.ch
	}
}
