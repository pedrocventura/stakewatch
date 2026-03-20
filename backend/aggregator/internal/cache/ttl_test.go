package cache

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSet_Get(t *testing.T) {
	hits := 0
	misses := 0
	c := New[string, float64](5*time.Second, func() { hits++ }, func() { misses++ })

	c.Set("lido", 3.98)

	val, ok := c.Get("lido")
	require.True(t, ok)
	assert.Equal(t, 3.98, val)
	assert.Equal(t, 1, hits)
	assert.Equal(t, 0, misses)
}

func TestGet_Expired(t *testing.T) {
	hits := 0
	misses := 0
	c := New[string, float64](10*time.Millisecond, func() { hits++ }, func() { misses++ })

	c.Set("lido", 3.98)

	// Wait for TTL to expire.
	time.Sleep(20 * time.Millisecond)

	val, ok := c.Get("lido")
	assert.False(t, ok)
	assert.Equal(t, 0.0, val)
	assert.Equal(t, 0, hits)
	assert.Equal(t, 1, misses)
}

func TestGet_Miss(t *testing.T) {
	misses := 0
	c := New[string, float64](5*time.Second, nil, func() { misses++ })

	val, ok := c.Get("nonexistent")
	assert.False(t, ok)
	assert.Equal(t, 0.0, val)
	assert.Equal(t, 1, misses)
}

func TestDelete(t *testing.T) {
	c := New[string, float64](5*time.Second, nil, nil)

	c.Set("lido", 3.98)
	c.Delete("lido")

	_, ok := c.Get("lido")
	assert.False(t, ok)
}
