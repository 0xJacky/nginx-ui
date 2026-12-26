package inspect

import (
	"sync"

	"github.com/uozi-tech/cosy/geoip"
)

// countryCacheSize bounds the addresses whose country is remembered.
const countryCacheSize = 50_000

// countryCache looks up the country of client addresses in the country
// database Nginx UI embeds, remembering recent answers: clients come back.
type countryCache struct {
	mu     sync.Mutex
	lookup func(ip string) string
	known  map[string]string
}

func newCountryCache(lookup func(ip string) string) *countryCache {
	if lookup == nil {
		lookup = geoip.ParseIP
	}
	return &countryCache{lookup: lookup, known: map[string]string{}}
}

// Country returns the ISO country code of ip, "" when it is private or not
// in the database.
func (c *countryCache) Country(ip string) string {
	if ip == "" {
		return ""
	}
	c.mu.Lock()
	country, ok := c.known[ip]
	c.mu.Unlock()
	if ok {
		return country
	}
	country = c.lookup(ip)
	c.mu.Lock()
	if len(c.known) >= countryCacheSize {
		clear(c.known)
	}
	c.known[ip] = country
	c.mu.Unlock()
	return country
}
