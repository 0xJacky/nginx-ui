package notification

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy/logger"
)

// logRecorder keeps the entries of the log.
type logRecorder struct {
	mu      sync.Mutex
	entries []string
}

func (r *logRecorder) Send(_ time.Time, fields [][2]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, fmt.Sprint(fields))
}

func (r *logRecorder) Close(context.Context) error { return nil }

func (r *logRecorder) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.entries...)
}

func recordLog(t *testing.T) *logRecorder {
	t.Helper()
	recorder := &logRecorder{}
	t.Cleanup(logger.RegisterDestination(logger.KindRuntime, recorder))
	return recorder
}

// waitForEntries returns the log once it has the expected number of entries.
func waitForEntries(t *testing.T, recorder *logRecorder, count int) []string {
	t.Helper()
	require.Eventually(t, func() bool { return len(recorder.list()) >= count }, 10*time.Second, 5*time.Millisecond)
	entries := recorder.list()
	require.Len(t, entries, count)
	return entries
}

// registerTestNotifier registers a notifier type for one test only.
func registerTestNotifier(t *testing.T, name string, handler ExternalNotifierHandlerFunc) {
	t.Helper()
	RegisterExternalNotifier(name, handler)
	t.Cleanup(func() {
		externalNotifierRegistryMutex.Lock()
		defer externalNotifierRegistryMutex.Unlock()
		delete(externalNotifierRegistry, name)
	})
}

func testMessage() *ExternalMessage {
	return &ExternalMessage{Notification: &model.Notification{Title: "Title", Content: "Content"}}
}

func testRecord(id uint64, notifierType, description string, config map[string]string) *model.ExternalNotify {
	record := &model.ExternalNotify{Type: notifierType, Description: description, Language: "en", Config: config, Enabled: true}
	record.ID = id
	return record
}

func requireNoSecret(t *testing.T, text string, secrets ...string) {
	t.Helper()
	lower := strings.ToLower(text)
	for _, secret := range secrets {
		quoted := strconv.Quote(secret)
		for _, form := range []string{
			secret,
			quoted[1 : len(quoted)-1],
			url.PathEscape(secret),
			url.QueryEscape(secret),
			html.EscapeString(secret),
			base64.RawStdEncoding.EncodeToString([]byte(secret)),
			base64.RawURLEncoding.EncodeToString([]byte(secret)),
		} {
			require.NotContains(t, lower, strings.ToLower(form))
		}
	}
}

func TestFailedExternalNotificationIsLogged(t *testing.T) {
	const notifierType = "failing-test"
	registerTestNotifier(t, notifierType, func(context.Context, *model.ExternalNotify, *ExternalMessage) error {
		return errors.New("service unavailable")
	})
	recorder := recordLog(t)

	testMessage().send([]*model.ExternalNotify{
		testRecord(7, notifierType, "Ops team", nil),
		testRecord(8, notifierType, "", nil),
	})

	log := strings.Join(waitForEntries(t, recorder, 2), "\n")
	assert.Contains(t, log, `"failing-test" "Ops team" (ID 7) failed: service unavailable`)
	assert.Contains(t, log, `"failing-test" (ID 8) failed: service unavailable`)
}

func TestUnknownExternalNotifierIsLoggedWithItsChannel(t *testing.T) {
	recorder := recordLog(t)
	testMessage().send([]*model.ExternalNotify{testRecord(9, "plugin:removed", "Old plugin", map[string]string{"lang": "no"})})
	assert.Contains(t, waitForEntries(t, recorder, 1)[0], `"plugin:removed" "Old plugin" (ID 9) failed: notifier not found`)
}

func TestOneFailingChannelDoesNotStopTheOthers(t *testing.T) {
	registerTestNotifier(t, "failing-test", func(context.Context, *model.ExternalNotify, *ExternalMessage) error {
		return errors.New("service unavailable")
	})
	registerTestNotifier(t, "panicking-test", func(context.Context, *model.ExternalNotify, *ExternalMessage) error {
		panic("no token")
	})
	delivered := make(chan uint64, 2)
	registerTestNotifier(t, "working-test", func(_ context.Context, n *model.ExternalNotify, _ *ExternalMessage) error {
		delivered <- n.ID
		return nil
	})
	recorder := recordLog(t)

	testMessage().send([]*model.ExternalNotify{
		testRecord(1, "working-test", "", nil),
		testRecord(2, "failing-test", "", nil),
		testRecord(3, "panicking-test", "", nil),
		testRecord(4, "working-test", "", nil),
	})

	ids := []uint64{<-delivered, <-delivered}
	assert.ElementsMatch(t, []uint64{1, 4}, ids)
	log := strings.Join(waitForEntries(t, recorder, 2), "\n")
	assert.Contains(t, log, `"failing-test" (ID 2) failed: service unavailable`)
	assert.Contains(t, log, `"panicking-test" (ID 3) failed: the notifier panicked: no token`)
}

func TestSuccessfulExternalNotificationLogsNothing(t *testing.T) {
	registerTestNotifier(t, "working-test", func(context.Context, *model.ExternalNotify, *ExternalMessage) error {
		return nil
	})
	recorder := recordLog(t)
	testMessage().sendToChannel(context.Background(), testRecord(1, "working-test", "", nil))
	assert.Empty(t, recorder.list())
}

// A message is sent in the background, where a panic of a library would end the
// process.
func TestPanicInTheBackgroundDoesNotEndTheProcess(t *testing.T) {
	replaceNotifier(t, "dingding", func(context.Context, *model.ExternalNotify, *ExternalMessage) error {
		panic("no token")
	})
	recorder := recordLog(t)
	testMessage().send([]*model.ExternalNotify{
		testRecord(5, "dingding", "", map[string]string{"access_token": "ding-access-token"}),
	})
	assert.Contains(t, waitForEntries(t, recorder, 1)[0], `"dingding" (ID 5) failed: the notifier panicked: no token`)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

// describeRequest returns everything a service or a proxy knows of a request.
func describeRequest(request *http.Request) string {
	body, _ := io.ReadAll(request.Body)
	var headers bytes.Buffer
	_ = request.Header.Write(&headers)
	return strings.Join([]string{headers.String(), string(body), request.URL.String(), request.URL.Path, request.URL.RawQuery}, " ")
}

func TestFailuresOfEveryNotifierKeepSecretsOutOfTheLog(t *testing.T) {
	const (
		token    = "t0ken+with/odd &=chars"
		password = `pa"ss<w>ord%41\x`
		username = "service-user"
		pathKey  = "T0PSECRETPATHKEY"
		queryKey = "q-9f8e7d6c5b4a"
		webhook  = "https://hook-user:hook-pass@hooks.example.com/services/" + pathKey + "?key=" + queryKey
		plainURL = "https://hooks.example.com/services/" + pathKey + "?key=" + queryKey
	)
	urlSecrets := []string{pathKey, queryKey, "hook-user", "hook-pass"}

	channels := []struct {
		notifierType string
		config       map[string]string
		secrets      []string
		host         string
	}{
		{"bark", map[string]string{"device_key": token, "server_url": webhook}, append([]string{token}, urlSecrets...), ""},
		{"gotify", map[string]string{"url": plainURL, "token": token}, []string{token, pathKey, queryKey}, "hooks.example.com"},
		{"lark", map[string]string{"webhook_url": plainURL}, []string{pathKey, queryKey}, "hooks.example.com"},
		{"lark_custom", map[string]string{"app_id": "cli_app_id_value", "app_secret": token, "open_id": "ou_open_id_value"}, []string{token}, ""},
		{"mattermost", map[string]string{"url": "https://chat.example.com", "token": pathKey}, []string{pathKey}, "chat.example.com"},
		{"ntfy", map[string]string{"server_url": webhook, "topic": "secret-topic", "token": token}, append([]string{token, "secret-topic"}, urlSecrets...), ""},
		{"ntfy", map[string]string{"server_url": "https://ntfy.example.com", "topic": "secret-topic", "username": username, "password": password}, []string{username, password, username + ":" + password, "secret-topic"}, "ntfy.example.com"},
		{"opush", map[string]string{"push_url": "https://opu.example.com/c/" + pathKey}, []string{pathKey}, ""},
		{"teams", map[string]string{"tenant_id": "tenant-id-value", "client_id": "client-id-value", "client_secret": token, "workflow_webhook_url": plainURL}, []string{token, pathKey, queryKey}, "login.microsoftonline.com"},
		{"telegram", map[string]string{"bot_token": "123456:" + pathKey, "chat_id": "42"}, []string{"123456:" + pathKey, pathKey}, "api.telegram.org"},
		{"telegram", map[string]string{"bot_token": "123456:" + pathKey, "chat_id": "123456:" + pathKey}, []string{pathKey}, ""},
		{"wecom", map[string]string{"webhook_url": plainURL}, []string{pathKey, queryKey}, "hooks.example.com"},
	}

	transports := map[string]roundTripFunc{
		"plain transport error": func(*http.Request) (*http.Response, error) {
			return nil, errors.New("connection refused")
		},
		"transport error that repeats the request": func(request *http.Request) (*http.Response, error) {
			return nil, errors.New("rejected: " + describeRequest(request))
		},
		"answer that repeats the request": func(request *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusForbidden,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("rejected: " + describeRequest(request))),
				Request:    request,
			}, nil
		},
	}

	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	for name, transport := range transports {
		for _, channel := range channels {
			t.Run(channel.notifierType+"/"+name, func(t *testing.T) {
				http.DefaultTransport = transport
				recorder := recordLog(t)
				testMessage().sendToChannel(context.Background(), testRecord(3, channel.notifierType, "Ops", channel.config))

				entry := waitForEntries(t, recorder, 1)[0]
				t.Log(entry)
				assert.Contains(t, entry, strconv.Quote(channel.notifierType)+` "Ops" (ID 3) failed: `)
				requireNoSecret(t, entry, channel.secrets...)
				if name == "plain transport error" && channel.host != "" {
					assert.Contains(t, entry, channel.host)
					assert.Contains(t, entry, "connection refused")
				}
			})
		}
	}
}

// The DingTalk library uses a transport of its own, so its errors are repeated
// here in the form it returns them.
func TestDingdingErrorsKeepSecretsOutOfTheLog(t *testing.T) {
	const token, secret = "d1ng+access/token==", "SECd1ngs1gn"
	record := testRecord(4, "dingding", "", map[string]string{"access_token": token, "secret": secret})
	query := url.Values{"access_token": {token}, "timestamp": {"1"}, "sign": {"c2lnbmF0dXJl"}}

	reason := failureReason(record, fmt.Errorf("send message: %w", &url.Error{
		Op: "Post", URL: "https://oapi.dingtalk.com/robot/send?" + query.Encode(), Err: errors.New("connection refused"),
	}))
	assert.Equal(t, `send message: Post "https://oapi.dingtalk.com": connection refused`, reason)

	reason = failureReason(record, fmt.Errorf("send message: send msg err. http code: 500, token: %s, msg: %s", []string{token}, "{}"))
	assert.Contains(t, reason, "http code: 500")
	requireNoSecret(t, reason, token, secret)
}

func TestLarkWebhookNotifier(t *testing.T) {
	const pathKey = "T0PSECRETPATHKEY"
	var body, answer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		body = r.URL.Path + " " + string(payload)
		_, _ = w.Write([]byte(answer))
	}))
	config := map[string]string{"webhook_url": server.URL + "/hook/" + pathKey}
	send := func() error {
		return testMessage().SendWithConfigContext(context.Background(), "lark", "en", config)
	}

	answer = `{"code":0}`
	require.NoError(t, send())
	assert.Equal(t, "/hook/"+pathKey+` {"content":{"post":{"zh_cn":{"title":"Title","content":[[{"tag":"text","un_escape":false,"text":"Content","lines":1}]]}}},"msg_type":"post"}`,
		strings.TrimSpace(body))

	answer = `{"code":19001}`
	require.ErrorContains(t, send(), "send failed with error code 19001")

	// The client library must not write the URL to the console on its own.
	server.Close()
	read, write, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stderr
	os.Stderr = write
	err = send()
	os.Stderr = original
	require.NoError(t, write.Close())
	output, readErr := io.ReadAll(read)
	require.NoError(t, readErr)
	require.ErrorContains(t, err, "post webhook message")
	assert.Empty(t, string(output))
}

// startRefusingSMTPServer starts a server that refuses one login and repeats its
// credentials. It returns the address.
func startRefusingSMTPServer(t *testing.T, username, password string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("220 fake.example.com ESMTP\r\n"))
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			switch {
			case strings.HasPrefix(line, "EHLO"):
				_, _ = conn.Write([]byte("250-fake.example.com\r\n250 AUTH PLAIN\r\n"))
			default:
				// Repeats the credentials in every form a server knows them in.
				_, _ = fmt.Fprintf(conn, "535 authentication failed for %s with %s: %s\r\n", username, password, strings.TrimSpace(line))
			}
		}
	}()
	return listener.Addr().String()
}

func TestEmailFailureKeepsCredentialsOutOfTheLog(t *testing.T) {
	const username, password = "mailer-login", "sm tp+pa&ss/word"
	address := startRefusingSMTPServer(t, username, password)
	host, port, err := net.SplitHostPort(address)
	require.NoError(t, err)
	recorder := recordLog(t)
	testMessage().sendToChannel(context.Background(), testRecord(6, "email", "Mail", map[string]string{
		"host": host, "port": port, "from": "ui@example.com", "to": "ops@example.com",
		"username": username, "password": password,
	}))

	entry := waitForEntries(t, recorder, 1)[0]
	t.Log(entry)
	assert.Contains(t, entry, `"email" "Mail" (ID 6) failed: 535 "authentication failed`)
	requireNoSecret(t, entry, username, password, "\x00"+username+"\x00"+password)
}

func TestFailureReason(t *testing.T) {
	const pluginType = "plugin:sms"
	withNotifierSource(t, &fakeSource{channels: []ExternalNotifierChannel{{
		Type: pluginType,
		Fields: []ExternalNotifierField{
			{Key: "retries", Type: "number"}, {Key: "pin", Type: "number", Secret: true}, {Key: "signature"},
			{Key: "tokens", Type: "list", Secret: true}, {Key: "service_url", Secret: true}, {Key: "endpoint"}, {Key: "region"},
		},
	}}})
	redacted := settings.RedactedSensitiveValue

	for name, test := range map[string]struct {
		notifierType string
		config       map[string]string
		err          string
		want         string
	}{
		"nothing to hide": {
			"email", map[string]string{"host": "smtp.example.com", "port": "25", "from": "a@example.com", "to": "b@example.com"},
			"dial tcp: lookup smtp.example.com on 10.0.0.1:53: no such host",
			"dial tcp: lookup smtp.example.com on 10.0.0.1:53: no such host",
		},
		"recipient stays": {
			"email", map[string]string{"host": "smtp.example.com", "to": "b@example.com", "password": "hunter22"},
			"550 5.1.1 <b@example.com>: user unknown", "550 5.1.1 <b@example.com>: user unknown",
		},
		"raw secret": {
			"gotify", map[string]string{"token": "abcdef"}, "token abcdef is invalid", "token " + redacted + " is invalid",
		},
		"short secret hides the reason": {
			"gotify", map[string]string{"token": "a1"}, "token A1 is invalid", hiddenFailureReason,
		},
		"escaped twice": {
			"gotify", map[string]string{"token": "ab/cd+ef"}, "bad ab%252Fcd%252bef", hiddenFailureReason,
		},
		"lower-case escape": {
			"gotify", map[string]string{"token": "ab/cd+ef"}, "bad ab%2fcd%2bef", hiddenFailureReason,
		},
		"JSON escape": {
			"gotify", map[string]string{"token": "ab/cd<ef"}, `bad ab\/cd\u003cef`, hiddenFailureReason,
		},
		"other case": {
			"gotify", map[string]string{"token": "AbCdEf"}, "bad abcdef", hiddenFailureReason,
		},
		"invalid address": {
			"wecom", map[string]string{"webhook_url": "https://user:pa ss@example.com/hook-key-1"},
			`parse "https://user:pa ss@example.com/hook-key-1": net/url: invalid userinfo`, "a configured address is not a valid URL",
		},
		"other spaces": {
			"gotify", map[string]string{"token": "Ab  cD"}, "bad ab  cd", hiddenFailureReason,
		},
		"escaped secret behind the length limit": {
			"gotify", map[string]string{"token": "abcdefgh/ijklmnop"},
			strings.Repeat("x", maxFailureReason-10) + " abcdefgh%252Fijklmnop", hiddenFailureReason,
		},
		"quoted address": {
			"gotify", nil, `Post "https://user:pa ss@example.org/x": refused`,
			`Post "` + redacted + `": refused`,
		},
		"quoted address without a scheme": {
			"gotify", nil, `lookup "user:pa ss@example.org:80": refused`, `lookup "` + redacted + `": refused`,
		},
		"quoted address with an escaped quote": {
			"gotify", nil, `Post "https://user:pa\"ss@example.org/x": refused`,
			`Post "` + redacted + `": refused`,
		},
		"proxy without a scheme": {
			"telegram", map[string]string{"http_proxy": "user:pa ss@proxy.example.org:3128"},
			`proxyconnect "user:pa ss@proxy.example.org:3128": refused`, "",
		},
		"secret that starts with another one": {
			"email", map[string]string{"username": "admin", "password": "admin/Sup3rS3cret"},
			"535 rejected admin%2fSup3rS3cret", hiddenFailureReason,
		},
		"secret that starts with a word of the address": {
			"wecom", map[string]string{"webhook_url": "https://h.example.com/webhooks/webhooks+Sup3rS3cret"},
			"no hook webhooks%2bSup3rS3cret", hiddenFailureReason,
		},
		"overlapping secrets": {
			"ntfy", map[string]string{"token": "abcdefgh", "topic": "efghijkl"}, "bad abcdefghijkl", "bad " + redacted,
		},
		"password like an address": {
			"email", map[string]string{"username": "mailer", "password": `Sup3rS3cretPart"x:y@z`},
			`535 bad login mailer / Sup3rS3cretPart"x:y@z`, "535 bad login mailer / " + redacted,
		},
		"passphrase like an address": {
			"email", map[string]string{"password": "correct horse battery:st@ple"},
			"535 bad login correct horse battery:st@ple", "535 bad login " + redacted,
		},
		"token like a URL": {
			"gotify", map[string]string{"token": "ab://S3cretToken"}, "invalid token ab://S3cretToken", "invalid token " + redacted,
		},
		"part of a token": {
			"telegram", map[string]string{"bot_token": "123456:AAsecretpart"}, "bad AAsecretpart", "bad " + redacted,
		},
		"short key of a webhook": {
			"opush", map[string]string{"push_url": "https://opu.example.com/aB3dE7f"},
			"push key aB3dE7f not found", "push key " + redacted + " not found",
		},
		"plus sign for a space": {
			"wecom", map[string]string{"webhook_url": "https://h.example.com/send?key=ab+cd/efghij"},
			"bad key ab cd/efghij", "bad key " + redacted,
		},
		"JSON escape of two units": {
			"gotify", map[string]string{"token": "pä😀ssW0rd-long"}, `bad p\u00e4\ud83d\ude00ssW0rd-long`, hiddenFailureReason,
		},
		"plugin list": {
			pluginType, map[string]string{"tokens": `["tokA-S3cret1","tokB-S3cret2"]`},
			"token tokB-S3cret2 refused", "token " + redacted + " refused",
		},
		"plugin secret URL": {
			pluginType, map[string]string{"service_url": "pbul://o.S3cretAccessToken"},
			"send to pbul://o.S3cretAccessToken with o.S3cretAccessToken: 401", "send to " + redacted + " with " + redacted + ": 401",
		},
		"plugin address": {
			pluginType, map[string]string{"endpoint": "https://sms.example.com/T0PSECRETPATHKEY"},
			`Post "https://sms.example.com/T0PSECRETPATHKEY": refused`, `Post "https://sms.example.com": refused`,
		},
		"plugin number that is a token": {
			pluginType, map[string]string{"retries": "S3cretX"},
			`parsing "S3cretX": invalid syntax`, `parsing "` + redacted + `": invalid syntax`,
		},
		"plugin short word": {
			pluginType, map[string]string{"region": "en"}, "authentication failed", "authentication failed",
		},
		"plugin word in a reason": {
			pluginType, map[string]string{"region": "text", "endpoint": "Connection to {{title}} lost"},
			"connection refused: context deadline exceeded", "connection refused: context deadline exceeded",
		},
		"email address as user name": {
			"email", map[string]string{"host": "smtp.example.com", "username": "me@example.com", "password": "hunter22"},
			"dial tcp: lookup smtp.example.com: i/o timeout", "dial tcp: lookup smtp.example.com: i/o timeout",
		},
		"email address of a receiver": {
			"lark_custom", map[string]string{"domain": "https://lark.example.com", "email": "someone@example.com"},
			"dial tcp: lookup lark.example.com: no such host, someone@example.com", "dial tcp: lookup lark.example.com: no such host, " + redacted,
		},
		"secret like an HTML entity": {
			"gotify", map[string]string{"token": "rock&regret"}, `{"token":"rock\u0026regret"}`, hiddenFailureReason,
		},
		"short user name": {
			"email", map[string]string{"username": "tim", "password": "hunter22"},
			"dial tcp 10.0.0.1:587: i/o timeout", "dial tcp 10.0.0.1:587: i/o timeout",
		},
		"short user name of a proxy": {
			"telegram", map[string]string{"http_proxy": "http://u:pr0xypass@proxy:3128"},
			"proxyconnect tcp: lookup proxy: no such host", "proxyconnect tcp: lookup proxy: no such host",
		},
		"basic authentication of a plugin": {
			pluginType, map[string]string{"service_url": "9f8e7d6c5b4a3210"},
			"401: Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("AC0123456789abcdef:9f8e7d6c5b4a3210")), hiddenFailureReason,
		},
		"basic authentication of a URL": {
			"gotify", map[string]string{"url": "https://abcdefg@g.example.com"},
			"401: Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("abcdefg:")), hiddenFailureReason,
		},
		"percent sign and JSON escape": {
			"gotify", map[string]string{"token": "Rk9%41v&Tq2xLm"}, `{"password":"Rk9%41v\u0026Tq2xLm"}`, hiddenFailureReason,
		},
		"form with a space": {
			"gotify", map[string]string{"token": "eq ~hrl%"}, "bad eq+%7Ehrl%25", hiddenFailureReason,
		},
		"huge answer": {
			"gotify", map[string]string{"token": "abcdef"}, strings.Repeat("a", maxCheckedReason+1), hiddenFailureReason,
		},
		"plugin URLs, one on each line": {
			pluginType, map[string]string{"service_url": "https://hooks.example.com/services/T024/B024/Xk29dKq8LmZpQ7\nhttps://hooks.example.com/services/T024/B024/Yp83jRw5NvTcH1"},
			"404 no service for token Xk29dKq8LmZpQ7", "404 no service for token " + redacted,
		},
		"plugin URLs with names": {
			pluginType, map[string]string{"service_url": `{"ops":"https://hooks.example.com/Xk29dKq8LmZpQ7","dev":"https://hooks.example.com/Yp83jRw5NvTcH1"}`},
			"404 no service for token Xk29dKq8LmZpQ7", "404 no service for token " + redacted,
		},
		"plugin list of URLs without a secret flag": {
			pluginType, map[string]string{"region": `["https://hooks.example.com/Xk29dKq8LmZpQ7","https://hooks.example.com/Yp83jRw5NvTcH1"]`},
			"404 no service for token Xk29dKq8LmZpQ7", "404 no service for token " + redacted,
		},
		"plugin header without a secret flag": {
			pluginType, map[string]string{"region": "Authorization: Bearer Xk29dKq8LmZpQ7"},
			"401 bad token Xk29dKq8LmZpQ7", "401 bad token " + redacted,
		},
		"plugin login without a scheme": {
			pluginType, map[string]string{"region": "bob:Xk29dKq8LmZpQ7@smtp.example.com:587"},
			"535 bad password Xk29dKq8LmZpQ7", "535 bad password " + redacted,
		},
		"action of ntfy": {
			"ntfy", map[string]string{"actions": `[{"action":"http","label":"Open Nginx UI","url":"https://door.example.com/","method":"POST","headers":{"Authorization":"Bearer zAzsx1sk"}}]`},
			`Post "https://ntfy.example.com": too many open files, not Bearer zAzsx1sk`,
			`Post "https://ntfy.example.com": too many open files, not Bearer ` + redacted,
		},
		"escaped bytes": {
			"gotify", map[string]string{"token": "pässwörd-9X"}, `bad b'p\xc3\xa4ssw\xc3\xb6rd-9X'`, hiddenFailureReason,
		},
		"escaped character": {
			"gotify", map[string]string{"token": "p😀sswort-lang"}, `bad p\U0001f600sswort-lang`, hiddenFailureReason,
		},
		"base64 behind a letter": {
			pluginType, map[string]string{"service_url": "Xk29dKq8LmZpQ7"},
			`Basic\n` + base64.StdEncoding.EncodeToString([]byte("AC01:Xk29dKq8LmZpQ7")), hiddenFailureReason,
		},
		"URL of someone else": {
			"gotify", map[string]string{"token": "abcdef"}, "see https://user:pw@example.org/x/y?z=1.", "",
		},
		"control characters": {
			"gotify", map[string]string{"token": "abcdef"}, "first\r\n2026 ERROR forged\x1b[31m", "first 2026 ERROR forged [31m",
		},
		"empty": {"gotify", nil, "", hiddenFailureReason},
		"plugin number": {
			pluginType, map[string]string{"retries": "3"}, "failed after 3 attempts", "failed after 3 attempts",
		},
		"plugin secret number": {
			pluginType, map[string]string{"pin": "123456"}, "pin 123456 refused", "pin " + redacted + " refused",
		},
		"plugin field without a secret flag": {
			pluginType, map[string]string{"signature": "my-signature"}, "my-signature refused", redacted + " refused",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := failureReason(testRecord(1, test.notifierType, "", test.config), errors.New(test.err))
			if test.want == "" {
				requireNoSecret(t, got, "user", "pw", "z=1", "/x/y", "pa ss")
				return
			}
			assert.Equal(t, test.want, got)
		})
	}

	t.Run("long answer", func(t *testing.T) {
		got := failureReason(testRecord(1, "gotify", "", nil), errors.New(strings.Repeat("ä", 10*maxFailureReason)))
		assert.Equal(t, strings.Repeat("ä", maxFailureReason)+"...", got)
	})
	t.Run("error that panics", func(t *testing.T) {
		var broken *url.Error
		assert.Equal(t, hiddenFailureReason, failureReason(testRecord(1, "gotify", "", nil), broken))
	})
}

func TestChannelDescriptionKeepsSecretsOutOfTheLog(t *testing.T) {
	record := testRecord(1, "gotify", "token abcdef\nforged", map[string]string{"token": "abcdef"})
	assert.Equal(t, `"gotify" "token `+settings.RedactedSensitiveValue+` forged" (ID 1)`, describeChannel(record))
}

// panickingSource is a plugin source that cannot list its channels.
type panickingSource struct{ *fakeSource }

func (panickingSource) Channels() []ExternalNotifierChannel { panic("broken") }

func TestBrokenNotifierSourceDoesNotEndTheProcess(t *testing.T) {
	withNotifierSource(t, panickingSource{&fakeSource{}})
	recorder := recordLog(t)
	testMessage().send([]*model.ExternalNotify{testRecord(1, "plugin:sms", "Ops", map[string]string{"pin": "123456"})})
	entry := waitForEntries(t, recorder, 1)[0]
	assert.Contains(t, entry, `"plugin:sms" "[description hidden]" (ID 1) failed: notifier not found`)
}

func TestFailureReasonOfALargeAnswerIsFast(t *testing.T) {
	var keys []string
	for i := range 200 {
		keys = append(keys, fmt.Sprintf("Key%dMaterial", i))
	}
	record := testRecord(1, "gotify", "", map[string]string{"token": strings.Join(keys, "\n")})
	start := time.Now()
	failureReason(record, errors.New(strings.Repeat("answer ", 10_000)))
	assert.Less(t, time.Since(start), 10*time.Second)
}
