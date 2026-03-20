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

func newTestRepo(t *testing.T) (*PostgresYieldRepository, sqlmock.Sqlmock) {
	t.Helper()
	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })

	sqlxDB := sqlx.NewDb(mockDB, "postgres")
	return NewPostgresYieldRepository(sqlxDB), mock
}

func TestSaveSnapshot(t *testing.T) {
	repo, mock := newTestRepo(t)

	now := time.Now().UTC().Truncate(time.Second)
	snapshot := &db.APYSnapshot{
		Protocol:  "lido",
		APY:       3.98,
		FetchedAt: now,
	}

	mock.ExpectExec(`INSERT INTO apy_snapshots`).
		WithArgs("lido", 3.98, now).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err := repo.SaveSnapshot(context.Background(), snapshot)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetLatest(t *testing.T) {
	repo, mock := newTestRepo(t)

	now := time.Now().UTC().Truncate(time.Second)
	rows := sqlmock.NewRows([]string{"id", "protocol", "apy", "fetched_at"}).
		AddRow(1, "etherfi", 4.32, now).
		AddRow(2, "lido", 3.98, now).
		AddRow(3, "rocketpool", 3.75, now)

	mock.ExpectQuery(`SELECT DISTINCT ON \(protocol\)`).
		WillReturnRows(rows)

	snapshots, err := repo.GetLatest(context.Background())
	require.NoError(t, err)
	require.Len(t, snapshots, 3)

	assert.Equal(t, "etherfi", snapshots[0].Protocol)
	assert.Equal(t, 4.32, snapshots[0].APY)
	assert.Equal(t, "lido", snapshots[1].Protocol)
	assert.Equal(t, "rocketpool", snapshots[2].Protocol)

	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGetHistory(t *testing.T) {
	repo, mock := newTestRepo(t)

	now := time.Now().UTC().Truncate(time.Second)
	yesterday := now.Add(-24 * time.Hour)

	rows := sqlmock.NewRows([]string{"id", "protocol", "apy", "fetched_at"}).
		AddRow(1, "etherfi", 4.28, yesterday).
		AddRow(2, "etherfi", 4.32, now)

	mock.ExpectQuery(`SELECT id, protocol, apy, fetched_at`).
		WithArgs("etherfi", 7).
		WillReturnRows(rows)

	snapshots, err := repo.GetHistory(context.Background(), "etherfi", 7)
	require.NoError(t, err)
	require.Len(t, snapshots, 2)

	assert.Equal(t, "etherfi", snapshots[0].Protocol)
	assert.Equal(t, 4.28, snapshots[0].APY)
	assert.Equal(t, 4.32, snapshots[1].APY)

	require.NoError(t, mock.ExpectationsWereMet())
}
