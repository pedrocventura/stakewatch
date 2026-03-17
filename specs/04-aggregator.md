# Spec 04 — Aggregator Service

## What to build

`backend/aggregator/` — fetches APY data from three DeFi protocols concurrently, caches results with TTL, persists history to PostgreSQL, exposes REST endpoints.

---

## File Structure

```
backend/aggregator/
├── cmd/
│   └── main.go
└── internal/
    ├── protocols/
    │   ├── interface.go
    │   ├── lido.go
    │   ├── rocketpool.go
    │   └── etherfi.go
    ├── cache/
    │   └── ttl.go
    └── repository/
        └── yields.go
```

---

## File: `backend/aggregator/internal/protocols/interface.go`

```go
package protocols

import "context"

// ProtocolClient fetches the current APY for a single DeFi protocol.
type ProtocolClient interface {
    // Name returns the protocol identifier: "etherfi", "lido", "rocketpool"
    Name() string
    // FetchAPY returns the current APY as a percentage (e.g., 4.32 means 4.32%).
    FetchAPY(ctx context.Context) (float64, error)
}
```

---

## File: `backend/aggregator/internal/protocols/lido.go`

### API

```
GET https://eth-api.lido.fi/v1/protocol/steth/apr/last
```

Response shape:
```json
{
  "data": {
    "apr": 3.98
  }
}
```

### Implementation

```go
type LidoClient struct {
    httpClient *http.Client
    baseURL    string  // injectable for tests
}

func NewLidoClient(httpClient *http.Client) *LidoClient

func (c *LidoClient) Name() string { return "lido" }

func (c *LidoClient) FetchAPY(ctx context.Context) (float64, error) {
    // GET baseURL/v1/protocol/steth/apr/last
    // parse response
    // return data.apr as float64
    // wrap errors: fmt.Errorf("lido: FetchAPY: %w", err)
}
```

---

## File: `backend/aggregator/internal/protocols/rocketpool.go`

### API

```
GET https://api.rocketpool.net/api/apr
```

Response shape:
```json
{
  "yearlyAPR": "3.75"
}
```

Note: `yearlyAPR` is a **string**, not a float. Must use `strconv.ParseFloat`.

### Implementation

```go
type RocketPoolClient struct {
    httpClient *http.Client
    baseURL    string
}

func NewRocketPoolClient(httpClient *http.Client) *RocketPoolClient

func (c *RocketPoolClient) Name() string { return "rocketpool" }

func (c *RocketPoolClient) FetchAPY(ctx context.Context) (float64, error) {
    // GET baseURL/api/apr
    // parse response — yearlyAPR is string, convert to float64
    // wrap errors: fmt.Errorf("rocketpool: FetchAPY: %w", err)
}
```

---

## File: `backend/aggregator/internal/protocols/etherfi.go`

### API

Ether.fi APY via Dune Analytics:
```
GET https://api.dune.com/api/v1/query/3326975/results?limit=1
Header: X-Dune-API-Key: {DUNE_API_KEY}
```

Response shape:
```json
{
  "result": {
    "rows": [
      {
        "apr": 4.32
      }
    ]
  }
}
```

If `DUNE_API_KEY` is empty, return a hardcoded mock value of `4.50` and log a warning. This allows the service to start without a real API key.

### Implementation

```go
type EtherFiClient struct {
    httpClient *http.Client
    baseURL    string
    apiKey     string
}

func NewEtherFiClient(httpClient *http.Client, apiKey string) *EtherFiClient

func (c *EtherFiClient) Name() string { return "etherfi" }

func (c *EtherFiClient) FetchAPY(ctx context.Context) (float64, error) {
    // if apiKey == "": log warning, return 4.50, nil
    // GET baseURL/api/v1/query/3326975/results?limit=1
    // Header: X-Dune-API-Key: apiKey
    // parse response, return result.rows[0].apr
    // wrap errors: fmt.Errorf("etherfi: FetchAPY: %w", err)
}
```

---

## File: `backend/aggregator/internal/cache/ttl.go`

Thread-safe in-memory cache with TTL. Generic over value type.

```go
package cache

import (
    "sync"
    "time"
)

type entry[V any] struct {
    value     V
    expiresAt time.Time
}

// TTLCache is a thread-safe key-value cache with per-entry TTL.
type TTLCache[K comparable, V any] struct {
    mu      sync.RWMutex
    entries map[K]entry[V]
    ttl     time.Duration
}

func New[K comparable, V any](ttl time.Duration) *TTLCache[K, V]

// Set stores a value with the configured TTL.
func (c *TTLCache[K, V]) Set(key K, value V)

// Get returns the value and true if present and not expired.
// Returns zero value and false if missing or expired.
func (c *TTLCache[K, V]) Get(key K) (V, bool)

// Delete removes a key.
func (c *TTLCache[K, V]) Delete(key K)
```

Cache key for aggregator: `string` (protocol name). Cache value: `float64` (APY).

Metrics to increment (passed as callbacks or registered externally):
- On Get hit: increment `defi_aggregator_cache_hits_total`
- On Get miss: increment `defi_aggregator_cache_misses_total`

Use callbacks to avoid importing prometheus in the cache package:
```go
type TTLCache[K comparable, V any] struct {
    // ...
    onHit  func()
    onMiss func()
}

func New[K comparable, V any](ttl time.Duration, onHit, onMiss func()) *TTLCache[K, V]
```

---

## File: `backend/aggregator/internal/repository/yields.go`

### Interface

```go
type YieldRepository interface {
    SaveSnapshot(ctx context.Context, snapshot *db.APYSnapshot) error
    GetLatest(ctx context.Context) ([]*db.APYSnapshot, error)
    GetHistory(ctx context.Context, protocol string, days int) ([]*db.APYSnapshot, error)
}
```

### Implementation

```go
type PostgresYieldRepository struct {
    db *sqlx.DB
}

func NewPostgresYieldRepository(db *sqlx.DB) *PostgresYieldRepository
```

#### SaveSnapshot

```sql
INSERT INTO apy_snapshots (protocol, apy, fetched_at)
VALUES ($1, $2, $3)
```

No conflict handling needed — each fetch creates a new snapshot.

#### GetLatest

Returns the most recent snapshot per protocol:

```sql
SELECT DISTINCT ON (protocol) *
FROM apy_snapshots
ORDER BY protocol, fetched_at DESC
```

#### GetHistory

```sql
SELECT * FROM apy_snapshots
WHERE protocol = $1
  AND fetched_at >= NOW() - ($2 || ' days')::INTERVAL
ORDER BY fetched_at ASC
```

---

## Aggregator Service Logic (in `cmd/main.go`)

### Fetch loop

Every `cfg.AggregatorInterval`:

```go
func (s *Service) fetchAll(ctx context.Context) {
    g, ctx := errgroup.WithContext(ctx)
    results := make([]ProtocolResult, len(s.clients))

    for i, client := range s.clients {
        i, client := i, client  // capture loop vars
        g.Go(func() error {
            apy, err := client.FetchAPY(ctx)
            if err != nil {
                fetchErrors.WithLabelValues(client.Name()).Inc()
                return nil  // don't fail other goroutines on one protocol error
            }
            results[i] = ProtocolResult{Protocol: client.Name(), APY: apy}
            s.cache.Set(client.Name(), apy)
            apyCurrent.WithLabelValues(client.Name()).Set(apy)
            return nil
        })
    }
    g.Wait()

    // persist non-zero results to DB
    for _, r := range results {
        if r.APY > 0 {
            s.repo.SaveSnapshot(ctx, &db.APYSnapshot{Protocol: r.Protocol, APY: r.APY, FetchedAt: time.Now()})
        }
    }
}
```

### HTTP handlers (Gin)

#### GET /v1/yields/current

```go
func (h *Handler) GetCurrent(c *gin.Context) {
    ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
    defer cancel()

    snapshots, err := h.repo.GetLatest(ctx)
    // handle err → 500

    // find best protocol (highest APY)
    // build response matching API contract in spec 00
    c.JSON(200, response)
}
```

#### GET /v1/yields/history

Query params: `protocol` (required), `days` (optional, default 30, max 90)

```go
func (h *Handler) GetHistory(c *gin.Context) {
    protocol := c.Query("protocol")
    if protocol == "" {
        c.JSON(400, APIError{Code: 400, Message: "protocol query param is required"})
        return
    }
    // validate protocol is one of: etherfi, lido, rocketpool

    days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
    if days > 90 { days = 90 }

    // fetch from repo and return
}
```

---

## Prometheus Metrics

```go
fetchDuration := promauto.NewHistogramVec(prometheus.HistogramOpts{
    Name:    "defi_aggregator_fetch_duration_seconds",
    Help:    "APY fetch latency per protocol",
    Buckets: prometheus.DefBuckets,
}, []string{"protocol"})

fetchErrors := promauto.NewCounterVec(prometheus.CounterOpts{
    Name: "defi_aggregator_fetch_errors_total",
    Help: "APY fetch errors per protocol",
}, []string{"protocol"})

apyCurrent := promauto.NewGaugeVec(prometheus.GaugeOpts{
    Name: "defi_aggregator_apy_current",
    Help: "Current APY per protocol",
}, []string{"protocol"})

cacheHits := promauto.NewCounter(prometheus.CounterOpts{
    Name: "defi_aggregator_cache_hits_total",
    Help: "Cache hits",
})

cacheMisses := promauto.NewCounter(prometheus.CounterOpts{
    Name: "defi_aggregator_cache_misses_total",
    Help: "Cache misses",
})
```

---

## Dockerfile: `backend/aggregator/Dockerfile`

Same multi-stage pattern as indexer, but build target is `./aggregator/cmd/main.go`.
Output binary: `/bin/aggregator`. Expose port `8080`.

---

## Acceptance Criteria

- [ ] `go build ./aggregator/...` passes
- [ ] `go test ./aggregator/...` passes
- [ ] All three protocol clients fetch real data (or mock with `httptest.NewServer`)
- [ ] Concurrent fetch completes in ≤ max(individual latencies) not sum
- [ ] Cache prevents duplicate HTTP calls within TTL window
- [ ] `GET /v1/yields/current` returns correct JSON shape
- [ ] `GET /v1/yields/history?protocol=lido&days=7` returns filtered results
- [ ] Missing `protocol` param returns 400
- [ ] `/metrics` returns Prometheus metrics including `defi_aggregator_apy_current`

## Tests to write

`backend/aggregator/internal/protocols/lido_test.go`:
- TestFetchAPY_Success — httptest.NewServer returning valid JSON, verify APY parsed
- TestFetchAPY_InvalidJSON — server returns garbage, verify error
- TestFetchAPY_Timeout — server hangs, ctx timeout triggers, verify error

`backend/aggregator/internal/protocols/rocketpool_test.go`:
- Same pattern, verify string→float64 parsing

`backend/aggregator/internal/protocols/etherfi_test.go`:
- TestFetchAPY_NoAPIKey — apiKey="", verify returns 4.50 without HTTP call

`backend/aggregator/internal/cache/ttl_test.go`:
- TestSet_Get — set a value, get before TTL expires
- TestGet_Expired — set value, wait for TTL, verify Get returns false
- TestGet_Miss — key not set, verify returns false

`backend/aggregator/internal/repository/yields_test.go`:
- TestSaveSnapshot — saves snapshot, sqlmock verifies SQL
- TestGetLatest — returns one row per protocol (DISTINCT ON behavior)
- TestGetHistory — filters by protocol and date range
