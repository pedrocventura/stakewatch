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
