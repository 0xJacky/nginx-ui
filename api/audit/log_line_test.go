package audit

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRedactLogLine(t *testing.T) {
	const prefix = `203.0.113.8 - - [23/Dec/2026:10:00:00 +0000] "GET `
	tests := []struct {
		name, line, want string
	}{
		{
			name: "combined format",
			line: prefix + `/api/pty?X-Secure-Session-ID=0f8fad5b-d9cb&token=AbCd_-12&x_node_id=3 HTTP/1.1" 101 12 "-" "Mozilla/5.0"`,
			want: prefix + `/api/pty?X-Secure-Session-ID=[REDACTED]&token=[REDACTED]&x_node_id=3 HTTP/1.1" 101 12 "-" "Mozilla/5.0"`,
		},
		{
			name: "every name nginx ui reads, in any letter case",
			line: `"GET /x?TOKEN=a1&x-secure-session-id=b2&Mfa_Pre_Auth=c3&NODE_SECRET=d4&Install_Secret=e5 HTTP/2.0" 200`,
			want: `"GET /x?TOKEN=[REDACTED]&x-secure-session-id=[REDACTED]&Mfa_Pre_Auth=[REDACTED]&NODE_SECRET=[REDACTED]&Install_Secret=[REDACTED] HTTP/2.0" 200`,
		},
		{
			name: "encoded names and separator",
			line: `"GET /x?%74oken=a1&X%2DSecure%2dSession-ID=b2&t%256Fken=c3 HTTP/1.1" 200`,
			want: `"GET /x?%74oken=[REDACTED]&X%2DSecure%2dSession-ID=[REDACTED]&t%256Fken=[REDACTED] HTTP/1.1" 200`,
		},
		{
			name: "encoded separators inside the value belong to it",
			line: `"GET /x?node_secret=a%26b%20c%22d&page=2 HTTP/1.1" 200`,
			want: `"GET /x?node_secret=[REDACTED]&page=2 HTTP/1.1" 200`,
		},
		{
			name: "referer",
			line: `"GET /a.js HTTP/1.1" 200 5 "https://ui.example.com/api/events?token=s3cret" "curl/8"`,
			want: `"GET /a.js HTTP/1.1" 200 5 "https://ui.example.com/api/events?token=[REDACTED]" "curl/8"`,
		},
		{
			name: "url inside another parameter",
			line: `"GET /login?next=%2Fapi%2Fpty%3Ftoken%3Ds3cret%26x%3D1&lang=en HTTP/1.1" 200`,
			want: `"GET /login?next=%2Fapi%2Fpty%3Ftoken%3D[REDACTED]%26x%3D1&lang=en HTTP/1.1" 200`,
		},
		{
			name: "json log with the request",
			line: `{"uri":"/api/pty?token=s3cret&a=1","status":"101"}`,
			want: `{"uri":"/api/pty?token=[REDACTED]&a=1","status":"101"}`,
		},
		{
			name: "json log with escaped separators",
			line: `{"uri":"\/api\/pty?a=1\u0026token=s3cret\u0026b=2","status":"101"}`,
			want: `{"uri":"\/api\/pty?a=1\u0026token=[REDACTED]","status":"101"}`,
		},
		{
			name: "json members named after the parameter",
			line: `{"token": "s3\"cret", "X-Secure-Session-ID":"id", "status":101}`,
			want: `{"token": "[REDACTED]", "X-Secure-Session-ID":"[REDACTED]", "status":101}`,
		},
		{
			name: "json body in the default escaping",
			line: `"{\x22password\x22:\x22hunter2\x22,\x22name\x22:\x22a\x22}" 200`,
			want: `"{\x22password\x22:\x22[REDACTED]\x22,\x22name\x22:\x22a\x22}" 200`,
		},
		{
			name: "query without the path",
			line: `/api/pty token=s3cret&a=1 101`,
			want: `/api/pty token=[REDACTED]&a=1 101`,
		},
		{
			name: "key value format with quotes",
			line: `status=101 token="s3 cret" bytes=5`,
			want: `status=101 token="[REDACTED]" bytes=5`,
		},
		{
			name: "error log",
			line: `2026/12/23 10:00:00 [error] 7#7: *1 connect() failed, request: "GET /api/pty?token=s3cret HTTP/1.1", upstream: "http://127.0.0.1:9000/api/pty?token=s3cret", host: "ui"`,
			want: `2026/12/23 10:00:00 [error] 7#7: *1 connect() failed, request: "GET /api/pty?token=[REDACTED] HTTP/1.1", upstream: "http://127.0.0.1:9000/api/pty?token=[REDACTED]", host: "ui"`,
		},
		{
			name: "truncated in the value",
			line: `"GET /api/pty?token=s3cr`,
			want: `"GET /api/pty?token=[REDACTED]`,
		},
		{
			name: "parameters in brackets",
			line: `203.0.113.8 [X-Secure-Session-ID=s3cret&token=s3cret] /x -mfa_pre_auth=s3cret`,
			want: `203.0.113.8 [X-Secure-Session-ID=[REDACTED]&token=[REDACTED] /x -mfa_pre_auth=[REDACTED]`,
		},
		{
			name: "login callback with the parameters in brackets",
			line: `/api/oidc_callback [code=c0de&state=st4te] 200`,
			want: `/api/oidc_callback [code=[REDACTED]&state=[REDACTED] 200`,
		},
		{
			name: "parameters right behind the path",
			line: `/api/pty-X-Secure-Session-ID=s3cret 200`,
			want: `/api/pty-X-Secure-Session-ID=[REDACTED] 200`,
		},
		{
			name: "quoted value that starts with a separator",
			line: `password="}s3cret" a=1 token=",s3 cret" uri="/x?token=" b=2`,
			want: `password="[REDACTED]" a=1 token="[REDACTED]" uri="/x?token=" b=2`,
		},
		{
			name: "value with encoded quotes",
			line: `"GET /x?token=%22%22s3cret&password=%22ab%22s3cret HTTP/1.1" 200`,
			want: `"GET /x?token=[REDACTED]&password=[REDACTED] HTTP/1.1" 200`,
		},
		{
			name: "list and object members",
			line: `{"token":["a1","s3]cret"],"secret":{"a":"b","c":["d"]},"n":1}`,
			want: `{"token":[REDACTED],"secret":[REDACTED],"n":1}`,
		},
		{
			name: "login callback with other fields",
			line: `{"uri":"/api/oidc_callback?code=c0de","status_code":302} upstream_state=ok`,
			want: `{"uri":"/api/oidc_callback?code=[REDACTED]","status_code":302} upstream_state=ok`,
		},
		{
			name: "login callback",
			line: `"GET /api/oidc_callback?code=c0de&state=st4te HTTP/1.1" 200`,
			want: `"GET /api/oidc_callback?code=[REDACTED]&state=[REDACTED] HTTP/1.1" 200`,
		},
		{
			name: "bytes that are no text stay",
			line: "\xff\xfe token=s3cret \xff",
			want: "\xff\xfe token=[REDACTED] \xff",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, RedactLogLine(tt.line))
		})
	}
}

func TestRedactLogLineKeepsOtherText(t *testing.T) {
	for _, line := range []string{
		"",
		"%",
		`\`,
		`100%`,
		`"GET /certs?code=404&state=up&page=2&max_tokens=5 HTTP/1.1" 200 5 "-" "Mozilla/5.0 (X11; Linux) x=y"`,
		`"GET /search?q=token HTTP/1.1" 200 "-" "-"`,
		`"GET /x?token= HTTP/1.1" 200`,
		`{"args":"token=","ua":"Mozilla/5.0"}`,
		`{"args":"token="}`,
		`{"status":"200","uri":"/a%20b","time":"10:00:00"}`,
		`2026/12/23 10:00:00 [warn] 7#7: *1 a client request body is buffered`,
	} {
		assert.Equal(t, line, RedactLogLine(line))
	}
}

// Wherever a line is cut, no part of a value may be left without its name.
func TestRedactLogLineAtEveryCut(t *testing.T) {
	const secret = "QWERTYUIOP"
	line := `"GET /api/pty?a=1&%74oken=` + secret + `&x=%2F%3Ftoken%3D` + secret + ` HTTP/1.1" 101 "-" "agent"`
	for cut := range len(line) + 1 {
		redacted := RedactLogLine(line[:cut])
		assert.NotContains(t, redacted, secret[:3], "cut at %d", cut)
	}
}

// The access log of Nginx UI and the view of the Nginx logs share the names.
func TestRedactLogLineCoversRequestLogNames(t *testing.T) {
	for _, name := range credentialQueryParams {
		uri := "/api/events?" + name + "=s3cret"
		assert.NotContains(t, RedactRequestURI(uri), "s3cret", name)
		assert.NotContains(t, RedactLogLine(`"GET `+uri+` HTTP/1.1"`), "s3cret", name)
		assert.NotContains(t, RedactLogLine(`"GET `+strings.ToUpper(uri[:len(uri)-6])+`s3cret HTTP/1.1"`), "s3cret", name)
	}
}

// The work grows with the length of a line, whatever a client puts in it, and
// not with its square: a line eight times as long takes about eight times as
// long, not 64 times. Other work of the machine can spoil a measurement, so one
// good one is enough. It cannot hide the square five times.
func TestRedactLogLineStaysLinear(t *testing.T) {
	const length, factor, limit, attempts = 4 << 10, 8, 32, 5
	measure := func(line string) time.Duration {
		start := time.Now()
		RedactLogLine(line)
		return time.Since(start)
	}
	for _, pattern := range []string{"=", ":", `"`, `":`, "%25", "%3D", `\\`, "a=", "token=&", `"token":`, `"token":[`, `"token":{"`, "[token=", "token= ", " ", "code=", "state=a", `"code":`, `"code":[`, `"state":"`, `"code":" a`, `"state": `, "code=%20", "code=x%20", `state=\x20`, "response=%20", "response=eyJ%20", `"code":"\u0020`, "code=a"} {
		short := strings.Repeat(pattern, length/len(pattern))
		long := strings.Repeat(short, factor)
		var growth []float64
		for range attempts {
			ratio := float64(measure(long)) / float64(max(measure(short), 1))
			growth = append(growth, ratio)
			if ratio < limit {
				break
			}
		}
		assert.Less(t, growth[len(growth)-1], float64(limit), "%q: %v", pattern, growth)
	}
}
