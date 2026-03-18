package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newMockRepo(t *testing.T) (*PostgresEventRepository, sqlmock.Sqlmock) {
	t.Helper()
	rawDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { rawDB.Close() })

	sqlxDB := sqlx.NewDb(rawDB, "postgres")
	return NewPostgresEventRepository(sqlxDB), mock
}

func sampleEvent() *db.StakingEvent {
	return &db.StakingEvent{
		TxHash:      "0xabc123",
		BlockNumber: 19_000_000,
		EventType:   "deposit",
		Wallet:      "0xdeadbeef",
		AmountWei:   "1000000000000000000",
		AmountETH:   1.0,
		Timestamp:   time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC),
	}
}

// TestSave_NewEvent verifies that a new event is inserted successfully.
func TestSave_NewEvent(t *testing.T) {
	repo, mock := newMockRepo(t)

	e := sampleEvent()

	mock.ExpectExec(`INSERT INTO staking_events`).
		WithArgs(e.TxHash, e.BlockNumber, e.EventType, e.Wallet, e.AmountWei, e.AmountETH, e.Timestamp).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err := repo.Save(context.Background(), e)
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestSave_Duplicate verifies that inserting a duplicate (tx_hash, event_type)
// returns nil — the ON CONFLICT DO NOTHING path is idempotent.
func TestSave_Duplicate(t *testing.T) {
	repo, mock := newMockRepo(t)

	e := sampleEvent()

	// First insert — succeeds with 1 row affected.
	mock.ExpectExec(`INSERT INTO staking_events`).
		WithArgs(e.TxHash, e.BlockNumber, e.EventType, e.Wallet, e.AmountWei, e.AmountETH, e.Timestamp).
		WillReturnResult(sqlmock.NewResult(1, 1))

	// Second insert — ON CONFLICT DO NOTHING returns 0 rows affected, no error.
	mock.ExpectExec(`INSERT INTO staking_events`).
		WithArgs(e.TxHash, e.BlockNumber, e.EventType, e.Wallet, e.AmountWei, e.AmountETH, e.Timestamp).
		WillReturnResult(sqlmock.NewResult(0, 0))

	err := repo.Save(context.Background(), e)
	assert.NoError(t, err)

	err = repo.Save(context.Background(), e)
	assert.NoError(t, err)

	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestGetByWallet verifies that events are returned for the correct wallet.
func TestGetByWallet(t *testing.T) {
	repo, mock := newMockRepo(t)

	wallet := "0xdeadbeef"
	now := time.Now().UTC()

	columns := []string{"id", "tx_hash", "block_number", "event_type", "wallet", "amount_wei", "amount_eth", "timestamp", "created_at"}
	rows := sqlmock.NewRows(columns).
		AddRow(1, "0xaaa", uint64(19_000_002), "deposit", wallet, "1000000000000000000", 1.0, now, now).
		AddRow(2, "0xbbb", uint64(19_000_001), "withdraw", wallet, "500000000000000000", 0.5, now, now).
		AddRow(3, "0xccc", uint64(19_000_000), "deposit", wallet, "2000000000000000000", 2.0, now, now)

	mock.ExpectQuery(`SELECT .+ FROM staking_events WHERE wallet`).
		WithArgs(wallet, 10).
		WillReturnRows(rows)

	events, err := repo.GetByWallet(context.Background(), wallet, 10)
	require.NoError(t, err)
	assert.Len(t, events, 3)
	assert.Equal(t, "0xaaa", events[0].TxHash)
	assert.Equal(t, "deposit", events[0].EventType)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestCountSince verifies that the count query uses the correct timestamp filter.
func TestCountSince(t *testing.T) {
	repo, mock := newMockRepo(t)

	since := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM staking_events WHERE timestamp`).
		WithArgs(since).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(42))

	count, err := repo.CountSince(context.Background(), since)
	require.NoError(t, err)
	assert.Equal(t, int64(42), count)
	assert.NoError(t, mock.ExpectationsWereMet())
}
