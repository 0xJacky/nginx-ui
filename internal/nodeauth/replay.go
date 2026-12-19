package nodeauth

import (
	"sync"
	"time"
)

const maxReplayItems = 10000

type replayEntry struct {
	key       string
	expiresAt time.Time
}

type ReplayCache struct {
	mu      sync.Mutex
	entries map[string]time.Time
	order   []replayEntry
	limit   int
}

func NewReplayCache(limit int) *ReplayCache {
	if limit <= 0 {
		limit = maxReplayItems
	}
	return &ReplayCache{entries: make(map[string]time.Time), limit: limit}
}

// Use records key and reports whether it was new. The key stays recorded
// until the given time, which must not be earlier than the moment the request
// it stands for stops being accepted, or the request could be replayed in
// between.
func (cache *ReplayCache) Use(key string, now, until time.Time) bool {
	cache.mu.Lock()
	defer cache.mu.Unlock()

	cache.evict(now)
	if expiresAt, exists := cache.entries[key]; exists && expiresAt.After(now) {
		return false
	}
	if len(cache.entries) >= cache.limit {
		cache.sweep(now)
	}
	if len(cache.entries) >= cache.limit {
		return false
	}

	cache.entries[key] = until
	cache.order = append(cache.order, replayEntry{key: key, expiresAt: until})
	return true
}

// evict drops the expired entries at the head of the queue. Entries expire
// roughly in the order they arrive, so this keeps the cache small at no cost.
func (cache *ReplayCache) evict(now time.Time) {
	for len(cache.order) > 0 {
		entry := cache.order[0]
		if entry.expiresAt.After(now) {
			break
		}
		cache.order = cache.order[1:]
		if current, exists := cache.entries[entry.key]; exists && current.Equal(entry.expiresAt) {
			delete(cache.entries, entry.key)
		}
	}
}

// sweep drops every expired entry. An entry that expires late can hold
// expired ones behind it in the queue, so a full cache is swept before it
// turns a request away.
func (cache *ReplayCache) sweep(now time.Time) {
	kept := cache.order[:0]
	for _, entry := range cache.order {
		current, exists := cache.entries[entry.key]
		if !exists || !current.Equal(entry.expiresAt) {
			continue
		}
		if !entry.expiresAt.After(now) {
			delete(cache.entries, entry.key)
			continue
		}
		kept = append(kept, entry)
	}
	clear(cache.order[len(kept):])
	cache.order = kept
}
