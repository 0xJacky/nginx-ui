package upstream

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/upstream"
	"github.com/stretchr/testify/require"
)

func TestUpstreamNamesBySocketPicksTheSameUpstreamEveryTime(t *testing.T) {
	definitions := map[string]*upstream.Definition{
		"web": {Servers: []upstream.ProxyTarget{{Host: "10.0.0.1", Port: "80"}, {Host: "::1", Port: "81"}}},
		"api": {Servers: []upstream.ProxyTarget{{Host: "10.0.0.1", Port: "80"}}},
	}
	for range 20 {
		require.Equal(t, map[string]string{"10.0.0.1:80": "api", "[::1]:81": "web"}, upstreamNamesBySocket(definitions))
	}
}
