package notification

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy"
)

const telegramProxyTestToken = "123456:proxy-test-token"

func sendTelegramThroughProxy(httpProxy string) error {
	message := &ExternalMessage{Notification: &model.Notification{Title: "Alert", Content: "Test"}}
	return message.SendWithConfigContext(context.Background(), "telegram", "en", map[string]string{
		"bot_token":  telegramProxyTestToken,
		"chat_id":    "1",
		"http_proxy": httpProxy,
	})
}

// TestTelegramNotifierClosesProxyConnections sends through a real CONNECT
// proxy that leads every tunnel to a local API server, so nothing reaches
// Telegram. No tunnel may stay open after its message.
func TestTelegramNotifierClosesProxyConnections(t *testing.T) {
	for _, http2 := range []bool{false, true} {
		name := "HTTP/1.1"
		if http2 {
			name = "HTTP/2"
		}
		t.Run(name, func(t *testing.T) {
			var tunnels, open, messages atomic.Int32
			api := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if (r.ProtoMajor == 2) == http2 && r.FormValue("chat_id") == "1" {
					messages.Add(1)
				}
				_, _ = io.WriteString(w, `{"ok":true,"result":{}}`)
			}))
			api.EnableHTTP2 = http2
			api.StartTLS()
			t.Cleanup(api.Close)

			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if user, password, ok := parseProxyAuthorization(r); !ok || user != "user" || password != "p@ss" {
					w.WriteHeader(http.StatusProxyAuthRequired)
					return
				}
				upstream, err := net.Dial("tcp", api.Listener.Addr().String())
				if err != nil {
					return
				}
				defer upstream.Close()
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					return
				}
				defer conn.Close()
				tunnels.Add(1)
				open.Add(1)
				defer open.Add(-1)
				_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\n\r\n")
				go func() { _, _ = io.Copy(conn, upstream) }()
				_, _ = io.Copy(upstream, conn)
			}))
			t.Cleanup(proxy.Close)

			originalFactory := newTelegramHTTPClient
			t.Cleanup(func() { newTelegramHTTPClient = originalFactory })
			roots := x509.NewCertPool()
			roots.AddCert(api.Certificate())
			newTelegramHTTPClient = func(httpProxy string) (*http.Client, error) {
				client, err := originalFactory(httpProxy)
				if err == nil {
					transport := client.Transport.(*http.Transport)
					// The test certificate is issued for example.com.
					transport.TLSClientConfig = &tls.Config{RootCAs: roots, ServerName: "example.com"}
					transport.ForceAttemptHTTP2 = http2
				}
				return client, err
			}

			const sent = 10
			for range sent {
				if err := sendTelegramThroughProxy("http://user:p%40ss@" + proxy.Listener.Addr().String()); err != nil {
					t.Fatal(err)
				}
			}
			if messages.Load() != sent || tunnels.Load() != sent {
				t.Fatalf("messages = %d, tunnels = %d, want %d each", messages.Load(), tunnels.Load(), sent)
			}
			for deadline := time.Now().Add(5 * time.Second); open.Load() != 0; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("%d of %d proxy connections stayed open", open.Load(), sent)
				}
			}
		})
	}
}

func parseProxyAuthorization(r *http.Request) (user, password string, ok bool) {
	return (&http.Request{Header: http.Header{"Authorization": r.Header["Proxy-Authorization"]}}).BasicAuth()
}

func TestTelegramNotifierHidesProxyCredentials(t *testing.T) {
	requireHidden := func(t *testing.T, err error) {
		t.Helper()
		for current := err; current != nil; current = errors.Unwrap(current) {
			for _, secret := range []string{"hunter2", "proxyuser", telegramProxyTestToken} {
				if strings.Contains(current.Error(), secret) {
					t.Fatalf("error leaked %q: %v", secret, current)
				}
			}
		}
	}

	for name, httpProxy := range map[string]string{
		"space in the host":          "http://proxyuser:hunter2@bad host:1",
		"invalid port":               "http://proxyuser:hunter2@proxy.example:port",
		"unescaped slash":            "http://proxyuser:hunter2/x@proxy.example:1",
		"unescaped percent":          "http://proxyuser:%hunter2@proxy.example:1",
		"unescaped hash":             "http://proxyuser:hunter2#x@proxy.example:1",
		"percent after a hash":       "http://proxy.example:1#proxyuser:%zzhunter2",
		"invalid user information":   "http://proxyuser:hunter2 x@proxy.example:1",
		"control character":          "http://proxyuser:hunter2\n@proxy.example:1",
		"missing scheme before host": "://proxyuser:hunter2@proxy.example:1",
		"address without scheme":     "127.0.0.1:1080",
	} {
		t.Run(name, func(t *testing.T) {
			err := sendTelegramThroughProxy(httpProxy)
			if err == nil {
				t.Fatal("expected an error")
			}
			requireHidden(t, err)
			if !strings.Contains(err.Error(), "http_proxy") {
				t.Fatalf("the error does not name the field: %v", err)
			}
			// The web UI shows the message of a cosy error in release mode.
			if cosyErr, ok := errors.AsType[*cosy.Error](err); !ok || cosyErr.Code != 400004 {
				t.Fatalf("error = %#v, want ErrInvalidNotifierField", err)
			}
		})
	}

	t.Run("unreachable proxy", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address := listener.Addr().String()
		_ = listener.Close()
		for _, scheme := range []string{"http", "https", "socks5"} {
			err := sendTelegramThroughProxy(scheme + "://proxyuser:hunter2@" + address)
			if err == nil {
				t.Fatal("expected an error")
			}
			requireHidden(t, err)
		}
	})

	t.Run("no scheme", func(t *testing.T) {
		err := sendTelegramThroughProxy("proxyuser:hunter2@127.0.0.1:1")
		if err == nil {
			t.Fatal("expected an error")
		}
		requireHidden(t, err)
	})
}
