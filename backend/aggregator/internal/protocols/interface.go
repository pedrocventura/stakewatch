package protocols

import "context"

// ProtocolClient fetches the current APY for a single DeFi protocol.
type ProtocolClient interface {
	// Name returns the protocol identifier: "etherfi", "lido", "rocketpool"
	Name() string
	// FetchAPY returns the current APY as a percentage (e.g., 4.32 means 4.32%).
	FetchAPY(ctx context.Context) (float64, error)
}
