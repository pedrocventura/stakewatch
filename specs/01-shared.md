# Spec 01 — Shared Packages

## What to build

Three packages under `backend/shared/`:
1. `config/config.go` — environment variable loading and validation
2. `db/models.go` — shared database structs
3. `logger/logger.go` — zap logger factory

Also create `backend/go.mod` with all required dependencies.

---

## File: `backend/go.mod`

```
module github.com/pedronauck/defi-analytics-platform/backend

go 1.22

require (
    github.com/ethereum/go-ethereum v1.13.14
    github.com/gin-gonic/gin v1.9.1
    github.com/jmoiron/sqlx v1.3.5
    github.com/lib/pq v1.10.9
    github.com/prometheus/client_golang v1.19.0
    github.com/uber-go/zap v1.27.0
    go.uber.org/zap v1.27.0
    golang.org/x/sync v0.6.0
)
```

Run `go mod tidy` after creating this file.

---

## File: `backend/shared/config/config.go`

```go
package config

import (
    "fmt"
    "os"
    "strconv"
    "time"
)

type Config struct {
    EthRPCURL          string
    EtherFiContract    string
    DatabaseURL        string
    DuneAPIKey         string
    IndexerWorkers     int
    AggregatorInterval time.Duration
    AggregatorCacheTTL time.Duration
    APIPort            int
    TrackerPort        int
}

func Load() (*Config, error) {
    // validate and load all environment variables
    // return descriptive errors like: fmt.Errorf("ETH_RPC_URL is required")
    // use defaults where sensible:
    //   INDEXER_WORKERS default: 4
    //   AGGREGATOR_INTERVAL_SECONDS default: 300
    //   AGGREGATOR_CACHE_TTL_SECONDS default: 60
    //   API_PORT default: 8080
    //   TRACKER_PORT default: 8081
    // required (no default): ETH_RPC_URL, DATABASE_URL
    // optional (no default): ETHERFI_CONTRACT, DUNE_API_KEY
}

// helper to read required env var
func requireEnv(key string) (string, error) {
    v := os.Getenv(key)
    if v == "" {
        return "", fmt.Errorf("%s is required", key)
    }
    return v, nil
}

// helper to read int env var with default
func intEnv(key string, defaultVal int) (int, error) {
    v := os.Getenv(key)
    if v == "" {
        return defaultVal, nil
    }
    n, err := strconv.Atoi(v)
    if err != nil {
        return 0, fmt.Errorf("%s must be an integer, got %q", key, v)
    }
    return n, nil
}
```

---

## File: `backend/shared/db/models.go`

```go
package db

import "time"

// StakingEvent represents an on-chain Deposit or Withdraw event from the Ether.fi contract.
type StakingEvent struct {
    ID          int64     `db:"id"`
    TxHash      string    `db:"tx_hash"`
    BlockNumber uint64    `db:"block_number"`
    EventType   string    `db:"event_type"`   // "deposit" | "withdraw"
    Wallet      string    `db:"wallet"`
    AmountWei   string    `db:"amount_wei"`   // stored as text to avoid float precision loss
    AmountETH   float64   `db:"amount_eth"`   // computed: AmountWei / 1e18
    Timestamp   time.Time `db:"timestamp"`    // block timestamp
    CreatedAt   time.Time `db:"created_at"`
}

// APYSnapshot represents a point-in-time APY reading from a DeFi protocol.
type APYSnapshot struct {
    ID        int64     `db:"id"`
    Protocol  string    `db:"protocol"`    // "etherfi" | "lido" | "rocketpool"
    APY       float64   `db:"apy"`
    FetchedAt time.Time `db:"fetched_at"`
}

// WatchedWallet represents a wallet address registered for tracking.
type WatchedWallet struct {
    ID              int64     `db:"id"`
    Address         string    `db:"address"`
    RegisteredAt    time.Time `db:"registered_at"`
    LastSyncedBlock uint64    `db:"last_synced_block"`
}
```

---

## File: `backend/shared/logger/logger.go`

```go
package logger

import (
    "go.uber.org/zap"
    "go.uber.org/zap/zapcore"
)

// New creates a production zap logger with JSON encoding.
// service field is added to every log entry.
// In tests, use NewNop().
func New(service string) (*zap.Logger, error) {
    // use zap.NewProduction() config
    // add "service" field permanently
    // output to stdout
    // level: info in production, debug if LOG_LEVEL=debug
}

// NewNop returns a no-op logger for use in tests.
func NewNop() *zap.Logger {
    return zap.NewNop()
}
```

---

## Acceptance Criteria

- [ ] `go build ./shared/...` passes with no errors
- [ ] `config.Load()` returns error with clear message when ETH_RPC_URL is missing
- [ ] `config.Load()` returns valid config when all required vars are set
- [ ] All struct fields have correct `db:` tags matching the SQL schema in spec 02
- [ ] Logger outputs JSON with `service` field in every line
- [ ] No `panic` anywhere in shared code

## Tests to write

`backend/shared/config/config_test.go`:
- TestLoad_MissingRequired — unset ETH_RPC_URL, expect error containing "ETH_RPC_URL"
- TestLoad_Defaults — only required vars set, verify INDEXER_WORKERS defaults to 4
- TestLoad_AllVars — all vars set, verify all fields parsed correctly
- TestLoad_InvalidPort — API_PORT="abc", expect error containing "API_PORT"
