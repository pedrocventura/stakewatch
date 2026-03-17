# Spec 05 — Tracker Service

## What to build

`backend/tracker/` — registers wallets, fetches historical events, streams real-time updates via SSE.

---

## File Structure

```
backend/tracker/
├── cmd/
│   └── main.go
└── internal/
    ├── history/
    │   └── fetcher.go
    ├── sse/
    │   └── handler.go
    └── repository/
        └── wallets.go
```

---

## File: `backend/tracker/internal/repository/wallets.go`

### Interface

```go
package repository

import (
    "context"
    "github.com/pedronauck/defi-analytics-platform/backend/shared/db"
)

type WalletRepository interface {
    Register(ctx context.Context, address string) error
    List(ctx context.Context) ([]string, error)
    Exists(ctx context.Context, address string) (bool, error)
    UpdateLastSyncedBlock(ctx context.Context, address string, block uint64) error
    GetLastSyncedBlock(ctx context.Context, address string) (uint64, error)
}

// EventQueryRepository is a read-only view into staking_events.
// The tracker reads events that were written by the indexer.
type EventQueryRepository interface {
    GetByWallet(ctx context.Context, wallet string, limit int) ([]*db.StakingEvent, error)
    GetNewSince(ctx context.Context, wallet string, afterBlock uint64) ([]*db.StakingEvent, error)
    GetPosition(ctx context.Context, wallet string) (*WalletPosition, error)
}

type WalletPosition struct {
    Address           string
    TotalDepositedETH float64
    TotalWithdrawnETH float64
    NetPositionETH    float64
    EventCount        int64
}
```

### Implementation: `PostgresWalletRepository`

```go
type PostgresWalletRepository struct {
    db *sqlx.DB
}
```

#### Register

```sql
INSERT INTO watched_wallets (address)
VALUES ($1)
ON CONFLICT (address) DO NOTHING
```

Returns nil even if wallet already exists.

#### List

```sql
SELECT address FROM watched_wallets ORDER BY registered_at DESC
```

#### Exists

```sql
SELECT EXISTS(SELECT 1 FROM watched_wallets WHERE address = $1)
```

#### UpdateLastSyncedBlock / GetLastSyncedBlock

```sql
UPDATE watched_wallets SET last_synced_block = $2 WHERE address = $1
SELECT last_synced_block FROM watched_wallets WHERE address = $1
```

### Implementation: `PostgresEventQueryRepository`

#### GetByWallet

```sql
SELECT * FROM staking_events WHERE wallet = $1 ORDER BY block_number DESC LIMIT $2
```

#### GetNewSince

```sql
SELECT * FROM staking_events
WHERE wallet = $1 AND block_number > $2
ORDER BY block_number ASC
```

#### GetPosition

```sql
SELECT
    COUNT(*)                                                    AS event_count,
    COALESCE(SUM(CASE WHEN event_type='deposit'  THEN amount_eth ELSE 0 END), 0) AS total_deposited,
    COALESCE(SUM(CASE WHEN event_type='withdraw' THEN amount_eth ELSE 0 END), 0) AS total_withdrawn
FROM staking_events
WHERE wallet = $1
```

Compute `NetPositionETH = TotalDepositedETH - TotalWithdrawnETH` in Go (not SQL).

---

## File: `backend/tracker/internal/history/fetcher.go`

Fetches historical events via `eth_getLogs` when a wallet is first registered.

```go
package history

type Fetcher struct {
    ethClient *ethclient.Client
    contractAddr common.Address
    repo      repository.WalletRepository
    eventRepo repository.EventQueryRepository  // to check if already indexed
    logger    *zap.Logger
}

func New(ethClient *ethclient.Client, contractAddr common.Address, repo repository.WalletRepository, eventRepo repository.EventQueryRepository, logger *zap.Logger) *Fetcher

func (f *Fetcher) FetchHistory(ctx context.Context, wallet string) error
```

### FetchHistory logic

```
1. Get current block: ethClient.BlockNumber(ctx)
2. Get lastSyncedBlock for wallet from repo
3. If lastSyncedBlock == 0: fetch from block 19_000_000 (Ether.fi launch approx)
4. Query via FilterLogs:
   ethereum.FilterQuery{
     FromBlock: big.NewInt(int64(fromBlock)),
     ToBlock:   nil,  // latest
     Addresses: []common.Address{contractAddr},
     Topics:    [][]common.Hash{{depositedTopic, withdrawnTopic}, {common.HexToHash(wallet)}},
   }
5. Parse each log → StakingEvent (same parseLog as indexer — extract to shared util or duplicate)
6. Save each event via eventRepo (idempotent ON CONFLICT)
7. Update lastSyncedBlock to current block
```

Note: Topics[1] filters by wallet address as indexed parameter. This is an important optimization.

### Prometheus metric

```go
historyFetchDuration := promauto.NewHistogram(prometheus.HistogramOpts{
    Name:    "defi_tracker_history_fetch_duration_seconds",
    Help:    "Time to fetch wallet history via eth_getLogs",
    Buckets: prometheus.DefBuckets,
})
```

---

## File: `backend/tracker/internal/sse/handler.go`

Server-Sent Events streaming for wallet updates.

### SSE Broker

```go
package sse

import (
    "sync"
    "github.com/pedronauck/defi-analytics-platform/backend/shared/db"
)

// Broker manages SSE subscriptions per wallet address.
type Broker struct {
    mu          sync.RWMutex
    subscribers map[string][]chan *db.StakingEvent  // wallet → list of channels
    // metrics
    activeConnections prometheus.Gauge
    eventsStreamed    prometheus.Counter
}

func NewBroker(activeConnections prometheus.Gauge, eventsStreamed prometheus.Counter) *Broker

// Subscribe returns a channel that receives events for the given wallet.
// The caller must call Unsubscribe when done.
func (b *Broker) Subscribe(wallet string) chan *db.StakingEvent

// Unsubscribe removes a subscription.
func (b *Broker) Unsubscribe(wallet string, ch chan *db.StakingEvent)

// Publish sends an event to all subscribers for the given wallet.
func (b *Broker) Publish(wallet string, event *db.StakingEvent)
```

### SSE HTTP handler

```go
// StreamWallet is a Gin handler for GET /v1/wallets/:address/stream
func (b *Broker) StreamWallet(c *gin.Context) {
    address := c.Param("address")
    // validate Ethereum address format

    // Set SSE headers
    c.Header("Content-Type", "text/event-stream")
    c.Header("Cache-Control", "no-cache")
    c.Header("Connection", "keep-alive")
    c.Header("X-Accel-Buffering", "no")  // disable nginx buffering

    ch := b.Subscribe(address)
    defer b.Unsubscribe(address, ch)

    b.activeConnections.Inc()
    defer b.activeConnections.Dec()

    // Send initial connection event
    c.SSEvent("connected", gin.H{"address": address})
    c.Writer.Flush()

    for {
        select {
        case <-c.Request.Context().Done():
            return
        case event, ok := <-ch:
            if !ok { return }
            c.SSEvent("event", event)
            c.Writer.Flush()
            b.eventsStreamed.Add(1)
        }
    }
}
```

### Background poller

The tracker needs to poll the database for new events and publish to subscribers.
In `cmd/main.go`, run a goroutine:

```go
func (s *Service) pollNewEvents(ctx context.Context) {
    ticker := time.NewTicker(2 * time.Second)
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done(): return
        case <-ticker.C:
            wallets, _ := s.walletRepo.List(ctx)
            for _, wallet := range wallets {
                lastBlock, _ := s.walletRepo.GetLastSyncedBlock(ctx, wallet)
                events, _ := s.eventRepo.GetNewSince(ctx, wallet, lastBlock)
                for _, event := range events {
                    s.broker.Publish(wallet, event)
                }
                if len(events) > 0 {
                    s.walletRepo.UpdateLastSyncedBlock(ctx, wallet, events[len(events)-1].BlockNumber)
                }
            }
        }
    }
}
```

---

## HTTP Routes (cmd/main.go)

```go
r := gin.New()
r.Use(gin.Recovery())

v1 := r.Group("/v1")
{
    v1.POST("/wallets", h.RegisterWallet)
    v1.GET("/wallets/:address/stream", broker.StreamWallet)
    v1.GET("/wallets/:address/position", h.GetPosition)
}

r.GET("/health", h.Health)
r.GET("/metrics", gin.WrapH(promhttp.Handler()))
```

### POST /v1/wallets handler

```go
func (h *Handler) RegisterWallet(c *gin.Context) {
    var req struct {
        Address string `json:"address" binding:"required"`
    }
    if err := c.ShouldBindJSON(&req); err != nil {
        c.JSON(400, APIError{Code: 400, Message: "address is required"})
        return
    }

    // validate Ethereum address (must start with 0x, be 42 chars, hex)
    if !isValidEthAddress(req.Address) {
        c.JSON(400, APIError{Code: 400, Message: "invalid Ethereum address"})
        return
    }

    addr := strings.ToLower(req.Address)

    ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
    defer cancel()

    if err := h.walletRepo.Register(ctx, addr); err != nil {
        // log and return 500
        return
    }

    // Start history fetch in background (don't block the HTTP response)
    go func() {
        bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
        defer cancel()
        if err := h.fetcher.FetchHistory(bgCtx, addr); err != nil {
            h.logger.Error("history fetch failed", zap.String("wallet", addr), zap.Error(err))
        }
    }()

    c.JSON(201, gin.H{
        "address":       addr,
        "registered_at": time.Now().UTC(),
    })
}
```

### GET /v1/wallets/:address/position handler

```go
func (h *Handler) GetPosition(c *gin.Context) {
    address := strings.ToLower(c.Param("address"))

    ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
    defer cancel()

    exists, _ := h.walletRepo.Exists(ctx, address)
    if !exists {
        c.JSON(404, APIError{Code: 404, Message: "wallet not found"})
        return
    }

    position, err := h.eventRepo.GetPosition(ctx, address)
    if err != nil {
        // log and return 500
        return
    }

    c.JSON(200, gin.H{
        "address":             position.Address,
        "total_deposited_eth": position.TotalDepositedETH,
        "total_withdrawn_eth": position.TotalWithdrawnETH,
        "net_position_eth":    position.NetPositionETH,
        "event_count":         position.EventCount,
    })
}
```

---

## Prometheus Metrics

```go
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
```

Update `walletsTracked` after every Register call by querying the count.

---

## Dockerfile: `backend/tracker/Dockerfile`

Same multi-stage pattern. Build target: `./tracker/cmd/main.go`. Binary: `/bin/tracker`. Port: `8081`.

---

## Acceptance Criteria

- [ ] `go build ./tracker/...` passes
- [ ] `go test ./tracker/...` passes
- [ ] `POST /v1/wallets` registers wallet and triggers background history fetch
- [ ] `GET /v1/wallets/:address/stream` keeps connection open, sends SSE events
- [ ] `GET /v1/wallets/:address/position` returns correct aggregated position
- [ ] Unknown wallet returns 404
- [ ] Invalid Ethereum address returns 400
- [ ] SSE connections are cleaned up on client disconnect
- [ ] No goroutine leaks

## Tests to write

`backend/tracker/internal/repository/wallets_test.go`:
- TestRegister_New — registers wallet, verifies row
- TestRegister_Duplicate — registers same wallet twice, no error
- TestExists_Found / TestExists_NotFound
- TestGetPosition_Empty — no events, all zeros

`backend/tracker/internal/sse/handler_test.go`:
- TestBroker_Subscribe_Publish — subscribe, publish event, verify received on channel
- TestBroker_Unsubscribe — unsubscribe removes channel, publish doesn't block
- TestBroker_MultipleSubscribers — two subscribers for same wallet, both receive

`backend/tracker/cmd/handler_test.go`:
- TestRegisterWallet_InvalidAddress — "notanaddress" → 400
- TestRegisterWallet_Valid — valid address → 201
- TestGetPosition_NotFound — unregistered wallet → 404
