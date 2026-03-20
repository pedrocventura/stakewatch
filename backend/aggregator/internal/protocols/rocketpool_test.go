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

func TestRocketPool_FetchAPY_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/apr", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"yearlyAPR":"3.75"}`))
	}))
	defer srv.Close()

	client := &RocketPoolClient{
		httpClient: srv.Client(),
		baseURL:    srv.URL,
	}

	apy, err := client.FetchAPY(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 3.75, apy)
}

func TestRocketPool_FetchAPY_InvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`not-valid-json`))
	}))
	defer srv.Close()

	client := &RocketPoolClient{
		httpClient: srv.Client(),
		baseURL:    srv.URL,
	}

	_, err := client.FetchAPY(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "rocketpool: FetchAPY")
}

func TestRocketPool_FetchAPY_InvalidFloat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// yearlyAPR is not a valid float
		w.Write([]byte(`{"yearlyAPR":"not-a-number"}`))
	}))
	defer srv.Close()

	client := &RocketPoolClient{
		httpClient: srv.Client(),
		baseURL:    srv.URL,
	}

	_, err := client.FetchAPY(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "rocketpool: FetchAPY")
}

func TestRocketPool_FetchAPY_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()

	client := &RocketPoolClient{
		httpClient: srv.Client(),
		baseURL:    srv.URL,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := client.FetchAPY(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "rocketpool: FetchAPY")
}
