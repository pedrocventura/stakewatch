package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds all runtime configuration loaded from environment variables.
type Config struct {
	EthRPCURL          string
	EtherFiContract    string
	DatabaseURL        string
	DuneAPIKey         string
	IndexerWorkers     int
	AggregatorInterval time.Duration
	AggregatorCacheTTL time.Duration
	APIPort            int
	TrackerPort        int
}

// Load reads configuration from environment variables, validates required fields,
// and applies defaults for optional fields.
func Load() (*Config, error) {
	ethRPCURL, err := requireEnv("ETH_RPC_URL")
	if err != nil {
		return nil, err
	}

	databaseURL, err := requireEnv("DATABASE_URL")
	if err != nil {
		return nil, err
	}

	indexerWorkers, err := intEnv("INDEXER_WORKERS", 4)
	if err != nil {
		return nil, err
	}

	aggregatorIntervalSecs, err := intEnv("AGGREGATOR_INTERVAL_SECONDS", 300)
	if err != nil {
		return nil, err
	}

	aggregatorCacheTTLSecs, err := intEnv("AGGREGATOR_CACHE_TTL_SECONDS", 60)
	if err != nil {
		return nil, err
	}

	apiPort, err := intEnv("API_PORT", 8080)
	if err != nil {
		return nil, err
	}

	trackerPort, err := intEnv("TRACKER_PORT", 8081)
	if err != nil {
		return nil, err
	}

	return &Config{
		EthRPCURL:          ethRPCURL,
		EtherFiContract:    os.Getenv("ETHERFI_CONTRACT"),
		DatabaseURL:        databaseURL,
		DuneAPIKey:         os.Getenv("DUNE_API_KEY"),
		IndexerWorkers:     indexerWorkers,
		AggregatorInterval: time.Duration(aggregatorIntervalSecs) * time.Second,
		AggregatorCacheTTL: time.Duration(aggregatorCacheTTLSecs) * time.Second,
		APIPort:            apiPort,
		TrackerPort:        trackerPort,
	}, nil
}

// requireEnv returns the value of the named environment variable, or an error
// if it is unset or empty.
func requireEnv(key string) (string, error) {
	v := os.Getenv(key)
	if v == "" {
		return "", fmt.Errorf("%s is required", key)
	}
	return v, nil
}

// intEnv returns the integer value of the named environment variable, or
// defaultVal if it is unset. Returns an error if the value is set but cannot
// be parsed as an integer.
func intEnv(key string, defaultVal int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return defaultVal, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer, got %q", key, v)
	}
	return n, nil
}
