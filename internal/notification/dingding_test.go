package notification

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const dingdingHost = "oapi.dingtalk.com"

// dingdingRequest is what the fake DingTalk received.
type dingdingRequest struct {
	method, path string
	query        url.Values
	body         string
}

// The library has a client of its own, which only the proxy variables of the
// process can redirect, and these are read once. So the tests run in a process
// of their own, where a local proxy answers in place of DingTalk.
func TestDingding(t *testing.T) {
	command := exec.Command(os.Args[0], "-test.run=^TestDingdingInChildProcess$", "-test.v", "-test.timeout=60s")
	command.Env = append(os.Environ(),
		"NGINX_UI_TEST_DINGDING=1",
		// The system would not trust the certificate of the fake.
		"GODEBUG=x509usefallbackroots=1",
	)
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
	require.Contains(t, string(output), "--- PASS: TestDingdingInChildProcess/")
}

func TestDingdingInChildProcess(t *testing.T) {
	if os.Getenv("NGINX_UI_TEST_DINGDING") == "" {
		t.Skip("started by TestDingding")
	}
	const secret = "SEC" + testQueryKey
	var requests []dingdingRequest
	answer := `{"errcode":0,"errmsg":"ok"}`
	status := http.StatusOK
	startFakeDingding(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		requests = append(requests, dingdingRequest{r.Method, r.URL.Path, r.URL.Query(), string(body)})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	})
	send := func(config map[string]string) error {
		requests = nil
		return SendTestMessageContext(t.Context(), "dingding", "en", config)
	}
	requireMessage := func(t *testing.T) url.Values {
		t.Helper()
		require.Len(t, requests, 1)
		assert.Equal(t, http.MethodPost, requests[0].method)
		assert.Equal(t, "/robot/send", requests[0].path)
		assert.Equal(t, testToken, requests[0].query.Get("access_token"))
		var message struct {
			MsgType string `json:"msgtype"`
			Text    struct {
				Content string `json:"content"`
			} `json:"text"`
		}
		require.NoError(t, json.Unmarshal([]byte(requests[0].body), &message))
		assert.Equal(t, "text", message.MsgType)
		assert.Regexp(t, `^External Notification Test\nThis is a test message sent at .+ from Nginx UI\.$`, message.Text.Content)
		return requests[0].query
	}

	t.Run("without a secret", func(t *testing.T) {
		for _, config := range []map[string]string{
			{"access_token": testToken},
			{"access_token": testToken, "secret": ""},
		} {
			require.NoError(t, send(config))
			query := requireMessage(t)
			assert.False(t, query.Has("sign"))
			assert.False(t, query.Has("timestamp"))
		}
	})

	t.Run("with a secret", func(t *testing.T) {
		require.NoError(t, send(map[string]string{"access_token": testToken, "secret": secret}))
		query := requireMessage(t)
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = io.WriteString(mac, query.Get("timestamp")+"\n"+secret)
		assert.Equal(t, base64.StdEncoding.EncodeToString(mac.Sum(nil)), query.Get("sign"))
	})

	t.Run("errors", func(t *testing.T) {
		for _, config := range []map[string]string{
			{"access_token": testToken},
			{"access_token": testToken, "secret": secret},
		} {
			answer, status = `{"errcode":310000,"errmsg":"keywords not in content, token `+testToken+`"}`, http.StatusOK
			err := send(config)
			requireSafeTestError(t, err, []string{testToken, secret})
			assert.ErrorContains(t, err, "send message: send msg err. err msg: keywords not in content")

			answer, status = "", http.StatusForbidden
			err = send(config)
			requireSafeTestError(t, err, []string{testToken, secret})
			assert.ErrorContains(t, err, "http code: 403")
		}
		assert.EqualError(t, send(map[string]string{"secret": secret}), ErrInvalidNotifierConfig.Error())
		assert.Empty(t, requests)

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		assert.ErrorIs(t, SendTestMessageContext(ctx, "dingding", "en", map[string]string{"access_token": testToken}), context.Canceled)
		assert.Empty(t, requests)
	})
}

// startFakeDingding starts a proxy that answers every request for DingTalk
// itself and refuses all other hosts. Nothing leaves the machine.
func startFakeDingding(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), DNSNames: []string{dingdingHost},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	certificate, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	x509.SetFallbackRoots(roots)
	tlsConfig := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}

	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != net.JoinHostPort(dingdingHost, "443") {
			http.Error(w, "unexpected host "+r.Host, http.StatusBadGateway)
			return
		}
		connection, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer func() { _ = connection.Close() }()
		_, _ = io.WriteString(connection, "HTTP/1.1 200 OK\r\n\r\n")
		secure := tls.Server(connection, tlsConfig)
		request, err := http.ReadRequest(bufio.NewReader(secure))
		if err != nil {
			return
		}
		recorder := httptest.NewRecorder()
		handler(recorder, request)
		response := recorder.Result()
		response.Close = true
		_ = response.Write(secure)
		_ = secure.Close()
	}))
	t.Cleanup(proxy.Close)
	for _, name := range []string{"HTTPS_PROXY", "https_proxy"} {
		t.Setenv(name, proxy.URL)
	}
	for _, name := range []string{"NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	address, err := http.ProxyFromEnvironment(&http.Request{URL: &url.URL{Scheme: "https", Host: dingdingHost}})
	require.NoError(t, err)
	require.Equal(t, proxy.URL, address.String(), "the test must not reach DingTalk")
}
