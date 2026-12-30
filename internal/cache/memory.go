package cache

import (
	"context"
	"strings"
	"sync"
	"time"
)

type cacheEntry struct {
	data      []byte
	expiresAt time.Time
}

type rateEntry struct {
	count   int
	resetAt time.Time
}

type MemoryCache struct {
	mu    sync.RWMutex
	items map[string]cacheEntry
	rates map[string]rateEntry
}

func NewMemoryCache() *MemoryCache {
	return &MemoryCache{
		items: make(map[string]cacheEntry),
		rates: make(map[string]rateEntry),
	}
}

func (m *MemoryCache) Ping(_ context.Context) error { return nil }
func (m *MemoryCache) Close() error                 { return nil }

func (m *MemoryCache) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.RLock()
	entry, ok := m.items[key]
	m.mu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, ErrCacheMiss
	}
	out := make([]byte, len(entry.data))
	copy(out, entry.data)
	return out, nil
}

func (m *MemoryCache) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(value))
	copy(cp, value)
	m.items[key] = cacheEntry{
		data:      cp,
		expiresAt: time.Now().Add(ttl),
	}
	return nil
}

func (m *MemoryCache) InvalidatePrefix(_ context.Context, prefix string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.items {
		if strings.HasPrefix(k, prefix) {
			delete(m.items, k)
		}
	}
	return nil
}

func (m *MemoryCache) AllowRateLimit(_ context.Context, key string, limit int, window time.Duration) (bool, error) {
	if limit <= 0 {
		return true, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	re, ok := m.rates[key]
	if !ok || now.After(re.resetAt) {
		m.rates[key] = rateEntry{count: 1, resetAt: now.Add(window)}
		return true, nil
	}
	re.count++
	m.rates[key] = re
	return re.count <= limit, nil
}
