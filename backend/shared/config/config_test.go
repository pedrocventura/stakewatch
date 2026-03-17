package config_test

import (
	"os"
	"testing"
	"time"

	"github.com/pedronauck/defi-analytics-platform/backend/shared/config"
)

// setEnv sets multiple environment variables and returns a cleanup function that
// restores them to their original values.
func setEnv(t *testing.T, pairs map[string]string) func() {
	t.Helper()
	original := make(map[string]string, len(pairs))
	for k := range pairs {
		original[k] = os.Getenv(k)
		os.Unsetenv(k)
	}
	for k, v := range pairs {
		if v != "" {
			os.Setenv(k, v)
		}
	}
	return func() {
		for k, v := range original {
			if v == "" {
				os.Unsetenv(k)
			} else {
				os.Setenv(k, v)
			}
		}
	}
}

func TestLoad_MissingRequired(t *testing.T) {
	tests := []struct {
		name        string
		env         map[string]string
		wantErrFrag string
	}{
		{
			name:        "missing ETH_RPC_URL",
			env:         map[string]string{"ETH_RPC_URL": "", "DATABASE_URL": "postgres://localhost/test"},
			wantErrFrag: "ETH_RPC_URL",
		},
		{
			name:        "missing DATABASE_URL",
			env:         map[string]string{"ETH_RPC_URL": "wss://eth.example.com", "DATABASE_URL": ""},
			wantErrFrag: "DATABASE_URL",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cleanup := setEnv(t, tc.env)
			defer cleanup()

			_, err := config.Load()
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if got := err.Error(); !containsString(got, tc.wantErrFrag) {
				t.Errorf("error %q does not contain %q", got, tc.wantErrFrag)
			}
		})
	}
}

func TestLoad_Defaults(t *testing.T) {
	env := map[string]string{
		"ETH_RPC_URL":                  "wss://eth.example.com",
		"DATABASE_URL":                 "postgres://localhost/test",
		"INDEXER_WORKERS":              "",
		"AGGREGATOR_INTERVAL_SECONDS":  "",
		"AGGREGATOR_CACHE_TTL_SECONDS": "",
		"API_PORT":                     "",
		"TRACKER_PORT":                 "",
	}
	cleanup := setEnv(t, env)
	defer cleanup()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.IndexerWorkers != 4 {
		t.Errorf("IndexerWorkers: want 4, got %d", cfg.IndexerWorkers)
	}
	if cfg.AggregatorInterval != 300*time.Second {
		t.Errorf("AggregatorInterval: want 300s, got %v", cfg.AggregatorInterval)
	}
	if cfg.AggregatorCacheTTL != 60*time.Second {
		t.Errorf("AggregatorCacheTTL: want 60s, got %v", cfg.AggregatorCacheTTL)
	}
	if cfg.APIPort != 8080 {
		t.Errorf("APIPort: want 8080, got %d", cfg.APIPort)
	}
	if cfg.TrackerPort != 8081 {
		t.Errorf("TrackerPort: want 8081, got %d", cfg.TrackerPort)
	}
}

func TestLoad_AllVars(t *testing.T) {
	env := map[string]string{
		"ETH_RPC_URL":                  "wss://eth.example.com",
		"DATABASE_URL":                 "postgres://user:pass@localhost/defi",
		"ETHERFI_CONTRACT":             "0xabc123",
		"DUNE_API_KEY":                 "secret-dune-key",
		"INDEXER_WORKERS":              "8",
		"AGGREGATOR_INTERVAL_SECONDS":  "600",
		"AGGREGATOR_CACHE_TTL_SECONDS": "120",
		"API_PORT":                     "9090",
		"TRACKER_PORT":                 "9091",
	}
	cleanup := setEnv(t, env)
	defer cleanup()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.EthRPCURL != "wss://eth.example.com" {
		t.Errorf("EthRPCURL: want wss://eth.example.com, got %q", cfg.EthRPCURL)
	}
	if cfg.DatabaseURL != "postgres://user:pass@localhost/defi" {
		t.Errorf("DatabaseURL mismatch")
	}
	if cfg.EtherFiContract != "0xabc123" {
		t.Errorf("EtherFiContract: want 0xabc123, got %q", cfg.EtherFiContract)
	}
	if cfg.DuneAPIKey != "secret-dune-key" {
		t.Errorf("DuneAPIKey: want secret-dune-key, got %q", cfg.DuneAPIKey)
	}
	if cfg.IndexerWorkers != 8 {
		t.Errorf("IndexerWorkers: want 8, got %d", cfg.IndexerWorkers)
	}
	if cfg.AggregatorInterval != 600*time.Second {
		t.Errorf("AggregatorInterval: want 600s, got %v", cfg.AggregatorInterval)
	}
	if cfg.AggregatorCacheTTL != 120*time.Second {
		t.Errorf("AggregatorCacheTTL: want 120s, got %v", cfg.AggregatorCacheTTL)
	}
	if cfg.APIPort != 9090 {
		t.Errorf("APIPort: want 9090, got %d", cfg.APIPort)
	}
	if cfg.TrackerPort != 9091 {
		t.Errorf("TrackerPort: want 9091, got %d", cfg.TrackerPort)
	}
}

func TestLoad_InvalidPort(t *testing.T) {
	tests := []struct {
		name        string
		envKey      string
		wantErrFrag string
	}{
		{
			name:        "invalid API_PORT",
			envKey:      "API_PORT",
			wantErrFrag: "API_PORT",
		},
		{
			name:        "invalid TRACKER_PORT",
			envKey:      "TRACKER_PORT",
			wantErrFrag: "TRACKER_PORT",
		},
		{
			name:        "invalid INDEXER_WORKERS",
			envKey:      "INDEXER_WORKERS",
			wantErrFrag: "INDEXER_WORKERS",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base := map[string]string{
				"ETH_RPC_URL":  "wss://eth.example.com",
				"DATABASE_URL": "postgres://localhost/test",
				tc.envKey:      "abc",
			}
			cleanup := setEnv(t, base)
			defer cleanup()

			_, err := config.Load()
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if got := err.Error(); !containsString(got, tc.wantErrFrag) {
				t.Errorf("error %q does not contain %q", got, tc.wantErrFrag)
			}
		})
	}
}

// containsString reports whether s contains substr.
func containsString(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		func() bool {
			for i := 0; i <= len(s)-len(substr); i++ {
				if s[i:i+len(substr)] == substr {
					return true
				}
			}
			return false
		}())
}
