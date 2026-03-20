package protocols

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEtherFi_FetchAPY_NoAPIKey(t *testing.T) {
	// Should return mock APY without making any HTTP call.
	// We use a server that always fails to confirm no request is made.
	requestMade := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestMade = true
		http.Error(w, "should not be called", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := &EtherFiClient{
		httpClient: srv.Client(),
		baseURL:    srv.URL,
		apiKey:     "",
		log:        newNopLogger(),
	}

	apy, err := client.FetchAPY(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 4.50, apy)
	assert.False(t, requestMade, "no HTTP request should be made when API key is empty")
}

func TestEtherFi_FetchAPY_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "test-api-key", r.Header.Get("X-Dune-API-Key"))
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"result":{"rows":[{"apr":4.32}]}}`))
	}))
	defer srv.Close()

	client := &EtherFiClient{
		httpClient: srv.Client(),
		baseURL:    srv.URL,
		apiKey:     "test-api-key",
		log:        newNopLogger(),
	}

	apy, err := client.FetchAPY(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 4.32, apy)
}

func TestEtherFi_FetchAPY_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`not-valid-json`))
	}))
	defer srv.Close()

	client := &EtherFiClient{
		httpClient: srv.Client(),
		baseURL:    srv.URL,
		apiKey:     "test-api-key",
		log:        newNopLogger(),
	}

	_, err := client.FetchAPY(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "etherfi: FetchAPY")
}
