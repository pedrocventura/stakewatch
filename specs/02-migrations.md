# Spec 02 — Database Migrations

## What to build

SQL migration files in `scripts/migrations/`. No migration framework — plain SQL files applied in order. The docker-compose postgres service will mount an `initdb` script that applies them on first start.

---

## File: `scripts/migrations/001_initial_schema.sql`

```sql
-- Enable UUID extension (not used yet, but good practice)
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- staking_events: written by indexer, read by tracker
CREATE TABLE staking_events (
    id           BIGSERIAL PRIMARY KEY,
    tx_hash      VARCHAR(66)  NOT NULL,
    block_number BIGINT       NOT NULL,
    event_type   VARCHAR(10)  NOT NULL CHECK (event_type IN ('deposit', 'withdraw')),
    wallet       VARCHAR(42)  NOT NULL,
    amount_wei   VARCHAR(80)  NOT NULL,  -- decimal string, avoids precision loss
    amount_eth   NUMERIC(28, 18) NOT NULL,
    timestamp    TIMESTAMPTZ  NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),

    -- idempotency: same tx_hash + event_type is unique
    CONSTRAINT staking_events_tx_hash_event_type_unique UNIQUE (tx_hash, event_type)
);

-- indexes for common query patterns
CREATE INDEX idx_staking_events_wallet        ON staking_events (wallet);
CREATE INDEX idx_staking_events_block_number  ON staking_events (block_number DESC);
CREATE INDEX idx_staking_events_timestamp     ON staking_events (timestamp DESC);
CREATE INDEX idx_staking_events_event_type    ON staking_events (event_type);

-- watched_wallets: written by tracker POST /v1/wallets
CREATE TABLE watched_wallets (
    id                BIGSERIAL PRIMARY KEY,
    address           VARCHAR(42)  NOT NULL UNIQUE,
    registered_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    last_synced_block BIGINT       NOT NULL DEFAULT 0
);

CREATE INDEX idx_watched_wallets_address ON watched_wallets (address);
```

---

## File: `scripts/migrations/002_apy_history.sql`

```sql
-- apy_snapshots: written by aggregator, read by aggregator REST endpoints
CREATE TABLE apy_snapshots (
    id         BIGSERIAL PRIMARY KEY,
    protocol   VARCHAR(20)     NOT NULL CHECK (protocol IN ('etherfi', 'lido', 'rocketpool')),
    apy        NUMERIC(10, 6)  NOT NULL,
    fetched_at TIMESTAMPTZ     NOT NULL DEFAULT NOW()
);

-- query pattern: latest N per protocol, or all in last N days
CREATE INDEX idx_apy_snapshots_protocol_fetched ON apy_snapshots (protocol, fetched_at DESC);
CREATE INDEX idx_apy_snapshots_fetched_at        ON apy_snapshots (fetched_at DESC);
```

---

## File: `scripts/migrations/000_create_db.sql`

```sql
-- Run before migrations: creates the database if it doesn't exist
-- This is only needed when running without docker-compose
-- docker-compose sets POSTGRES_DB=defi_analytics automatically
SELECT 'CREATE DATABASE defi_analytics'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'defi_analytics');
```

---

## File: `scripts/init.sh`

Bash script that applies migrations in order. Used as the `docker-entrypoint-initdb.d` script:

```bash
#!/bin/bash
set -e

# Apply migrations in order
for f in /docker-entrypoint-initdb.d/migrations/*.sql; do
    echo "Applying $f"
    psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" -f "$f"
done
```

---

## docker-compose postgres service (for reference — will be in spec 04)

The postgres service should mount migrations like this:
```yaml
postgres:
  image: postgres:16-alpine
  environment:
    POSTGRES_USER: postgres
    POSTGRES_PASSWORD: postgres
    POSTGRES_DB: defi_analytics
  volumes:
    - postgres_data:/var/lib/postgresql/data
    - ./scripts/migrations:/docker-entrypoint-initdb.d/migrations
  ports:
    - "5432:5432"
```

Note: `docker-entrypoint-initdb.d` only runs on first start (when volume is empty).

---

## Acceptance Criteria

- [ ] All SQL is valid PostgreSQL 16 syntax
- [ ] `psql -f 001_initial_schema.sql` followed by `-f 002_apy_history.sql` succeeds on a fresh DB
- [ ] UNIQUE constraint on `(tx_hash, event_type)` is present — enables ON CONFLICT in indexer
- [ ] All three tables have appropriate indexes for the query patterns described in specs
- [ ] `amount_wei` stored as VARCHAR to avoid precision loss on large uint256 values
- [ ] All timestamps are TIMESTAMPTZ (timezone-aware)
