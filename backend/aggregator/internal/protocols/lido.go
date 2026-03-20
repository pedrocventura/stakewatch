package protocols

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

const lidoDefaultBaseURL = "https://eth-api.lido.fi"

// LidoClient fetches APY data from the Lido protocol API.
type LidoClient struct {
	httpClient *http.Client
	baseURL    string
}

// NewLidoClient creates a new LidoClient using the provided HTTP client.
func NewLidoClient(httpClient *http.Client) *LidoClient {
	return &LidoClient{
		httpClient: httpClient,
		baseURL:    lidoDefaultBaseURL,
	}
}

// Name returns the protocol identifier.
func (c *LidoClient) Name() string { return "lido" }

// FetchAPY fetches the current stETH APY from the Lido API.
func (c *LidoClient) FetchAPY(ctx context.Context) (float64, error) {
	url := c.baseURL + "/v1/protocol/steth/apr/last"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, fmt.Errorf("lido: FetchAPY: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("lido: FetchAPY: %w", err)
	}
	defer resp.Body.Close()

	var payload struct {
		Data struct {
			APR float64 `json:"apr"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return 0, fmt.Errorf("lido: FetchAPY: %w", err)
	}

	return payload.Data.APR, nil
}
