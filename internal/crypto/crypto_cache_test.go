package crypto

import (
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetCryptoParamsRecoversFromWrongCacheType(t *testing.T) {
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	cache.Set(CacheKey, "unexpected", time.Minute)

	var params *Params
	var err error
	require.NotPanics(t, func() {
		params, err = GetCryptoParams()
	})
	require.NoError(t, err)
	require.NotNil(t, params)
	assert.NotEmpty(t, params.PrivateKey)
	assert.NotEmpty(t, params.PublicKey)
}

func TestDecryptRejectsWrongCacheTypeWithoutPanic(t *testing.T) {
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	cache.Set(CacheKey, "unexpected", time.Minute)

	require.NotPanics(t, func() {
		_, err := Decrypt("unused")
		assert.ErrorIs(t, err, ErrTimeout)
	})
	_, found := cache.Get(CacheKey)
	assert.False(t, found, "an invalid typed entry should be discarded")
}

func TestConcurrentGetCryptoParamsReturnsOneKeyPair(t *testing.T) {
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	const callers = 40
	start := make(chan struct{})
	publicKeys := make(chan string, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			params, err := GetCryptoParams()
			if !assert.NoError(t, err) {
				return
			}
			publicKeys <- params.PublicKey
		}()
	}
	close(start)
	wg.Wait()
	close(publicKeys)

	unique := make(map[string]struct{})
	for key := range publicKeys {
		unique[key] = struct{}{}
	}
	assert.Equal(t, 1, len(unique), "concurrent calls on an empty cache must share one key pair")
}
