package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/db"
)

// EventRepository defines the persistence interface for staking events.
type EventRepository interface {
	Save(ctx context.Context, event *db.StakingEvent) error
	GetByWallet(ctx context.Context, wallet string, limit int) ([]*db.StakingEvent, error)
	GetRecent(ctx context.Context, limit int) ([]*db.StakingEvent, error)
	CountSince(ctx context.Context, since time.Time) (int64, error)
}

// PostgresEventRepository implements EventRepository backed by PostgreSQL.
type PostgresEventRepository struct {
	db *sqlx.DB
}

// NewPostgresEventRepository creates a new PostgresEventRepository.
func NewPostgresEventRepository(db *sqlx.DB) *PostgresEventRepository {
	return &PostgresEventRepository{db: db}
}

// Save inserts a staking event. If the same (tx_hash, event_type) already exists,
// the insert is silently ignored (idempotent — returns nil, not an error).
func (r *PostgresEventRepository) Save(ctx context.Context, event *db.StakingEvent) error {
	const query = `
		INSERT INTO staking_events (tx_hash, block_number, event_type, wallet, amount_wei, amount_eth, timestamp)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (tx_hash, event_type) DO NOTHING`

	_, err := r.db.ExecContext(ctx, query,
		event.TxHash,
		event.BlockNumber,
		event.EventType,
		event.Wallet,
		event.AmountWei,
		event.AmountETH,
		event.Timestamp,
	)
	if err != nil {
		return fmt.Errorf("repository.Save: %w", err)
	}
	return nil
}

// GetByWallet returns the most recent events for a wallet, newest first.
func (r *PostgresEventRepository) GetByWallet(ctx context.Context, wallet string, limit int) ([]*db.StakingEvent, error) {
	const query = `
		SELECT id, tx_hash, block_number, event_type, wallet, amount_wei, amount_eth, timestamp, created_at
		FROM staking_events
		WHERE wallet = $1
		ORDER BY block_number DESC
		LIMIT $2`

	rows, err := r.db.QueryxContext(ctx, query, wallet, limit)
	if err != nil {
		return nil, fmt.Errorf("repository.GetByWallet: %w", err)
	}
	defer rows.Close()

	return scanEvents(rows)
}

// GetRecent returns the most recent events across all wallets, newest first.
func (r *PostgresEventRepository) GetRecent(ctx context.Context, limit int) ([]*db.StakingEvent, error) {
	const query = `
		SELECT id, tx_hash, block_number, event_type, wallet, amount_wei, amount_eth, timestamp, created_at
		FROM staking_events
		ORDER BY block_number DESC
		LIMIT $1`

	rows, err := r.db.QueryxContext(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("repository.GetRecent: %w", err)
	}
	defer rows.Close()

	return scanEvents(rows)
}

// CountSince returns the number of events with a timestamp at or after `since`.
func (r *PostgresEventRepository) CountSince(ctx context.Context, since time.Time) (int64, error) {
	const query = `SELECT COUNT(*) FROM staking_events WHERE timestamp >= $1`

	var count int64
	if err := r.db.QueryRowContext(ctx, query, since).Scan(&count); err != nil {
		return 0, fmt.Errorf("repository.CountSince: %w", err)
	}
	return count, nil
}

// scanEvents reads all rows into a slice of StakingEvent pointers.
func scanEvents(rows *sqlx.Rows) ([]*db.StakingEvent, error) {
	var events []*db.StakingEvent
	for rows.Next() {
		var e db.StakingEvent
		if err := rows.StructScan(&e); err != nil {
			return nil, fmt.Errorf("repository.scanEvents: %w", err)
		}
		events = append(events, &e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repository.scanEvents rows: %w", err)
	}
	return events, nil
}
