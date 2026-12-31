package upstream

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// nginx accepts `server unix:/run/php-fpm.sock;` inside an upstream block, and
// the parser keeps that spelling in the socket address it hands to the probe.
// The probe therefore has to reach a listening socket at that path.
func TestAvailabilityTestTargets_UnixSocketUpstream(t *testing.T) {
	// A unix socket path is limited to about 100 bytes, so keep the temporary
	// directory short instead of using t.TempDir, whose name carries the test name.
	dir, err := os.MkdirTemp("", "ngxui")
	if err != nil {
		t.Fatalf("create temp dir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
	})

	socketPath := filepath.Join(dir, "php-fpm.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatalf("listen on unix socket: %v", err)
	}
	t.Cleanup(func() {
		_ = listener.Close()
	})

	content := fmt.Sprintf("upstream php {\n    server unix:%s;\n}\n", socketPath)
	targets := ParseProxyTargetsAndUpstreamsFromRawContent(content).ProxyTargets
	if len(targets) != 1 {
		t.Fatalf("expected 1 target, got %d", len(targets))
	}

	socket := formatSocketAddress(targets[0].Host, targets[0].Port)
	if socket != "unix:"+socketPath {
		t.Fatalf("expected socket address %q, got %q", "unix:"+socketPath, socket)
	}

	status, ok := AvailabilityTestTargets(targets)[socket]
	if !ok {
		t.Fatalf("no status reported for %q", socket)
	}
	if !status.Online {
		t.Errorf("expected %q to be reported online while a listener is bound to it", socket)
	}
}

// A socket behind an https pass is probed with a TLS handshake over the socket.
func TestAvailabilityTestTargets_UnixSocketBehindHTTPS(t *testing.T) {
	dir, err := os.MkdirTemp("", "ngxui")
	if err != nil {
		t.Fatalf("create temp dir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
	})

	for i, pass := range []string{"https://app", "https://app$request_uri"} {
		t.Run(pass, func(t *testing.T) {
			socketPath := filepath.Join(dir, fmt.Sprintf("app%d.sock", i))
			listener, err := net.Listen("unix", socketPath)
			if err != nil {
				t.Fatalf("listen on unix socket: %v", err)
			}
			server, errorLog, _, connections := newTLSProbeServerOn(listener)
			defer server.Close()

			targets := ParseProxyTargetsFromRawContent(fmt.Sprintf(`upstream app {
    server unix:%s;
}
server {
    location / {
        proxy_pass %s;
    }
}`, socketPath, pass))
			if len(targets) != 1 || targets[0].Scheme != "https" {
				t.Fatalf("targets = %+v, want one https upstream server", targets)
			}

			socket := formatSocketAddress(targets[0].Host, targets[0].Port)
			if status := AvailabilityTestTargets(targets)[socket]; status == nil || !status.Online {
				t.Fatalf("status of %q = %+v, want online", socket, status)
			}
			select {
			case <-connections.closed:
			case <-time.After(time.Second):
				t.Fatal("the probe connection did not close cleanly")
			}
			if got := errorLog.String(); got != "" {
				t.Errorf("the probe caused a server TLS error: %q", got)
			}
		})
	}
}

func TestTestUnixSocketLatency_BarePath(t *testing.T) {
	dir, err := os.MkdirTemp("", "ngxui")
	if err != nil {
		t.Fatalf("create temp dir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
	})

	socketPath := filepath.Join(dir, "bare.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatalf("listen on unix socket: %v", err)
	}
	t.Cleanup(func() {
		_ = listener.Close()
	})

	var wg sync.WaitGroup
	wg.Add(1)
	status := &Status{}
	testUnixSocketLatency(&wg, socketPath, status)
	wg.Wait()
	if !status.Online {
		t.Errorf("expected a bare socket path to stay probeable")
	}
}
