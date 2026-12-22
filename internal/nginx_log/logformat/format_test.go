package logformat

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const combined = `203.0.113.7 - bob [22/Dec/2026:10:00:00 +0000] "GET /a?upstream_addr=\x22evil:1\x22 HTTP/1.1" 200 512 "-" "curl/8.4.0"`

func TestOfferedFormat(t *testing.T) {
	cases := map[string]struct {
		tail string
		want Upstream
		ok   bool
	}{
		"one server": {
			` 0.012 upstream_addr="10.0.0.1:80" upstream_status="200" upstream_response_time="0.011" upstream_bytes_received="700"`,
			Upstream{"10.0.0.1:80", "200", "0.011", "700"}, true,
		},
		"retry and internal redirect": {
			` 1.500 upstream_addr="10.0.0.1:80, unix:/run/app.sock : [2001:db8::1]:8080" upstream_status="502, 404 : 200" upstream_response_time="0.001, 0.200 : 1.200" upstream_bytes_received="0, 90 : 700"`,
			Upstream{"10.0.0.1:80, unix:/run/app.sock : [2001:db8::1]:8080", "502, 404 : 200", "0.001, 0.200 : 1.200", "0, 90 : 700"}, true,
		},
		"answered by nginx itself": {
			` 0.000 upstream_addr="-" upstream_status="-" upstream_response_time="-" upstream_bytes_received="-"`,
			Upstream{}, false,
		},
		"a combined line": {"", Upstream{}, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, ok := Extract(ForLog("/var/log/nginx/unknown.log"), combined+tc.tail)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestExistingFormats(t *testing.T) {
	base := `$remote_addr - $remote_user [$time_local] "$request" $status $body_bytes_sent "$http_referer" "$http_user_agent"`
	cases := map[string]struct {
		format, tail string
		want         Upstream
	}{
		"unquoted lists between other values": {
			` $request_time $upstream_addr $upstream_status ${upstream_response_time} $pipe`,
			` 0.300 10.0.0.1:80, 10.0.0.2:80 502, 200 0.001, 0.299 .`,
			Upstream{"10.0.0.1:80, 10.0.0.2:80", "502, 200", "0.001, 0.299", ""},
		},
		"bracketed IPv6 address": {
			` [$upstream_addr] $upstream_response_length`,
			` [[::1]:80] 42`,
			Upstream{"[::1]:80", "", "", "42"},
		},
		"received bytes win over the length": {
			` "$upstream_bytes_received" "$upstream_response_length" "$upstream_addr"`,
			` "500" "42" "a:80"`,
			Upstream{"a:80", "", "", "500"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e, ok := Compile(base + tc.format)
			require.True(t, ok)
			got, ok := e.Extract(combined + tc.tail)
			assert.True(t, ok)
			assert.Equal(t, tc.want, got)

			_, ok = e.Extract(combined)
			assert.False(t, ok, "a line written before the format was changed")
		})
	}
}

func TestCompileRejectsUnusableFormats(t *testing.T) {
	for _, format := range []string{
		`$remote_addr "$request"`,
		`$remote_addr $upstream_addr$upstream_status`,
		`the word upstream_addr without a variable`,
	} {
		_, ok := Compile(format)
		assert.False(t, ok, format)
	}
}

func TestSplit(t *testing.T) {
	assert.Nil(t, Split("-"))
	assert.Nil(t, Split(""))
	assert.Equal(t, []string{"a", "b", "c", "-"}, Split("a, b : c, -"))
}

func TestScanConfigFollowsTheConfiguration(t *testing.T) {
	const log = "/etc/nginx/logs/app.log"
	t.Cleanup(func() {
		ScanConfig("/etc/nginx", "nginx.conf", nil)
		ScanConfig("/etc/nginx", "app.conf", nil)
	})

	ScanConfig("/etc/nginx", "app.conf", []byte(`server {
	# access_log /var/log/commented.log up;
	access_log logs/app.log up buffer=32k;
	access_log /var/log/plain.log;
}`))
	assert.False(t, RecordsUpstream(log), "the format is not known yet")

	ScanConfig("/etc/nginx", "nginx.conf", []byte(`http {
	log_format up escape=default '$remote_addr "$request" ' # comment
		"\"$upstream_addr\"";
}`))
	assert.True(t, RecordsUpstream(log))
	assert.False(t, RecordsUpstream("/var/log/commented.log"))
	assert.False(t, RecordsUpstream("/var/log/plain.log"))
	up, ok := Extract(ForLog(log), `203.0.113.7 "GET / HTTP/1.1" "10.0.0.1:80"`)
	assert.True(t, ok)
	assert.Equal(t, "10.0.0.1:80", up.Addr)

	ScanConfig("/etc/nginx", "nginx.conf", []byte(`http { log_format up escape=json '{"addr":"$upstream_addr"}'; }`))
	assert.False(t, RecordsUpstream(log), "other escaping is not understood")
}

// The directive shown to the user has to define the format that is read.
func TestOfferedDirective(t *testing.T) {
	const log = "/var/log/nginx/offered.log"
	directive := UpstreamFormatDirective()
	parsed := parseConfig("", "http {\n"+directive+"\naccess_log "+log+" "+UpstreamFormatName+";\n}")
	require.NotNil(t, parsed.extractors[UpstreamFormatName])
	assert.Equal(t, offered, parsed.extractors[UpstreamFormatName])
	assert.Equal(t, []string{UpstreamFormatName}, parsed.logs[log])
}
