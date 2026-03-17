# DeFi Analytics Platform

Real-time Ethereum staking analytics platform. Indexes on-chain events from the Ether.fi protocol, aggregates APY data from multiple DeFi protocols, and provides live wallet tracking via Server-Sent Events.

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                        Ethereum Mainnet                          │
│           WebSocket (wss://eth-mainnet.g.alchemy.com)           │
└────────────────────────┬────────────────────────────────────────┘
                         │ Deposit / Withdraw events
                         ▼
┌────────────────────────────────────┐
│         indexer :8080              │
│  WebSocket listener                │
│  Worker pool (N goroutines)        │
│  Idempotent PostgreSQL writes      │
└──────────────┬─────────────────────┘
               │ writes staking_events
               ▼
┌──────────────────────────────────────────────────────────────┐
│                      PostgreSQL :5432                         │
│  staking_events, apy_snapshots, watched_wallets               │
└──────┬──────────────────────────────────┬────────────────────┘
       │ reads events                      │ reads APY snapshots
       ▼                                   ▼
┌─────────────────────┐      ┌────────────────────────────┐
│   tracker :8081     │      │     aggregator :8082        │
│  Wallet registration│      │  Concurrent APY fetching   │
│  SSE streaming      │      │  TTL cache                 │
│  Position queries   │      │  REST endpoints            │
└──────────┬──────────┘      └────────────────────────────┘
           │ SSE events
           ▼
┌──────────────────────────────────────────────────────────────┐
│                    frontend :3000 (nginx)                      │
│  /          Dashboard — live event feed + APY chart          │
│  /compare   Yield Comparator — table + charts                 │
│  /wallet    Wallet Tracker — MetaMask + SSE stream            │
└──────────────────────────────────────────────────────────────┘

Observability:
  Prometheus :9090   Grafana :3001   postgres_exporter :9187
```

## Stack

| Layer | Technology |
|-------|-----------|
| Backend | Go 1.22, Gin, go-ethereum, sqlx |
| Database | PostgreSQL 16 |
| Frontend | React 18, TypeScript, Vite, TailwindCSS, recharts, ethers.js |
| Infra | AWS ECS Fargate, RDS, S3 + CloudFront, Terraform |
| Observability | Prometheus, Grafana |
| CI/CD | GitHub Actions (path-filtered workflows) |

## Quick Start

### Prerequisites

- Docker + Docker Compose
- An Alchemy (or Infura) Ethereum WebSocket URL

### Run locally

```bash
# 1. Configure environment
cp .env.example .env
# Edit .env — set ETH_RPC_URL at minimum

# 2. Start everything
docker-compose up --build

# 3. Access services
open http://localhost:3000   # Frontend
open http://localhost:3001   # Grafana (admin/admin)
open http://localhost:9090   # Prometheus
```

### Run backend only (development)

```bash
cd backend
go mod download

# Start PostgreSQL
docker-compose up postgres -d

# Apply migrations
psql $DATABASE_URL -f scripts/migrations/001_initial_schema.sql
psql $DATABASE_URL -f scripts/migrations/002_apy_history.sql

# Run services
DATABASE_URL=... ETH_RPC_URL=... go run ./indexer/cmd/main.go
DATABASE_URL=...                  go run ./aggregator/cmd/main.go
DATABASE_URL=... ETH_RPC_URL=...  go run ./tracker/cmd/main.go
```

### Run tests

```bash
cd backend && go test -race ./...
cd frontend && npm ci && npx tsc --noEmit
```

## API Endpoints

### Aggregator `:8082`

```bash
# Current APY for all protocols
curl http://localhost:8082/v1/yields/current

# APY history for last 30 days
curl "http://localhost:8082/v1/yields/history?protocol=etherfi&days=30"

# Health check
curl http://localhost:8082/health

# Prometheus metrics
curl http://localhost:8082/metrics
```

### Tracker `:8081`

```bash
# Register a wallet for tracking
curl -X POST http://localhost:8081/v1/wallets \
  -H "Content-Type: application/json" \
  -d '{"address": "0xd8dA6BF26964aF9D7eEd9e03E53415D37aA96045"}'

# Get wallet position
curl http://localhost:8081/v1/wallets/0xd8dA6BF26964aF9D7eEd9e03E53415D37aA96045/position

# Stream live events via SSE
curl -N http://localhost:8081/v1/wallets/0xd8dA6BF26964aF9D7eEd9e03E53415D37aA96045/stream

# Health check
curl http://localhost:8081/health
```

### Indexer `:8080`

```bash
# Health check
curl http://localhost:8080/health

# Prometheus metrics
curl http://localhost:8080/metrics
```

## Environment Variables

| Variable | Required | Default | Description |
|----------|----------|---------|-------------|
| `ETH_RPC_URL` | Yes | — | Ethereum WebSocket URL |
| `DATABASE_URL` | Yes | — | PostgreSQL connection string |
| `ETHERFI_CONTRACT` | No | `0x308861...` | Ether.fi contract address |
| `DUNE_API_KEY` | No | — | Dune Analytics API key (mock APY used if absent) |
| `INDEXER_WORKERS` | No | `4` | Worker goroutine count |
| `AGGREGATOR_INTERVAL_SECONDS` | No | `300` | APY fetch interval |
| `AGGREGATOR_CACHE_TTL_SECONDS` | No | `60` | In-memory cache TTL |
| `API_PORT` | No | `8080` | HTTP port for indexer + aggregator |
| `TRACKER_PORT` | No | `8081` | HTTP port for tracker |

## Infrastructure (AWS)

Terraform modules in `infra/` provision:
- **VPC** with public/private subnets across 2 AZs
- **ECS Fargate** — indexer (singleton), aggregator (1 task), tracker (auto-scale 2-10)
- **RDS PostgreSQL 16** — Multi-AZ, encrypted, daily backups
- **ALB** — path routing to aggregator and tracker
- **S3 + CloudFront** — React app with 1-year cache for hashed assets
- **Secrets Manager** — ETH_RPC_URL, DATABASE_URL, DUNE_API_KEY

```bash
cd infra/environments/prod
terraform init
terraform plan
terraform apply
```

## Observability

| Service | Port | Purpose |
|---------|------|---------|
| Prometheus | 9090 | Metrics scraping |
| Grafana | 3001 | Dashboards (auto-provisioned) |
| postgres_exporter | 9187 | PostgreSQL metrics |

Dashboards auto-load on startup:
- **Indexer Health** — event throughput, block lag, worker queue, reconnections
- **DeFi Yield Overview** — APY comparison, fetch latency, cache hit rate
- **System Health** — PostgreSQL connections, SSE connections, error rates

## Project Structure

```
├── backend/             Go services (single go.mod)
│   ├── shared/          Config, models, logger
│   ├── indexer/         On-chain event indexer
│   ├── aggregator/      DeFi yield aggregator
│   └── tracker/         Wallet tracker + SSE
├── frontend/            React + TypeScript + Vite
├── infra/               Terraform (AWS)
├── observability/       Prometheus + Grafana configs
├── scripts/migrations/  PostgreSQL schema
├── specs/               Architecture decision records
└── docker-compose.yml   Local development environment
```
