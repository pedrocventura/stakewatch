package protocols

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"go.uber.org/zap"
)

const etherFiDefaultBaseURL = "https://api.dune.com"
const etherFiMockAPY = 4.50

// EtherFiClient fetches APY data from Dune Analytics for the Ether.fi protocol.
type EtherFiClient struct {
	httpClient *http.Client
	baseURL    string
	apiKey     string
	log        *zap.Logger
}

// NewEtherFiClient creates a new EtherFiClient using the provided HTTP client and Dune API key.
// If apiKey is empty, the client will return a mock APY value of 4.50.
func NewEtherFiClient(httpClient *http.Client, apiKey string) *EtherFiClient {
	return &EtherFiClient{
		httpClient: httpClient,
		baseURL:    etherFiDefaultBaseURL,
		apiKey:     apiKey,
		log:        zap.NewNop(),
	}
}

// WithLogger sets a logger on the client (used internally for warning when API key is missing).
func (c *EtherFiClient) WithLogger(log *zap.Logger) *EtherFiClient {
	c.log = log
	return c
}

// Name returns the protocol identifier.
func (c *EtherFiClient) Name() string { return "etherfi" }

// FetchAPY fetches the current APY for Ether.fi from the Dune Analytics API.
// If no API key is configured, it returns a hardcoded mock value of 4.50.
func (c *EtherFiClient) FetchAPY(ctx context.Context) (float64, error) {
	if c.apiKey == "" {
		c.log.Warn("DUNE_API_KEY not set, returning mock APY for etherfi",
			zap.Float64("mock_apy", etherFiMockAPY),
		)
		return etherFiMockAPY, nil
	}

	url := c.baseURL + "/api/v1/query/3326975/results?limit=1"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, fmt.Errorf("etherfi: FetchAPY: %w", err)
	}
	req.Header.Set("X-Dune-API-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("etherfi: FetchAPY: %w", err)
	}
	defer resp.Body.Close()

	var payload struct {
		Result struct {
			Rows []struct {
				APR float64 `json:"apr"`
			} `json:"rows"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return 0, fmt.Errorf("etherfi: FetchAPY: %w", err)
	}

	if len(payload.Result.Rows) == 0 {
		return 0, fmt.Errorf("etherfi: FetchAPY: no rows in response")
	}

	return payload.Result.Rows[0].APR, nil
}
