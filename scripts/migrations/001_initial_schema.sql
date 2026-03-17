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
