# Architecture Overview — DeFi Analytics Platform

## Goal

Portfolio project targeting Ether.fi backend engineering role. Demonstrates:
- Idiomatic Go (interfaces, channels, errgroup, context propagation)
- PostgreSQL with migrations and idempotent writes
- Ethereum on-chain event indexing via go-ethereum WebSocket
- REST APIs with Gin + Server-Sent Events
- Observability with Prometheus + Grafana
- Infrastructure as Code with Terraform (AWS ECS + RDS + CloudFront)
- CI/CD with GitHub Actions path filters

---

## Repository Layout

```
defi-analytics-platform/
├── backend/
│   ├── go.mod                   # single Go module: github.com/pedronauck/defi-analytics-platform/backend
│   ├── shared/
│   │   ├── config/config.go
│   │   ├── db/models.go
│   │   └── logger/logger.go
│   ├── indexer/
│   │   ├── cmd/main.go
│   │   └── internal/
│   │       ├── chain/listener.go
│   │       └── repository/events.go
│   ├── aggregator/
│   │   ├── cmd/main.go
│   │   └── internal/
│   │       ├── protocols/
│   │       │   ├── interface.go
│   │       │   ├── lido.go
│   │       │   ├── rocketpool.go
│   │       │   └── etherfi.go
│   │       ├── cache/ttl.go
│   │       └── repository/yields.go
│   └── tracker/
│       ├── cmd/main.go
│       └── internal/
│           ├── history/fetcher.go
│           ├── sse/handler.go
│           └── repository/wallets.go
├── frontend/
├── infra/
├── observability/
├── specs/
├── scripts/
│   └── migrations/
│       ├── 001_initial_schema.sql
│       └── 002_apy_history.sql
├── docker-compose.yml
└── .github/workflows/
```

---

## Service Boundaries

```
┌─────────────────────────────────────────────────────────────────┐
│                        Ethereum Mainnet                          │
│           WebSocket (wss://eth-mainnet.g.alchemy.com)           │
└────────────────────────┬────────────────────────────────────────┘
                         │ Deposit / Withdraw events
                         ▼
┌────────────────────────────────────┐
│           indexer :8080            │
│  chain/listener.go                 │
│  → worker pool (N goroutines)      │
│  → repository: INSERT ON CONFLICT  │
│  → /metrics (Prometheus)           │
└──────────────┬─────────────────────┘
               │ writes staking_events
               ▼
┌──────────────────────────────────────────────────────────────┐
│                      PostgreSQL :5432                         │
│  tables: staking_events, apy_snapshots, watched_wallets       │
└──────┬──────────────────────────────────┬────────────────────┘
       │ reads staking_events             │ reads apy_snapshots
       ▼                                  ▼
┌─────────────────────┐      ┌────────────────────────────┐
│   tracker :8081     │      │     aggregator :8080        │
│  POST /v1/wallets   │      │  GET /v1/yields/current    │
│  GET  /v1/wallets/  │      │  GET /v1/yields/history    │
│       :addr/stream  │      │  scheduled fetch every 5m  │
│       :addr/position│      │  → Lido, RocketPool, Dune  │
│  SSE streaming      │      │  → TTL cache               │
│  eth_getLogs history│      │  → /metrics                │
└──────────┬──────────┘      └────────────────────────────┘
           │ SSE events
           ▼
┌──────────────────────────────────────────────────────────────┐
│                    frontend :3000 (nginx)                      │
│  /             Dashboard — live event feed + APY chart        │
│  /compare      Yield Comparator — table + charts              │
│  /wallet       Wallet Tracker — MetaMask + SSE stream         │
└──────────────────────────────────────────────────────────────┘

Observability:
  Prometheus :9090  scrapes /metrics from all 3 services + postgres_exporter
  Grafana :3001     dashboards: indexer.json, protocols.json, infrastructure.json
  postgres_exporter :9187
```

---

## Go Module

Single `go.mod` at `backend/go.mod`:

```
module github.com/pedronauck/defi-analytics-platform/backend

go 1.22
```

All three services import shared packages as:
```go
import "github.com/pedronauck/defi-analytics-platform/backend/shared/config"
import "github.com/pedronauck/defi-analytics-platform/backend/shared/db"
import "github.com/pedronauck/defi-analytics-platform/backend/shared/logger"
```

---

## Shared Interfaces (contracts between packages)

### EventRepository (used by indexer)

```go
type EventRepository interface {
    Save(ctx context.Context, event *db.StakingEvent) error
    GetByWallet(ctx context.Context, wallet string, limit int) ([]*db.StakingEvent, error)
    GetRecent(ctx context.Context, limit int) ([]*db.StakingEvent, error)
    CountSince(ctx context.Context, since time.Time) (int64, error)
}
```

### YieldRepository (used by aggregator)

```go
type YieldRepository interface {
    SaveSnapshot(ctx context.Context, snapshot *db.APYSnapshot) error
    GetLatest(ctx context.Context) ([]*db.APYSnapshot, error)
    GetHistory(ctx context.Context, protocol string, days int) ([]*db.APYSnapshot, error)
}
```

### WalletRepository (used by tracker)

```go
type WalletRepository interface {
    Register(ctx context.Context, address string) error
    List(ctx context.Context) ([]string, error)
    Exists(ctx context.Context, address string) (bool, error)
}
```

### ProtocolClient (used by aggregator)

```go
type ProtocolClient interface {
    Name() string
    FetchAPY(ctx context.Context) (float64, error)
}
```

---

## Database Models (`shared/db/models.go`)

```go
type StakingEvent struct {
    ID          int64
    TxHash      string
    BlockNumber uint64
    EventType   string    // "deposit" | "withdraw"
    Wallet      string
    AmountWei   string    // store as string to avoid float precision loss
    AmountETH   float64   // computed column for display
    Timestamp   time.Time
    CreatedAt   time.Time
}

type APYSnapshot struct {
    ID        int64
    Protocol  string    // "etherfi" | "lido" | "rocketpool"
    APY       float64
    FetchedAt time.Time
}

type WatchedWallet struct {
    ID              int64
    Address         string
    RegisteredAt    time.Time
    LastSyncedBlock uint64
}
```

---

## API Contracts

### aggregator — GET /v1/yields/current

```json
{
  "data": [
    { "protocol": "etherfi",    "apy": 4.32, "fetched_at": "2025-03-20T10:00:00Z" },
    { "protocol": "lido",       "apy": 3.98, "fetched_at": "2025-03-20T10:00:00Z" },
    { "protocol": "rocketpool", "apy": 3.75, "fetched_at": "2025-03-20T10:00:00Z" }
  ],
  "best": "etherfi"
}
```

### aggregator — GET /v1/yields/history?protocol=etherfi&days=30

```json
{
  "protocol": "etherfi",
  "history": [
    { "apy": 4.32, "fetched_at": "2025-03-20T10:00:00Z" },
    { "apy": 4.28, "fetched_at": "2025-03-19T10:00:00Z" }
  ]
}
```

### tracker — POST /v1/wallets

```json
// Request
{ "address": "0xabc...123" }

// Response 201
{ "address": "0xabc...123", "registered_at": "2025-03-24T10:00:00Z" }
```

### tracker — GET /v1/wallets/:address/position

```json
{
  "address": "0xabc...123",
  "total_deposited_eth": 32.5,
  "total_withdrawn_eth": 2.0,
  "net_position_eth": 30.5,
  "event_count": 12
}
```

### tracker — GET /v1/wallets/:address/stream (SSE)

```
data: {"type":"deposit","wallet":"0xabc...","amount_eth":1.5,"tx_hash":"0x...","block":19500000}

data: {"type":"withdraw","wallet":"0xabc...","amount_eth":0.5,"tx_hash":"0x...","block":19500001}
```

---

## Error Handling Pattern

All services follow this pattern:

```go
// handlers always return structured errors
type APIError struct {
    Code    int    `json:"code"`
    Message string `json:"message"`
}

// wrap errors with context using fmt.Errorf + %w
if err != nil {
    return fmt.Errorf("repository.Save: %w", err)
}

// log at the boundary with zap fields
logger.Error("failed to save event",
    zap.String("tx_hash", event.TxHash),
    zap.Error(err),
)
```

No `panic` in production code. Every error is returned and logged with context.

---

## Context Propagation

- Every HTTP handler creates a child context with timeout: `ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)`
- Every DB call receives this context
- Every outbound HTTP call receives this context
- Worker pool goroutines check `ctx.Done()` in their select loop
- Startup uses `context.Background()` only in `main()` — never passed into libraries

---

## Configuration Pattern (`shared/config/config.go`)

All config from environment variables, validated at startup:

```go
type Config struct {
    EthRPCURL             string
    EtherFiContract       string
    DatabaseURL           string
    DuneAPIKey            string
    IndexerWorkers        int
    AggregatorInterval    time.Duration
    AggregatorCacheTTL    time.Duration
    APIPort               int
    TrackerPort           int
}

func Load() (*Config, error) {
    // validate all required fields
    // return clear error messages like: "ETH_RPC_URL is required"
    // fail fast — os.Exit(1) in main if config fails
}
```

---

## Logging Pattern (`shared/logger/logger.go`)

Structured JSON logs with zap:

```go
logger.Info("event processed",
    zap.String("tx_hash", event.TxHash),
    zap.Uint64("block_number", event.BlockNumber),
    zap.String("wallet", event.Wallet),
    zap.Float64("amount_eth", event.AmountETH),
    zap.Int64("latency_ms", latencyMs),
)
```

Fields used consistently across services:
- `service` — "indexer" | "aggregator" | "tracker"
- `tx_hash` — Ethereum transaction hash
- `block_number` — Ethereum block number
- `wallet` — Ethereum address (lowercase)
- `amount_eth` — ETH amount as float64
- `latency_ms` — operation latency in milliseconds
- `protocol` — DeFi protocol name
- `error` — error message (zap.Error)

---

## Testing Strategy

- **Unit tests**: repository layer using `go-sqlmock`, handlers using `httptest.NewRecorder`
- **Table-driven tests**: protocol clients with httptest.NewServer
- **No mocking of database in integration paths** — sqlmock only for unit tests
- Test files follow Go convention: `foo_test.go` in same package with `_test` suffix
- Minimum coverage targets: repository 80%, handlers 70%, protocol clients 90%

---

## Dockerfile Pattern (all services)

```dockerfile
# Stage 1: build
FROM golang:1.22-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/service ./SERVICE/cmd/main.go

# Stage 2: final
FROM alpine:3.19
RUN apk --no-cache add ca-certificates tzdata
COPY --from=builder /bin/service /service
EXPOSE PORT
ENTRYPOINT ["/service"]
```

Final image must be under 20MB.
