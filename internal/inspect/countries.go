package inspect

import (
	"errors"
	"iter"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/geolite"
	"github.com/oschwald/maxminddb-golang/v2"
)

// Country block errors.
var (
	ErrBadCountry = errors.New("inspect: not a two-letter country code")
	// ErrNoCountryDB refuses a country block while there is no database to
	// turn the country into networks.
	ErrNoCountryDB = errors.New("inspect: country blocks need the GeoLite database, download it first")
)

// NormalizeCountry returns the upper-case ISO 3166-1 alpha-2 code.
func NormalizeCountry(code string) (string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return "", ErrBadCountry
	}
	return code, nil
}

// countryNetwork is one network of a database and the country it is in.
type countryNetwork struct {
	prefix  netip.Prefix
	country string
}

// countryNetworks lists the networks of a database file with their country.
type countryNetworks func(path string) (iter.Seq2[countryNetwork, error], func(), error)

// mmdbNetworks reads the country of every network of a MaxMind database.
func mmdbNetworks(path string) (iter.Seq2[countryNetwork, error], func(), error) {
	reader, err := maxminddb.Open(path)
	if err != nil {
		return nil, nil, err
	}
	seq := func(yield func(countryNetwork, error) bool) {
		for result := range reader.Networks() {
			var iso string
			err := result.DecodePath(&iso, "country", "iso_code")
			if !yield(countryNetwork{prefix: result.Prefix(), country: iso}, err) {
				return
			}
		}
	}
	return seq, func() { _ = reader.Close() }, nil
}

// countryExpander turns countries into the networks a database places in
// them. Walking the database takes seconds, so the networks are kept until
// the file changes.
type countryExpander struct {
	mu       sync.Mutex
	path     func() string
	networks countryNetworks

	file  string
	mtime time.Time
	cache map[string][]netip.Prefix
}

func newCountryExpander() *countryExpander {
	return &countryExpander{path: geolite.GetDBPath, networks: mmdbNetworks}
}

var countries = newCountryExpander()

// Available reports whether there is a database to expand countries with.
func (x *countryExpander) Available() bool {
	_, err := os.Stat(x.path())
	return err == nil
}

// Networks returns the networks of each country, merged into as few prefixes
// as cover the same addresses. A country the database does not know has
// none.
func (x *countryExpander) Networks(codes []string) (map[string][]netip.Prefix, error) {
	file := x.path()
	info, err := os.Stat(file)
	if err != nil {
		return nil, ErrNoCountryDB
	}

	x.mu.Lock()
	defer x.mu.Unlock()
	if file != x.file || !info.ModTime().Equal(x.mtime) {
		x.file, x.mtime, x.cache = file, info.ModTime(), map[string][]netip.Prefix{}
	}

	want := map[string][]netip.Prefix{}
	for _, code := range codes {
		if _, ok := x.cache[code]; !ok {
			want[code] = nil
		}
	}
	if len(want) > 0 {
		seq, done, err := x.networks(file)
		if err != nil {
			return nil, err
		}
		defer done()
		for n, err := range seq {
			if err != nil {
				return nil, err
			}
			if list, ok := want[n.country]; ok {
				want[n.country] = append(list, n.prefix)
			}
		}
		for code, list := range want {
			x.cache[code] = aggregate(list)
		}
	}

	out := make(map[string][]netip.Prefix, len(codes))
	for _, code := range codes {
		out[code] = x.cache[code]
	}
	return out, nil
}

// aggregate merges prefixes into the fewest that cover the same addresses:
// prefixes inside another are dropped and two halves become their parent.
func aggregate(prefixes []netip.Prefix) []netip.Prefix {
	sorted := make([]netip.Prefix, 0, len(prefixes))
	for _, p := range prefixes {
		if p.IsValid() {
			if p.Addr().Is4In6() && p.Bits() >= 96 {
				p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
			}
			sorted = append(sorted, p.Masked())
		}
	}
	slices.SortFunc(sorted, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})

	out := make([]netip.Prefix, 0, len(sorted))
	for _, p := range sorted {
		if n := len(out); n > 0 && out[n-1].Contains(p.Addr()) && out[n-1].Bits() <= p.Bits() {
			continue
		}
		out = append(out, p)
		for len(out) >= 2 {
			a, b := out[len(out)-2], out[len(out)-1]
			if a.Bits() != b.Bits() || a.Bits() == 0 {
				break
			}
			parent := netip.PrefixFrom(a.Addr(), a.Bits()-1).Masked()
			if parent != netip.PrefixFrom(b.Addr(), b.Bits()-1).Masked() {
				break
			}
			out = append(out[:len(out)-2], parent)
		}
	}
	return out
}

// CountryDBAvailable reports whether countries can be blocked.
func CountryDBAvailable() bool { return countries.Available() }
