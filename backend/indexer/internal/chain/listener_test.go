package chain

import (
	"context"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// buildSyntheticLog constructs a types.Log that mimics an on-chain event log
// for the given event name with the provided wallet address and ETH amount in wei.
func buildSyntheticLog(t *testing.T, parsedABI abi.ABI, eventName string, wallet common.Address, amountWei *big.Int) types.Log {
	t.Helper()

	event, ok := parsedABI.Events[eventName]
	require.True(t, ok, "event %q not found in ABI", eventName)

	// Pack the non-indexed `amount` argument into Data.
	amountArg := abi.Arguments{event.Inputs[1]} // index 1 = amount (non-indexed)
	data, err := amountArg.Pack(amountWei)
	require.NoError(t, err)

	// topics[0] = event signature hash, topics[1] = indexed wallet address.
	walletTopic := common.BytesToHash(wallet.Bytes())

	return types.Log{
		Address:     common.HexToAddress("0xContractAddress"),
		Topics:      []common.Hash{event.ID, walletTopic},
		Data:        data,
		BlockNumber: 19_500_000,
		TxHash:      common.HexToHash("0xdeadbeefdeadbeef"),
		BlockHash:   common.HexToHash("0xblockhash"),
		Index:       0,
	}
}

func mustParseABI(t *testing.T) abi.ABI {
	t.Helper()
	parsed, err := abi.JSON(strings.NewReader(contractABI))
	require.NoError(t, err)
	return parsed
}

// TestParseLog_Deposit verifies that a Deposited log is correctly parsed.
func TestParseLog_Deposit(t *testing.T) {
	parsedABI := mustParseABI(t)

	wallet := common.HexToAddress("0xabcdef1234567890abcdef1234567890abcdef12")
	amountWei := new(big.Int).Mul(big.NewInt(2), new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)) // 2 ETH

	rawLog := buildSyntheticLog(t, parsedABI, "Deposited", wallet, amountWei)

	// nil client — parseLog will fall back to time.Now() for block timestamp.
	event, err := parseLog(context.Background(), rawLog, parsedABI, nil)
	require.NoError(t, err)

	assert.Equal(t, "deposit", event.EventType)
	assert.Equal(t, strings.ToLower(wallet.Hex()), event.Wallet)
	assert.Equal(t, "2000000000000000000", event.AmountWei)
	assert.InDelta(t, 2.0, event.AmountETH, 1e-9)
	assert.Equal(t, rawLog.TxHash.Hex(), event.TxHash)
	assert.Equal(t, rawLog.BlockNumber, event.BlockNumber)
	assert.False(t, event.Timestamp.IsZero())
}

// TestParseLog_Withdraw verifies that a Withdrawn log is correctly parsed.
func TestParseLog_Withdraw(t *testing.T) {
	parsedABI := mustParseABI(t)

	wallet := common.HexToAddress("0x1111222233334444555566667777888899990000")
	// 0.5 ETH = 500000000000000000 wei
	amountWei := new(big.Int).Mul(big.NewInt(5), new(big.Int).Exp(big.NewInt(10), big.NewInt(17), nil))

	rawLog := buildSyntheticLog(t, parsedABI, "Withdrawn", wallet, amountWei)

	event, err := parseLog(context.Background(), rawLog, parsedABI, nil)
	require.NoError(t, err)

	assert.Equal(t, "withdraw", event.EventType)
	assert.Equal(t, strings.ToLower(wallet.Hex()), event.Wallet)
	assert.Equal(t, "500000000000000000", event.AmountWei)
	assert.InDelta(t, 0.5, event.AmountETH, 1e-9)
	assert.Equal(t, rawLog.TxHash.Hex(), event.TxHash)
	assert.Equal(t, rawLog.BlockNumber, event.BlockNumber)
	assert.False(t, event.Timestamp.IsZero())
}

// TestBackoff verifies exponential back-off bounds and jitter behaviour.
func TestBackoff(t *testing.T) {
	l := &Listener{}

	// attempt 0 should be close to 1 second (within ±10% jitter → 0.9s–1.1s).
	d0 := l.backoff(0)
	assert.GreaterOrEqual(t, d0, 900*time.Millisecond, "backoff(0) too small")
	assert.LessOrEqual(t, d0, 1100*time.Millisecond, "backoff(0) too large")

	// attempt 5 = 2^5 = 32s — still under 60s cap.
	d5 := l.backoff(5)
	assert.Greater(t, d5, time.Duration(0))
	assert.LessOrEqual(t, d5, 60*time.Second)

	// Large attempt should be capped at 60s (with 10% jitter → at most 66s).
	d100 := l.backoff(100)
	assert.LessOrEqual(t, d100, 66*time.Second, "backoff(100) exceeds 60s+jitter cap")
	assert.GreaterOrEqual(t, d100, 54*time.Second, "backoff(100) below 60s-jitter cap")
}
