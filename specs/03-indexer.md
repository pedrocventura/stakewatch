# Spec 03 — Indexer Service

## What to build

`backend/indexer/` — listens to Ether.fi smart contract events on Ethereum Mainnet via WebSocket, processes them in a worker pool, persists to PostgreSQL with idempotency.

---

## File Structure

```
backend/indexer/
├── cmd/
│   └── main.go
└── internal/
    ├── chain/
    │   └── listener.go
    └── repository/
        └── events.go
```

---

## File: `backend/indexer/internal/repository/events.go`

### Interface

```go
package repository

import (
    "context"
    "time"
    "github.com/pedronauck/defi-analytics-platform/backend/shared/db"
)

type EventRepository interface {
    Save(ctx context.Context, event *db.StakingEvent) error
    GetByWallet(ctx context.Context, wallet string, limit int) ([]*db.StakingEvent, error)
    GetRecent(ctx context.Context, limit int) ([]*db.StakingEvent, error)
    CountSince(ctx context.Context, since time.Time) (int64, error)
}
```

### Implementation: `PostgresEventRepository`

```go
type PostgresEventRepository struct {
    db *sqlx.DB
}

func NewPostgresEventRepository(db *sqlx.DB) *PostgresEventRepository
```

#### Save — idempotent insert

```sql
INSERT INTO staking_events (tx_hash, block_number, event_type, wallet, amount_wei, amount_eth, timestamp)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (tx_hash, event_type) DO NOTHING
```

If ON CONFLICT triggers (duplicate), return nil (not an error — idempotent by design).

#### GetByWallet

```sql
SELECT * FROM staking_events
WHERE wallet = $1
ORDER BY block_number DESC
LIMIT $2
```

#### GetRecent

```sql
SELECT * FROM staking_events
ORDER BY block_number DESC
LIMIT $1
```

#### CountSince

```sql
SELECT COUNT(*) FROM staking_events WHERE timestamp >= $1
```

---

## File: `backend/indexer/internal/chain/listener.go`

### Ether.fi Contract ABI (minimal — only what we need)

The Ether.fi staking contract emits these events:
```
event Deposited(address indexed wallet, uint256 amount)
event Withdrawn(address indexed wallet, uint256 amount)
```

Use `go-ethereum/accounts/abi` to define the ABI inline (no external JSON file):
```go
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
```

### Listener struct

```go
type Listener struct {
    rpcURL      string
    contractAddr common.Address
    repo        repository.EventRepository
    workers     int
    logger      *zap.Logger
    // Prometheus metrics (see Metrics section below)
    eventsTotal      *prometheus.CounterVec
    blockLag         prometheus.Gauge
    workerQueueSize  prometheus.Gauge
    reconnections    prometheus.Counter
    processingDuration *prometheus.HistogramVec
}

func New(
    rpcURL string,
    contractAddr string,
    repo repository.EventRepository,
    workers int,
    logger *zap.Logger,
) *Listener
```

### Run method

```go
func (l *Listener) Run(ctx context.Context) error
```

Pseudocode:
```
1. connect to Ethereum WebSocket (ethclient.Dial)
2. parse contract ABI
3. subscribe to logs: ethereum.FilterQuery{Addresses: [contractAddr]}
4. start N worker goroutines, each reading from a buffered channel (size: workers * 10)
5. loop:
   select:
     case <-ctx.Done():
       drain channel, wait for workers to finish, return nil
     case err := <-subscription.Err():
       log reconnection attempt
       reconnections.Inc()
       exponential backoff (base 1s, max 60s, jitter)
       reconnect and resubscribe
     case log := <-logsChan:
       workerQueueSize.Set(float64(len(jobsChan)))
       send log to jobsChan (non-blocking with select + default to drop if full, log warning)
```

### Worker goroutine

Each worker:
```
loop:
  select:
    case <-ctx.Done(): return
    case rawLog := <-jobsChan:
      start := time.Now()
      event, err := parseLog(rawLog, contractABI)
      if err: log + continue
      err = repo.Save(ctx, event)
      if err: log + continue
      eventsTotal.WithLabelValues(event.EventType).Inc()
      processingDuration.WithLabelValues(event.EventType).Observe(time.Since(start).Seconds())
      log.Info("event processed", fields...)
```

### parseLog function

```go
func parseLog(rawLog types.Log, abi abi.ABI) (*db.StakingEvent, error)
```

- Determine event type from topic[0] (Deposited vs Withdrawn event signature hash)
- Unpack `wallet` from topics[1] (indexed parameter)
- Unpack `amount` from data (non-indexed parameter)
- Convert amount from `*big.Int` to AmountWei (string) and AmountETH (float64 = wei / 1e18)
- Get block timestamp: call `client.HeaderByNumber(ctx, big.NewInt(int64(rawLog.BlockNumber)))`
- Return `*db.StakingEvent`

### Reconnection backoff

```go
func (l *Listener) backoff(attempt int) time.Duration {
    // base: 1s, multiplier: 2, max: 60s, jitter: ±10%
    // attempt 0: ~1s, attempt 1: ~2s, attempt 2: ~4s ... capped at 60s
}
```

### Block lag tracking

In a separate goroutine (started in Run), every 30 seconds:
```go
header, err := client.HeaderByNumber(ctx, nil) // nil = latest
if err == nil {
    lag := header.Number.Int64() - int64(lastIndexedBlock)
    blockLag.Set(float64(lag))
}
```

`lastIndexedBlock` is an `atomic.Uint64` updated after each successful `repo.Save`.

---

## File: `backend/indexer/cmd/main.go`

```go
package main

func main() {
    cfg, err := config.Load()
    if err != nil {
        fmt.Fprintf(os.Stderr, "config error: %v\n", err)
        os.Exit(1)
    }

    logger, err := logger.New("indexer")
    // handle err

    db, err := sqlx.Connect("postgres", cfg.DatabaseURL)
    // handle err
    defer db.Close()

    repo := repository.NewPostgresEventRepository(db)
    listener := chain.New(cfg.EthRPCURL, cfg.EtherFiContract, repo, cfg.IndexerWorkers, logger)

    // HTTP server for /metrics and /health
    r := gin.New()
    r.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
    r.GET("/metrics", gin.WrapH(promhttp.Handler()))

    // Graceful shutdown
    ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
    defer cancel()

    g, ctx := errgroup.WithContext(ctx)
    g.Go(func() error { return listener.Run(ctx) })
    g.Go(func() error { return httpServer.ListenAndServe() }) // start HTTP server
    // handle shutdown on ctx.Done()

    if err := g.Wait(); err != nil {
        logger.Fatal("service exited with error", zap.Error(err))
    }
}
```

---

## Prometheus Metrics

Register all metrics in `cmd/main.go` before passing to Listener:

```go
eventsTotal := promauto.NewCounterVec(prometheus.CounterOpts{
    Name: "defi_indexer_events_total",
    Help: "Total events processed by the indexer",
}, []string{"type"})

eventsPerSecond := promauto.NewGauge(prometheus.GaugeOpts{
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
```

---

## Dockerfile: `backend/indexer/Dockerfile`

Multi-stage, final image < 20MB:
```dockerfile
FROM golang:1.22-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /bin/indexer ./indexer/cmd/main.go

FROM alpine:3.19
RUN apk --no-cache add ca-certificates tzdata
COPY --from=builder /bin/indexer /indexer
EXPOSE 8080
ENTRYPOINT ["/indexer"]
```

Note: the COPY context is `backend/` (the whole backend), so the builder stage has access to shared packages.

---

## Acceptance Criteria

- [ ] `go build ./indexer/...` passes
- [ ] `go test ./indexer/...` passes
- [ ] Listener connects to WebSocket and starts receiving logs
- [ ] Duplicate events (same tx_hash + event_type) are silently ignored
- [ ] On WebSocket disconnection, listener reconnects with exponential backoff
- [ ] `SIGTERM` causes graceful shutdown — in-flight events are processed before exit
- [ ] `/metrics` endpoint returns Prometheus-formatted metrics
- [ ] `/health` returns `{"status":"ok"}`
- [ ] No goroutine leaks (workers all exit when ctx is cancelled)

## Tests to write

`backend/indexer/internal/repository/events_test.go`:
- TestSave_NewEvent — saves event, verifies row in DB via sqlmock
- TestSave_Duplicate — saves same tx_hash+type twice, second returns nil (no error)
- TestGetByWallet — inserts 3 events for wallet A, 2 for wallet B, queries wallet A
- TestCountSince — inserts events with different timestamps, verify count

`backend/indexer/internal/chain/listener_test.go`:
- TestParseLog_Deposit — construct a synthetic types.Log for Deposited event, verify parsed fields
- TestParseLog_Withdraw — same for Withdrawn event
- TestBackoff — verify backoff(0)≈1s, backoff(5)≤60s, backoff(100)≤60s
