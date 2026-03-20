package protocols

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLido_FetchAPY_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/protocol/steth/apr/last", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{"apr":3.98}}`))
	}))
	defer srv.Close()

	client := &LidoClient{
		httpClient: srv.Client(),
		baseURL:    srv.URL,
	}

	apy, err := client.FetchAPY(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 3.98, apy)
}

func TestLido_FetchAPY_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`not-valid-json`))
	}))
	defer srv.Close()

	client := &LidoClient{
		httpClient: srv.Client(),
		baseURL:    srv.URL,
	}

	_, err := client.FetchAPY(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "lido: FetchAPY")
}

func TestLido_FetchAPY_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// simulate a slow server
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()

	client := &LidoClient{
		httpClient: srv.Client(),
		baseURL:    srv.URL,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := client.FetchAPY(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "lido: FetchAPY")
}
