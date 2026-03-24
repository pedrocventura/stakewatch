package sse

import (
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/pedronauck/defi-analytics-platform/backend/shared/db"
	"github.com/prometheus/client_golang/prometheus"
)

// Broker manages SSE subscriptions per wallet address.
type Broker struct {
	mu          sync.RWMutex
	subscribers map[string][]chan *db.StakingEvent
	activeConns prometheus.Gauge
	streamed    prometheus.Counter
}

// NewBroker creates a new Broker with the given Prometheus metrics.
func NewBroker(activeConns prometheus.Gauge, streamed prometheus.Counter) *Broker {
	return &Broker{
		subscribers: make(map[string][]chan *db.StakingEvent),
		activeConns: activeConns,
		streamed:    streamed,
	}
}

// Subscribe returns a buffered channel that receives events for the given wallet.
// The caller must call Unsubscribe when done to prevent goroutine and channel leaks.
func (b *Broker) Subscribe(wallet string) chan *db.StakingEvent {
	ch := make(chan *db.StakingEvent, 64)

	b.mu.Lock()
	b.subscribers[wallet] = append(b.subscribers[wallet], ch)
	b.mu.Unlock()

	return ch
}

// Unsubscribe removes a subscription channel and closes it.
func (b *Broker) Unsubscribe(wallet string, ch chan *db.StakingEvent) {
	b.mu.Lock()
	defer b.mu.Unlock()

	subs := b.subscribers[wallet]
	for i, s := range subs {
		if s == ch {
			b.subscribers[wallet] = append(subs[:i], subs[i+1:]...)
			close(ch)
			break
		}
	}

	if len(b.subscribers[wallet]) == 0 {
		delete(b.subscribers, wallet)
	}
}

// Publish sends an event to all subscribers for the given wallet.
// It is non-blocking: if a subscriber's channel buffer is full, the event is dropped
// for that subscriber to avoid blocking other subscribers.
func (b *Broker) Publish(wallet string, event *db.StakingEvent) {
	b.mu.RLock()
	subs := make([]chan *db.StakingEvent, len(b.subscribers[wallet]))
	copy(subs, b.subscribers[wallet])
	b.mu.RUnlock()

	for _, ch := range subs {
		select {
		case ch <- event:
		default:
			// Channel full — drop event for this subscriber.
		}
	}
}

// StreamWallet is a Gin handler for GET /v1/wallets/:address/stream.
// It upgrades the connection to an SSE stream and sends staking events
// for the given wallet address in real-time.
func (b *Broker) StreamWallet(c *gin.Context) {
	address := c.Param("address")

	// Set SSE headers.
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	ch := b.Subscribe(address)
	defer b.Unsubscribe(address, ch)

	b.activeConns.Inc()
	defer b.activeConns.Dec()

	// Send initial connection event.
	c.SSEvent("connected", gin.H{"address": address})
	c.Writer.Flush()

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case event, ok := <-ch:
			if !ok {
				return
			}
			c.SSEvent("event", event)
			c.Writer.Flush()
			b.streamed.Add(1)
		}
	}
}
