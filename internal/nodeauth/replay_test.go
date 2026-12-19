package nodeauth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestReplayCacheRejectsOverflowWithoutEvictingLiveNonces(t *testing.T) {
	now := time.Unix(2_000_000_000, 0)
	until := now.Add(2 * time.Minute)
	cache := NewReplayCache(2)
	assert.True(t, cache.Use("first", now, until))
	assert.True(t, cache.Use("second", now, until))
	assert.False(t, cache.Use("overflow", now, until))
	assert.False(t, cache.Use("first", now, until), "a live nonce must not become replayable after overflow")
	assert.True(t, cache.Use("after-expiry", until, until.Add(2*time.Minute)))
}

// An entry that expires late sits in front of entries that expire sooner. The
// expired ones behind it must still make room once the cache is full.
func TestReplayCacheReclaimsExpiredEntriesBehindALongLivedOne(t *testing.T) {
	now := time.Unix(2_000_000_000, 0)
	cache := NewReplayCache(2)
	assert.True(t, cache.Use("long", now, now.Add(3*time.Minute)))
	assert.True(t, cache.Use("short", now, now.Add(time.Minute)))

	later := now.Add(2 * time.Minute)
	assert.True(t, cache.Use("next", later, later.Add(time.Minute)), "the expired entry makes room")
	assert.False(t, cache.Use("long", later, later.Add(time.Minute)), "the live entry is kept")
	assert.False(t, cache.Use("overflow", later, later.Add(time.Minute)))
}
