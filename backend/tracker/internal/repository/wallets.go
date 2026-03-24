package repository

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/db"
)

// WalletRepository manages the watched_wallets table.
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

// WalletPosition holds the aggregated staking position for a wallet.
type WalletPosition struct {
	Address           string
	TotalDepositedETH float64
	TotalWithdrawnETH float64
	NetPositionETH    float64
	EventCount        int64
}

// PostgresWalletRepository implements WalletRepository backed by PostgreSQL.
type PostgresWalletRepository struct {
	db *sqlx.DB
}

// NewPostgresWalletRepository creates a new PostgresWalletRepository.
func NewPostgresWalletRepository(db *sqlx.DB) *PostgresWalletRepository {
	return &PostgresWalletRepository{db: db}
}

// Register inserts a wallet address into watched_wallets. If the address already
// exists, the insert is silently ignored (idempotent).
func (r *PostgresWalletRepository) Register(ctx context.Context, address string) error {
	const query = `
		INSERT INTO watched_wallets (address)
		VALUES ($1)
		ON CONFLICT (address) DO NOTHING`

	_, err := r.db.ExecContext(ctx, query, address)
	if err != nil {
		return fmt.Errorf("repository.Register: %w", err)
	}
	return nil
}

// List returns all tracked wallet addresses ordered by registration time descending.
func (r *PostgresWalletRepository) List(ctx context.Context) ([]string, error) {
	const query = `SELECT address FROM watched_wallets ORDER BY registered_at DESC`

	var addresses []string
	if err := r.db.SelectContext(ctx, &addresses, query); err != nil {
		return nil, fmt.Errorf("repository.List: %w", err)
	}
	return addresses, nil
}

// Exists reports whether the given wallet address is registered.
func (r *PostgresWalletRepository) Exists(ctx context.Context, address string) (bool, error) {
	const query = `SELECT EXISTS(SELECT 1 FROM watched_wallets WHERE address = $1)`

	var exists bool
	if err := r.db.QueryRowContext(ctx, query, address).Scan(&exists); err != nil {
		return false, fmt.Errorf("repository.Exists: %w", err)
	}
	return exists, nil
}

// UpdateLastSyncedBlock updates the last_synced_block for a wallet.
func (r *PostgresWalletRepository) UpdateLastSyncedBlock(ctx context.Context, address string, block uint64) error {
	const query = `UPDATE watched_wallets SET last_synced_block = $2 WHERE address = $1`

	_, err := r.db.ExecContext(ctx, query, address, block)
	if err != nil {
		return fmt.Errorf("repository.UpdateLastSyncedBlock: %w", err)
	}
	return nil
}

// GetLastSyncedBlock returns the last_synced_block for a wallet.
func (r *PostgresWalletRepository) GetLastSyncedBlock(ctx context.Context, address string) (uint64, error) {
	const query = `SELECT last_synced_block FROM watched_wallets WHERE address = $1`

	var block uint64
	if err := r.db.QueryRowContext(ctx, query, address).Scan(&block); err != nil {
		return 0, fmt.Errorf("repository.GetLastSyncedBlock: %w", err)
	}
	return block, nil
}

// CountWallets returns the total number of tracked wallets.
func (r *PostgresWalletRepository) CountWallets(ctx context.Context) (int64, error) {
	const query = `SELECT COUNT(*) FROM watched_wallets`

	var count int64
	if err := r.db.QueryRowContext(ctx, query).Scan(&count); err != nil {
		return 0, fmt.Errorf("repository.CountWallets: %w", err)
	}
	return count, nil
}

// PostgresEventQueryRepository implements EventQueryRepository backed by PostgreSQL.
type PostgresEventQueryRepository struct {
	db *sqlx.DB
}

// NewPostgresEventQueryRepository creates a new PostgresEventQueryRepository.
func NewPostgresEventQueryRepository(db *sqlx.DB) *PostgresEventQueryRepository {
	return &PostgresEventQueryRepository{db: db}
}

// GetByWallet returns the most recent events for a wallet, newest first.
func (r *PostgresEventQueryRepository) GetByWallet(ctx context.Context, wallet string, limit int) ([]*db.StakingEvent, error) {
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

// GetNewSince returns events for a wallet with block_number greater than afterBlock, oldest first.
func (r *PostgresEventQueryRepository) GetNewSince(ctx context.Context, wallet string, afterBlock uint64) ([]*db.StakingEvent, error) {
	const query = `
		SELECT id, tx_hash, block_number, event_type, wallet, amount_wei, amount_eth, timestamp, created_at
		FROM staking_events
		WHERE wallet = $1 AND block_number > $2
		ORDER BY block_number ASC`

	rows, err := r.db.QueryxContext(ctx, query, wallet, afterBlock)
	if err != nil {
		return nil, fmt.Errorf("repository.GetNewSince: %w", err)
	}
	defer rows.Close()

	return scanEvents(rows)
}

// GetPosition returns the aggregated staking position for a wallet.
func (r *PostgresEventQueryRepository) GetPosition(ctx context.Context, wallet string) (*WalletPosition, error) {
	const query = `
		SELECT
			COUNT(*) AS event_count,
			COALESCE(SUM(CASE WHEN event_type='deposit'  THEN amount_eth ELSE 0 END), 0) AS total_deposited,
			COALESCE(SUM(CASE WHEN event_type='withdraw' THEN amount_eth ELSE 0 END), 0) AS total_withdrawn
		FROM staking_events
		WHERE wallet = $1`

	var eventCount int64
	var totalDeposited, totalWithdrawn float64

	if err := r.db.QueryRowContext(ctx, query, wallet).Scan(&eventCount, &totalDeposited, &totalWithdrawn); err != nil {
		return nil, fmt.Errorf("repository.GetPosition: %w", err)
	}

	return &WalletPosition{
		Address:           wallet,
		TotalDepositedETH: totalDeposited,
		TotalWithdrawnETH: totalWithdrawn,
		NetPositionETH:    totalDeposited - totalWithdrawn,
		EventCount:        eventCount,
	}, nil
}

// PostgresEventSaveRepository implements the EventSaveRepository interface
// for persisting staking events fetched by the history fetcher.
// It uses the same underlying table (staking_events) and ON CONFLICT logic
// as the indexer's repository.
type PostgresEventSaveRepository struct {
	db *sqlx.DB
}

// NewPostgresEventSaveRepository creates a new PostgresEventSaveRepository.
func NewPostgresEventSaveRepository(db *sqlx.DB) *PostgresEventSaveRepository {
	return &PostgresEventSaveRepository{db: db}
}

// Save inserts a staking event. If the same (tx_hash, event_type) already exists,
// the insert is silently ignored (idempotent).
func (r *PostgresEventSaveRepository) Save(ctx context.Context, event *db.StakingEvent) error {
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
