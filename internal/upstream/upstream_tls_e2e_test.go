package upstream

import (
	"bytes"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/settings"
)

func TestHTTPSProxyPassAvailabilityProbeE2E(t *testing.T) {
	t.Run("raw TCP probe reproduces truncated TLS handshake", func(t *testing.T) {
		server, errorLog, _, _ := newTLSProbeServer()
		socket := socketFromURL(t, server.URL)

		status := AvailabilityTest([]string{socket})[socket]
		select {
		case <-errorLog.written:
		case <-time.After(time.Second):
		}
		server.Close()

		if status == nil || !status.Online {
			t.Fatalf("raw TCP probe status = %+v, want online", status)
		}
		if !strings.Contains(errorLog.String(), "TLS handshake error") || !strings.Contains(errorLog.String(), "EOF") {
			t.Fatalf("raw TCP probe error log = %q, want TLS handshake EOF reproduction", errorLog.String())
		}
	})

	t.Run("HTTPS-aware probe completes TLS without an HTTP request", func(t *testing.T) {
		server, errorLog, requestCount, connections := newTLSProbeServer()
		service := GetUpstreamService()
		service.ClearTargets()
		originalEnabled := settings.UpstreamCheckSettings.Enabled
		settings.UpstreamCheckSettings.Enabled = true
		t.Cleanup(func() {
			settings.UpstreamCheckSettings.Enabled = originalEnabled
			service.ClearTargets()
		})

		config := fmt.Sprintf(`server {
    location / {
        proxy_pass %s;
    }
}`, server.URL)
		if err := scanForProxyTargets("tls-probe-e2e.conf", []byte(config)); err != nil {
			server.Close()
			t.Fatalf("scan proxy targets: %v", err)
		}
		targets := service.GetTargets()
		if len(targets) != 1 {
			server.Close()
			t.Fatalf("parsed targets = %+v, want one HTTPS target", targets)
		}
		if targets[0].Scheme != "https" {
			server.Close()
			t.Fatalf("parsed target scheme = %q, want https", targets[0].Scheme)
		}

		socket := formatSocketAddress(targets[0].Host, targets[0].Port)
		service.PerformAvailabilityTest()
		status := service.GetAvailabilityMap()[socket]
		select {
		case <-connections.closed:
		case <-time.After(time.Second):
			server.Close()
			t.Fatal("HTTPS-aware probe connection did not close cleanly")
		}
		server.Close()

		if status == nil || !status.Online {
			t.Fatalf("HTTPS-aware probe status = %+v, want online", status)
		}
		if got := requestCount.Load(); got != 0 {
			t.Fatalf("HTTPS-aware probe sent %d HTTP requests, want zero", got)
		}
		if got := errorLog.String(); strings.Contains(got, "TLS handshake error") {
			t.Fatalf("HTTPS-aware probe emitted server TLS error: %q", got)
		}
	})
}

func TestNamedHTTPSUpstreamPreservesProbeScheme(t *testing.T) {
	config := `upstream secure_backend {
    server 127.0.0.1:9000;
}
server {
    location / {
        proxy_pass https://secure_backend;
    }
}`

	result := ParseProxyTargetsAndUpstreamsFromRawContent(config)
	if len(result.ProxyTargets) != 1 {
		t.Fatalf("proxy targets = %+v, want one upstream server", result.ProxyTargets)
	}
	if got := result.ProxyTargets[0].Scheme; got != "https" {
		t.Fatalf("proxy target scheme = %q, want https", got)
	}
	if got := result.Upstreams["secure_backend"][0].Scheme; got != "https" {
		t.Fatalf("upstream definition scheme = %q, want https", got)
	}
}

func TestNamedUpstreamKeepsProbeSchemeWithVariables(t *testing.T) {
	tests := []struct {
		name string
		pass string
		want string
	}{
		{name: "variable right after the name", pass: "proxy_pass https://secure_backend$request_uri", want: "https"},
		{name: "variable in the path", pass: "proxy_pass https://secure_backend/api/$1", want: "https"},
		{name: "name in another case", pass: "proxy_pass https://Secure_Backend$request_uri", want: "https"},
		{name: "grpcs", pass: "grpc_pass grpcs://secure_backend$request_uri", want: "grpcs"},
		{name: "plain http", pass: "proxy_pass http://secure_backend$request_uri", want: "http"},
		{name: "braces around the variable", pass: "proxy_pass https://secure_backend${request_uri}", want: "https"},
		{name: "variable that continues the name", pass: "proxy_pass https://secure_backend$suffix", want: ""},
		{name: "variable named like a URI variable", pass: "proxy_pass https://secure_backend$uri_suffix", want: ""},
		{name: "port", pass: "proxy_pass https://secure_backend:8443$request_uri", want: ""},
		{name: "variable as the host", pass: "proxy_pass https://$host$request_uri", want: ""},
		{name: "host of another server", pass: "proxy_pass https://external.example.com$request_uri", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ParseProxyTargetsAndUpstreamsFromRawContent(fmt.Sprintf(`upstream secure_backend {
    server 127.0.0.1:9000;
}
server {
    location / {
        %s;
    }
}`, tt.pass))
			if len(result.ProxyTargets) != 1 {
				t.Fatalf("proxy targets = %+v, want one upstream server", result.ProxyTargets)
			}
			if got := result.ProxyTargets[0].Scheme; got != tt.want {
				t.Errorf("proxy target scheme = %q, want %q", got, tt.want)
			}
			if got := result.Upstreams["secure_backend"][0].Scheme; got != tt.want {
				t.Errorf("upstream definition scheme = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHTTPSProbeFallsBackToTCPWhenTLSHandshakeFails(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	t.Cleanup(func() {
		_ = listener.Close()
	})

	stop := make(chan struct{})
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				select {
				case <-stop:
					return
				default:
					return
				}
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		close(stop)
	})

	host, port, splitErr := net.SplitHostPort(listener.Addr().String())
	if splitErr != nil {
		t.Fatalf("split listener addr: %v", splitErr)
	}

	target := ProxyTarget{Host: host, Port: port, Type: "proxy_pass", Scheme: "https"}
	results := AvailabilityTestTargets([]ProxyTarget{target})
	socket := formatSocketAddress(host, port)
	status := results[socket]

	if status == nil || !status.Online {
		t.Fatalf("status = %+v, want online when TCP socket is reachable", status)
	}
}

type synchronizedLog struct {
	mu      sync.Mutex
	buffer  bytes.Buffer
	written chan struct{}
}

type connectionStateRecorder struct {
	closed chan struct{}
}

func (r *connectionStateRecorder) record(_ net.Conn, state http.ConnState) {
	if state != http.StateClosed {
		return
	}
	select {
	case r.closed <- struct{}{}:
	default:
	}
}

func (l *synchronizedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n, err := l.buffer.Write(p)
	select {
	case l.written <- struct{}{}:
	default:
	}
	return n, err
}

func (l *synchronizedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buffer.String()
}

func newTLSProbeServer() (*httptest.Server, *synchronizedLog, *atomic.Int32, *connectionStateRecorder) {
	return newTLSProbeServerOn(nil)
}

// newTLSProbeServerOn serves on listener, or on a TCP port of its own when it
// is nil.
func newTLSProbeServerOn(listener net.Listener) (*httptest.Server, *synchronizedLog, *atomic.Int32, *connectionStateRecorder) {
	errorLog := &synchronizedLog{written: make(chan struct{}, 1)}
	requestCount := &atomic.Int32{}
	connections := &connectionStateRecorder{closed: make(chan struct{}, 1)}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requestCount.Add(1)
	}))
	server.Config.ErrorLog = log.New(errorLog, "", 0)
	server.Config.ConnState = connections.record
	if listener != nil {
		_ = server.Listener.Close()
		server.Listener = listener
	}
	server.StartTLS()
	return server, errorLog, requestCount, connections
}

func socketFromURL(t *testing.T, rawURL string) string {
	t.Helper()
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	return parsedURL.Host
}
