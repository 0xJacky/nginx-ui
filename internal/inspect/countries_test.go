package inspect

import (
	"context"
	"errors"
	"iter"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/geolite"
	"github.com/0xJacky/Nginx-UI/internal/security/blocklist"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func prefixes(values ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(values))
	for _, v := range values {
		out = append(out, netip.MustParsePrefix(v))
	}
	return out
}

func TestAggregateMergesHalvesAndDropsCovered(t *testing.T) {
	got := aggregate(prefixes(
		"198.51.100.128/25", "198.51.100.0/25", // halves of a /24
		"198.51.101.0/24",                  // with the /24 above, a /23
		"198.51.100.7/32",                  // inside the /24
		"203.0.113.0/24", "203.0.114.0/24", // adjacent but not halves
		"::ffff:192.0.2.0/120",                // mapped
		"2001:db8::/33", "2001:db8:8000::/33", // halves of a /32
	))
	assert.Equal(t, prefixes(
		"192.0.2.0/24",
		"198.51.100.0/23",
		"203.0.113.0/24", "203.0.114.0/24",
		"2001:db8::/32",
	), got)
	assert.Empty(t, aggregate(nil))
}

func TestNormalizeCountry(t *testing.T) {
	code, err := NormalizeCountry(" de ")
	require.NoError(t, err)
	assert.Equal(t, "DE", code)
	for _, bad := range []string{"", "D", "DEU", "1A", "é1"} {
		_, err := NormalizeCountry(bad)
		assert.ErrorIs(t, err, ErrBadCountry, bad)
	}
}

// fakeCountries is an expander over a fixed list of networks. The file only
// has to exist; its modification time decides when the cache is dropped.
func fakeCountries(t *testing.T, networks []countryNetwork) (*countryExpander, *int) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "GeoLite2-City.mmdb")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	walks := 0
	x := &countryExpander{
		path: func() string { return file },
		networks: func(string) (iter.Seq2[countryNetwork, error], func(), error) {
			walks++
			return func(yield func(countryNetwork, error) bool) {
				for _, n := range networks {
					if !yield(n, nil) {
						return
					}
				}
			}, func() {}, nil
		},
	}
	return x, &walks
}

func TestCountryExpanderWalksOnceAndCaches(t *testing.T) {
	x, walks := fakeCountries(t, []countryNetwork{
		{netip.MustParsePrefix("203.0.113.0/25"), "AA"},
		{netip.MustParsePrefix("203.0.113.128/25"), "AA"},
		{netip.MustParsePrefix("198.51.100.0/24"), "BB"},
		{netip.MustParsePrefix("2001:db8::/32"), "AA"},
		{netip.MustParsePrefix("192.0.2.0/24"), ""},
	})
	assert.True(t, x.Available())

	got, err := x.Networks([]string{"AA", "BB", "CC"})
	require.NoError(t, err)
	assert.Equal(t, prefixes("203.0.113.0/24", "2001:db8::/32"), got["AA"])
	assert.Equal(t, prefixes("198.51.100.0/24"), got["BB"])
	assert.Empty(t, got["CC"])
	assert.Equal(t, 1, *walks)

	_, err = x.Networks([]string{"BB", "AA"})
	require.NoError(t, err)
	assert.Equal(t, 1, *walks, "known countries come from the cache")

	// A new file drops the cache.
	require.NoError(t, os.Chtimes(x.path(), time.Now(), time.Now().Add(time.Hour)))
	_, err = x.Networks([]string{"AA"})
	require.NoError(t, err)
	assert.Equal(t, 2, *walks)

	require.NoError(t, os.Remove(x.path()))
	assert.False(t, x.Available())
	_, err = x.Networks([]string{"AA"})
	assert.ErrorIs(t, err, ErrNoCountryDB)
}

func TestResultExpandsCountries(t *testing.T) {
	x, _ := fakeCountries(t, []countryNetwork{
		{netip.MustParsePrefix("203.0.113.0/24"), "AA"},
		{netip.MustParsePrefix("2001:db8::/32"), "AA"},
	})
	result, err := resultOf([]*model.InspectBlock{
		{CIDR: "198.51.100.2"},
		{Country: "AA", Reason: "fraud"},
	}, x, time.Now())
	require.NoError(t, err)
	assert.Equal(t, []blocklist.Entry{
		{CIDR: "198.51.100.2"},
		{CIDR: "203.0.113.0/24", Reason: "country AA: fraud"},
		{CIDR: "2001:db8::/32", Reason: "country AA: fraud"},
	}, result.Entries)

	// Without the database the fetch fails, so the file keeps blocking.
	require.NoError(t, os.Remove(x.path()))
	_, err = resultOf([]*model.InspectBlock{{Country: "AA"}}, x, time.Now())
	assert.ErrorIs(t, err, ErrNoCountryDB)
}

func TestAddCountryBlock(t *testing.T) {
	setupBlocks(t)
	ctx := context.Background()
	now := time.Now()
	previous := countries
	t.Cleanup(func() { countries = previous })

	countries, _ = fakeCountries(t, nil)
	block, err := AddBlock(ctx, BlockRequest{Country: " zz ", Reason: "fraud"}, now)
	require.NoError(t, err)
	assert.Equal(t, "ZZ", block.Country)
	assert.Empty(t, block.CIDR)

	again, err := AddBlock(ctx, BlockRequest{Country: "ZZ", Duration: time.Hour}, now)
	require.NoError(t, err)
	assert.Equal(t, block.ID, again.ID)

	// 8.8.8.8 is in the United States in the embedded country database.
	_, err = AddBlock(ctx, BlockRequest{Country: "US", Requester: "8.8.8.8"}, now)
	assert.ErrorIs(t, err, ErrBlocksSelf)
	_, err = AddBlock(ctx, BlockRequest{Country: "ZZ", CIDR: "198.51.100.2"}, now)
	assert.ErrorIs(t, err, ErrBadNetwork)
	_, err = AddBlock(ctx, BlockRequest{Country: "ZZZ"}, now)
	assert.ErrorIs(t, err, ErrBadCountry)

	require.NoError(t, os.Remove(countries.path()))
	_, err = AddBlock(ctx, BlockRequest{Country: "YY"}, now)
	assert.ErrorIs(t, err, ErrNoCountryDB)
}

// TestRealCountryDatabase expands a country with the GeoLite database when
// one is downloaded, and is skipped otherwise.
func TestRealCountryDatabase(t *testing.T) {
	file := geolite.GetDBPath()
	if _, err := os.Stat(file); err != nil {
		t.Skip("no GeoLite database")
	}
	x := newCountryExpander()
	got, err := x.Networks([]string{"LI"})
	if errors.Is(err, ErrNoCountryDB) {
		t.Skip("no GeoLite database")
	}
	require.NoError(t, err)
	assert.NotEmpty(t, got["LI"])
}
