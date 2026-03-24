package sse

import (
	"testing"
	"time"

	"github.com/pedronauck/defi-analytics-platform/backend/shared/db"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestBroker creates a Broker wired to no-op Prometheus metrics for tests.
func newTestBroker() *Broker {
	activeConns := prometheus.NewGauge(prometheus.GaugeOpts{Name: "test_active_conns"})
	streamed := prometheus.NewCounter(prometheus.CounterOpts{Name: "test_streamed"})
	return NewBroker(activeConns, streamed)
}

func sampleEvent(eventType string) *db.StakingEvent {
	return &db.StakingEvent{
		TxHash:      "0xabc123",
		BlockNumber: 19_000_000,
		EventType:   eventType,
		Wallet:      "0xdeadbeef",
		AmountWei:   "1000000000000000000",
		AmountETH:   1.0,
	}
}

// TestBroker_Subscribe_Publish verifies that a subscribed channel receives published events.
func TestBroker_Subscribe_Publish(t *testing.T) {
	broker := newTestBroker()

	wallet := "0xdeadbeef"
	ch := broker.Subscribe(wallet)
	defer broker.Unsubscribe(wallet, ch)

	event := sampleEvent("deposit")
	broker.Publish(wallet, event)

	select {
	case received := <-ch:
		require.NotNil(t, received)
		assert.Equal(t, event.TxHash, received.TxHash)
		assert.Equal(t, event.EventType, received.EventType)
	case <-time.After(100 * time.Millisecond):
		t.Fatal("timed out waiting for event")
	}
}

// TestBroker_Unsubscribe verifies that after unsubscribing, publishing does not block
// and the wallet entry is cleaned up.
func TestBroker_Unsubscribe(t *testing.T) {
	broker := newTestBroker()

	wallet := "0xdeadbeef"
	ch := broker.Subscribe(wallet)
	broker.Unsubscribe(wallet, ch)

	// After unsubscribe, the map entry should be removed.
	broker.mu.RLock()
	_, exists := broker.subscribers[wallet]
	broker.mu.RUnlock()
	assert.False(t, exists, "subscriber entry should be removed after unsubscribe")

	// Publishing to a wallet with no subscribers must not block.
	done := make(chan struct{})
	go func() {
		broker.Publish(wallet, sampleEvent("deposit"))
		close(done)
	}()

	select {
	case <-done:
		// Success — Publish returned without blocking.
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Publish blocked after unsubscribe")
	}
}

// TestBroker_MultipleSubscribers verifies that two subscribers for the same wallet
// both receive the published event.
func TestBroker_MultipleSubscribers(t *testing.T) {
	broker := newTestBroker()

	wallet := "0xdeadbeef"
	ch1 := broker.Subscribe(wallet)
	ch2 := broker.Subscribe(wallet)
	defer broker.Unsubscribe(wallet, ch1)
	defer broker.Unsubscribe(wallet, ch2)

	event := sampleEvent("withdraw")
	broker.Publish(wallet, event)

	for i, ch := range []chan *db.StakingEvent{ch1, ch2} {
		select {
		case received := <-ch:
			require.NotNil(t, received, "subscriber %d should receive event", i+1)
			assert.Equal(t, event.TxHash, received.TxHash)
		case <-time.After(100 * time.Millisecond):
			t.Fatalf("subscriber %d timed out waiting for event", i+1)
		}
	}
}
