package history

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/db"
	"github.com/pedronauck/defi-analytics-platform/backend/tracker/internal/repository"
	"github.com/prometheus/client_golang/prometheus"
	"go.uber.org/zap"
)

// contractABI is the minimal ABI for the Ether.fi staking contract,
// covering the Deposited and Withdrawn events.
const contractABI = `[
  {
    "anonymous": false,
    "inputs": [
      {"indexed": true,  "name": "wallet", "type": "address"},
      {"indexed": false, "name": "amount", "type": "uint256"}
    ],
    "name": "Deposited",
    "type": "event"
  },
  {
    "anonymous": false,
    "inputs": [
      {"indexed": true,  "name": "wallet", "type": "address"},
      {"indexed": false, "name": "amount", "type": "uint256"}
    ],
    "name": "Withdrawn",
    "type": "event"
  }
]`

// etherFiLaunchBlock is the approximate Ethereum block number when Ether.fi launched.
// Used as the default starting block when no history has been synced yet.
const etherFiLaunchBlock = uint64(19_000_000)

// EventSaveRepository defines the write side for persisting staking events.
// It is separate from EventQueryRepository to keep concerns distinct.
type EventSaveRepository interface {
	Save(ctx context.Context, event *db.StakingEvent) error
}

// Fetcher fetches historical staking events for a wallet via eth_getLogs.
type Fetcher struct {
	ethClient    *ethclient.Client
	contractAddr common.Address
	walletRepo   repository.WalletRepository
	eventSaveRepo EventSaveRepository
	logger       *zap.Logger
	fetchDuration prometheus.Histogram
}

// New creates a new Fetcher.
func New(
	ethClient *ethclient.Client,
	contractAddr common.Address,
	walletRepo repository.WalletRepository,
	eventSaveRepo EventSaveRepository,
	logger *zap.Logger,
	fetchDuration prometheus.Histogram,
) *Fetcher {
	return &Fetcher{
		ethClient:     ethClient,
		contractAddr:  contractAddr,
		walletRepo:    walletRepo,
		eventSaveRepo: eventSaveRepo,
		logger:        logger,
		fetchDuration: fetchDuration,
	}
}

// FetchHistory queries eth_getLogs for all Deposited/Withdrawn events for the
// given wallet and persists them. It is idempotent — events already saved are
// silently skipped via ON CONFLICT DO NOTHING.
func (f *Fetcher) FetchHistory(ctx context.Context, wallet string) error {
	start := time.Now()
	defer func() {
		f.fetchDuration.Observe(time.Since(start).Seconds())
	}()

	parsedABI, err := abi.JSON(strings.NewReader(contractABI))
	if err != nil {
		return fmt.Errorf("history.FetchHistory: parse ABI: %w", err)
	}

	// Determine the starting block.
	lastBlock, err := f.walletRepo.GetLastSyncedBlock(ctx, wallet)
	if err != nil {
		// Treat as unsynced if the wallet is not yet in the DB.
		lastBlock = 0
	}

	fromBlock := lastBlock
	if fromBlock == 0 {
		fromBlock = etherFiLaunchBlock
	}

	// Get the current head block.
	currentBlock, err := f.ethClient.BlockNumber(ctx)
	if err != nil {
		return fmt.Errorf("history.FetchHistory: get current block: %w", err)
	}

	depositedSig := parsedABI.Events["Deposited"].ID
	withdrawnSig := parsedABI.Events["Withdrawn"].ID

	// Build filter: contract address + event topics + wallet as indexed param.
	query := ethereum.FilterQuery{
		FromBlock: big.NewInt(int64(fromBlock)),
		ToBlock:   nil, // latest
		Addresses: []common.Address{f.contractAddr},
		Topics: [][]common.Hash{
			{depositedSig, withdrawnSig},
			{common.HexToHash(wallet)},
		},
	}

	logs, err := f.ethClient.FilterLogs(ctx, query)
	if err != nil {
		return fmt.Errorf("history.FetchHistory: FilterLogs: %w", err)
	}

	f.logger.Info("fetching wallet history",
		zap.String("wallet", wallet),
		zap.Uint64("from_block", fromBlock),
		zap.Uint64("current_block", currentBlock),
		zap.Int("log_count", len(logs)),
	)

	for _, rawLog := range logs {
		event, err := parseLog(ctx, rawLog, parsedABI, f.ethClient)
		if err != nil {
			f.logger.Error("failed to parse log",
				zap.String("wallet", wallet),
				zap.String("tx_hash", rawLog.TxHash.Hex()),
				zap.Error(err),
			)
			continue
		}

		if err := f.eventSaveRepo.Save(ctx, event); err != nil {
			f.logger.Error("failed to save event",
				zap.String("wallet", wallet),
				zap.String("tx_hash", event.TxHash),
				zap.Error(err),
			)
			continue
		}
	}

	// Update the last synced block to the current head.
	if err := f.walletRepo.UpdateLastSyncedBlock(ctx, wallet, currentBlock); err != nil {
		return fmt.Errorf("history.FetchHistory: UpdateLastSyncedBlock: %w", err)
	}

	f.logger.Info("wallet history fetch complete",
		zap.String("wallet", wallet),
		zap.Uint64("synced_to_block", currentBlock),
		zap.Int("events_fetched", len(logs)),
		zap.Int64("duration_ms", time.Since(start).Milliseconds()),
	)

	return nil
}

// parseLog converts a raw Ethereum log into a StakingEvent.
func parseLog(ctx context.Context, rawLog types.Log, parsedABI abi.ABI, client *ethclient.Client) (*db.StakingEvent, error) {
	if len(rawLog.Topics) < 2 {
		return nil, fmt.Errorf("parseLog: expected at least 2 topics, got %d", len(rawLog.Topics))
	}

	depositedSig := parsedABI.Events["Deposited"].ID
	withdrawnSig := parsedABI.Events["Withdrawn"].ID

	var eventType string
	switch rawLog.Topics[0] {
	case depositedSig:
		eventType = "deposit"
	case withdrawnSig:
		eventType = "withdraw"
	default:
		return nil, fmt.Errorf("parseLog: unknown event signature %s", rawLog.Topics[0].Hex())
	}

	// topics[1] is the indexed `wallet` address.
	wallet := common.HexToAddress(rawLog.Topics[1].Hex()).Hex()

	// Unpack the non-indexed `amount` from Data.
	var amountArg abi.Arguments
	if eventType == "deposit" {
		amountArg = abi.Arguments{parsedABI.Events["Deposited"].Inputs[1]}
	} else {
		amountArg = abi.Arguments{parsedABI.Events["Withdrawn"].Inputs[1]}
	}

	values, err := amountArg.Unpack(rawLog.Data)
	if err != nil {
		return nil, fmt.Errorf("parseLog: unpack amount: %w", err)
	}
	amount, ok := values[0].(*big.Int)
	if !ok {
		return nil, fmt.Errorf("parseLog: amount is not *big.Int")
	}

	amountWei := amount.String()

	// Convert wei to ETH using big.Float for precision.
	eth18 := new(big.Float).SetInt(big.NewInt(1e18))
	amountFloat, _ := new(big.Float).Quo(new(big.Float).SetInt(amount), eth18).Float64()

	// Fetch block timestamp from the chain.
	var blockTime time.Time
	if client != nil {
		header, err := client.HeaderByNumber(ctx, big.NewInt(int64(rawLog.BlockNumber)))
		if err == nil {
			blockTime = time.Unix(int64(header.Time), 0).UTC()
		}
	}
	if blockTime.IsZero() {
		blockTime = time.Now().UTC()
	}

	return &db.StakingEvent{
		TxHash:      rawLog.TxHash.Hex(),
		BlockNumber: rawLog.BlockNumber,
		EventType:   eventType,
		Wallet:      strings.ToLower(wallet),
		AmountWei:   amountWei,
		AmountETH:   amountFloat,
		Timestamp:   blockTime,
	}, nil
}
