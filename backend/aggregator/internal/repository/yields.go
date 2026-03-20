package repository

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/db"
)

// YieldRepository defines the persistence interface for APY snapshot data.
type YieldRepository interface {
	SaveSnapshot(ctx context.Context, snapshot *db.APYSnapshot) error
	GetLatest(ctx context.Context) ([]*db.APYSnapshot, error)
	GetHistory(ctx context.Context, protocol string, days int) ([]*db.APYSnapshot, error)
}

// PostgresYieldRepository is the PostgreSQL-backed implementation of YieldRepository.
type PostgresYieldRepository struct {
	db *sqlx.DB
}

// NewPostgresYieldRepository creates a new PostgresYieldRepository backed by the given DB.
func NewPostgresYieldRepository(db *sqlx.DB) *PostgresYieldRepository {
	return &PostgresYieldRepository{db: db}
}

// SaveSnapshot persists a new APY snapshot to the database.
func (r *PostgresYieldRepository) SaveSnapshot(ctx context.Context, snapshot *db.APYSnapshot) error {
	const q = `INSERT INTO apy_snapshots (protocol, apy, fetched_at) VALUES ($1, $2, $3)`
	_, err := r.db.ExecContext(ctx, q, snapshot.Protocol, snapshot.APY, snapshot.FetchedAt)
	if err != nil {
		return fmt.Errorf("repository.SaveSnapshot: %w", err)
	}
	return nil
}

// GetLatest returns the most recent snapshot for each protocol.
func (r *PostgresYieldRepository) GetLatest(ctx context.Context) ([]*db.APYSnapshot, error) {
	const q = `
		SELECT DISTINCT ON (protocol) id, protocol, apy, fetched_at
		FROM apy_snapshots
		ORDER BY protocol, fetched_at DESC`

	rows, err := r.db.QueryxContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("repository.GetLatest: %w", err)
	}
	defer rows.Close()

	var snapshots []*db.APYSnapshot
	for rows.Next() {
		s := &db.APYSnapshot{}
		if err := rows.StructScan(s); err != nil {
			return nil, fmt.Errorf("repository.GetLatest: scan: %w", err)
		}
		snapshots = append(snapshots, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repository.GetLatest: rows: %w", err)
	}
	return snapshots, nil
}

// GetHistory returns APY snapshots for a given protocol over the specified number of days.
func (r *PostgresYieldRepository) GetHistory(ctx context.Context, protocol string, days int) ([]*db.APYSnapshot, error) {
	const q = `
		SELECT id, protocol, apy, fetched_at
		FROM apy_snapshots
		WHERE protocol = $1
		  AND fetched_at >= NOW() - ($2 || ' days')::INTERVAL
		ORDER BY fetched_at ASC`

	rows, err := r.db.QueryxContext(ctx, q, protocol, days)
	if err != nil {
		return nil, fmt.Errorf("repository.GetHistory: %w", err)
	}
	defer rows.Close()

	var snapshots []*db.APYSnapshot
	for rows.Next() {
		s := &db.APYSnapshot{}
		if err := rows.StructScan(s); err != nil {
			return nil, fmt.Errorf("repository.GetHistory: scan: %w", err)
		}
		snapshots = append(snapshots, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("repository.GetHistory: rows: %w", err)
	}
	return snapshots, nil
}
