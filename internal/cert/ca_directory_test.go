package cert

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSameCADirectory(t *testing.T) {
	const stored = "https://ca.example.com/directory"
	for name, tt := range map[string]struct {
		a, b string
		same bool
	}{
		"equal":                        {stored, stored, true},
		"host and scheme casing":       {stored, "HTTPS://CA.Example.COM/directory", true},
		"default port":                 {stored, "https://ca.example.com:443/directory", true},
		"empty port":                   {stored, "https://ca.example.com:/directory", true},
		"default port of http":         {"http://ca.example.com/dir", "http://ca.example.com:80/dir", true},
		"no path":                      {"https://ca.example.com", "https://ca.example.com/", true},
		"IPv6 host":                    {"https://[::1]/dir", "https://[::1]:443/dir", true},
		"equal without being a URL":    {"not a url", "not a url", true},
		"trailing slash":               {stored, stored + "/", false},
		"path casing":                  {stored, "https://ca.example.com/Directory", false},
		"encoded path":                 {"https://ca.example.com/a%2Fb", "https://ca.example.com/a/b", false},
		"query":                        {stored, stored + "?tenant=other", false},
		"fragment":                     {stored, stored + "#other", false},
		"other port":                   {stored, "https://ca.example.com:14000/directory", false},
		"http instead of https":        {stored, "http://ca.example.com/directory", false},
		"http on the https port":       {stored, "http://ca.example.com:443/directory", false},
		"subdomain":                    {stored, "https://eu.ca.example.com/directory", false},
		"host in the user info":        {stored, "https://ca.example.com@other.example/directory", false},
		"user info":                    {stored, "https://user@ca.example.com/directory", false},
		"trailing dot":                 {stored, "https://ca.example.com./directory", false},
		"blanks":                       {stored, stored + " ", false},
		"host that folds to the same":  {"https://k.example/dir", "https://\u212A.example/dir", false},
		"no host":                      {stored, "https:///directory", false},
		"opaque":                       {"https:ca.example.com", "https:CA.example.com", false},
		"not a URL":                    {stored, "not a url", false},
		"empty":                        {stored, "", false},
		"both empty, so never certain": {"", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.same, SameCADirectory(tt.a, tt.b))
			assert.Equal(t, tt.same, SameCADirectory(tt.b, tt.a), "in either order")
		})
	}
}
