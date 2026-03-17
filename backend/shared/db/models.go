package db

import "time"

// StakingEvent represents an on-chain Deposit or Withdraw event from the Ether.fi contract.
type StakingEvent struct {
	ID          int64     `db:"id"`
	TxHash      string    `db:"tx_hash"`
	BlockNumber uint64    `db:"block_number"`
	EventType   string    `db:"event_type"` // "deposit" | "withdraw"
	Wallet      string    `db:"wallet"`
	AmountWei   string    `db:"amount_wei"` // stored as text to avoid float precision loss
	AmountETH   float64   `db:"amount_eth"` // computed: AmountWei / 1e18
	Timestamp   time.Time `db:"timestamp"`  // block timestamp
	CreatedAt   time.Time `db:"created_at"`
}

// APYSnapshot represents a point-in-time APY reading from a DeFi protocol.
type APYSnapshot struct {
	ID        int64     `db:"id"`
	Protocol  string    `db:"protocol"`   // "etherfi" | "lido" | "rocketpool"
	APY       float64   `db:"apy"`
	FetchedAt time.Time `db:"fetched_at"`
}

// WatchedWallet represents a wallet address registered for tracking.
type WatchedWallet struct {
	ID              int64     `db:"id"`
	Address         string    `db:"address"`
	RegisteredAt    time.Time `db:"registered_at"`
	LastSyncedBlock uint64    `db:"last_synced_block"`
}
