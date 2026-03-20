package protocols

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

const rocketPoolDefaultBaseURL = "https://api.rocketpool.net"

// RocketPoolClient fetches APY data from the RocketPool protocol API.
type RocketPoolClient struct {
	httpClient *http.Client
	baseURL    string
}

// NewRocketPoolClient creates a new RocketPoolClient using the provided HTTP client.
func NewRocketPoolClient(httpClient *http.Client) *RocketPoolClient {
	return &RocketPoolClient{
		httpClient: httpClient,
		baseURL:    rocketPoolDefaultBaseURL,
	}
}

// Name returns the protocol identifier.
func (c *RocketPoolClient) Name() string { return "rocketpool" }

// FetchAPY fetches the current APY from the RocketPool API.
func (c *RocketPoolClient) FetchAPY(ctx context.Context) (float64, error) {
	url := c.baseURL + "/api/apr"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, fmt.Errorf("rocketpool: FetchAPY: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("rocketpool: FetchAPY: %w", err)
	}
	defer resp.Body.Close()

	// yearlyAPR is returned as a string by the API.
	var payload struct {
		YearlyAPR string `json:"yearlyAPR"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return 0, fmt.Errorf("rocketpool: FetchAPY: %w", err)
	}

	apy, err := strconv.ParseFloat(payload.YearlyAPR, 64)
	if err != nil {
		return 0, fmt.Errorf("rocketpool: FetchAPY: parse yearlyAPR %q: %w", payload.YearlyAPR, err)
	}

	return apy, nil
}
