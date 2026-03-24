package repository

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newMockWalletRepo(t *testing.T) (*PostgresWalletRepository, sqlmock.Sqlmock) {
	t.Helper()
	rawDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { rawDB.Close() })

	sqlxDB := sqlx.NewDb(rawDB, "postgres")
	return NewPostgresWalletRepository(sqlxDB), mock
}

func newMockEventQueryRepo(t *testing.T) (*PostgresEventQueryRepository, sqlmock.Sqlmock) {
	t.Helper()
	rawDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { rawDB.Close() })

	sqlxDB := sqlx.NewDb(rawDB, "postgres")
	return NewPostgresEventQueryRepository(sqlxDB), mock
}

// TestRegister_New verifies that a new wallet is inserted successfully.
func TestRegister_New(t *testing.T) {
	repo, mock := newMockWalletRepo(t)

	addr := "0xdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef"

	mock.ExpectExec(`INSERT INTO watched_wallets`).
		WithArgs(addr).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err := repo.Register(context.Background(), addr)
	assert.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestRegister_Duplicate verifies that inserting a duplicate address returns no error
// (ON CONFLICT DO NOTHING path).
func TestRegister_Duplicate(t *testing.T) {
	repo, mock := newMockWalletRepo(t)

	addr := "0xdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef"

	// First insert — succeeds.
	mock.ExpectExec(`INSERT INTO watched_wallets`).
		WithArgs(addr).
		WillReturnResult(sqlmock.NewResult(1, 1))

	// Second insert — ON CONFLICT DO NOTHING, 0 rows affected, no error.
	mock.ExpectExec(`INSERT INTO watched_wallets`).
		WithArgs(addr).
		WillReturnResult(sqlmock.NewResult(0, 0))

	err := repo.Register(context.Background(), addr)
	assert.NoError(t, err)

	err = repo.Register(context.Background(), addr)
	assert.NoError(t, err)

	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestExists_Found verifies that Exists returns true when the wallet is registered.
func TestExists_Found(t *testing.T) {
	repo, mock := newMockWalletRepo(t)

	addr := "0xdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef"

	mock.ExpectQuery(`SELECT EXISTS`).
		WithArgs(addr).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	exists, err := repo.Exists(context.Background(), addr)
	require.NoError(t, err)
	assert.True(t, exists)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestExists_NotFound verifies that Exists returns false when the wallet is not registered.
func TestExists_NotFound(t *testing.T) {
	repo, mock := newMockWalletRepo(t)

	addr := "0x0000000000000000000000000000000000000000"

	mock.ExpectQuery(`SELECT EXISTS`).
		WithArgs(addr).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))

	exists, err := repo.Exists(context.Background(), addr)
	require.NoError(t, err)
	assert.False(t, exists)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// TestGetPosition_Empty verifies that GetPosition returns all zeros when there are no events.
func TestGetPosition_Empty(t *testing.T) {
	repo, mock := newMockEventQueryRepo(t)

	wallet := "0xdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef"

	mock.ExpectQuery(`SELECT`).
		WithArgs(wallet).
		WillReturnRows(sqlmock.NewRows([]string{"event_count", "total_deposited", "total_withdrawn"}).
			AddRow(int64(0), float64(0), float64(0)))

	pos, err := repo.GetPosition(context.Background(), wallet)
	require.NoError(t, err)
	assert.Equal(t, wallet, pos.Address)
	assert.Equal(t, int64(0), pos.EventCount)
	assert.Equal(t, float64(0), pos.TotalDepositedETH)
	assert.Equal(t, float64(0), pos.TotalWithdrawnETH)
	assert.Equal(t, float64(0), pos.NetPositionETH)
	assert.NoError(t, mock.ExpectationsWereMet())
}
