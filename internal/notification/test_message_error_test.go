package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

const (
	testToken    = "t0ken+with/odd &=chars"
	testPassword = `pa"ss<w>ord%41\x`
	testUsername = "service-user-1"
	testPathKey  = "T0PSECRETPATHKEY"
	testQueryKey = "q-9f8e7d6c5b4a"
	testBotToken = "123456:" + testPathKey
)

// builtinTestChannel is a configuration of a built-in notifier with a secret in
// every field that can hold one.
type builtinTestChannel struct {
	// fields is the empty configuration of the type. It tells which fields the
	// config must have.
	fields  any
	config  map[string]string
	secrets []string
	// host is the host an error of the connection names.
	host string
	// handler replaces a notifier that cannot be kept from the network.
	handler func(fail func(*http.Request) (*http.Response, error)) ExternalNotifierHandlerFunc
}

func builtinTestChannels() map[string]builtinTestChannel {
	const webhook = "https://hooks.example.com/services/" + testPathKey + "?key=" + testQueryKey
	urlSecrets := []string{testPathKey, testQueryKey}
	return map[string]builtinTestChannel{
		"bark": {
			fields:  Bark{},
			config:  map[string]string{"device_key": testToken, "server_url": webhook},
			secrets: append(urlSecrets, testToken), host: "hooks.example.com",
		},
		"dingding": {
			fields:  Dingding{},
			config:  map[string]string{"access_token": testToken, "secret": "SEC" + testQueryKey},
			secrets: []string{testToken, testQueryKey}, host: "oapi.dingtalk.com",
			// The library has a client of its own that no test can replace. This
			// returns its errors.
			handler: func(fail func(*http.Request) (*http.Response, error)) ExternalNotifierHandlerFunc {
				return func(ctx context.Context, n *model.ExternalNotify, _ *ExternalMessage) error {
					query := url.Values{"access_token": {n.Config["access_token"]}, "timestamp": {"1"}, "sign": {"c2lnbmF0dXJl"}}
					address := "https://oapi.dingtalk.com/robot/send?" + query.Encode()
					request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader("{}"))
					if err != nil {
						return err
					}
					response, err := fail(request)
					if err != nil {
						return fmt.Errorf("send message: %w", &url.Error{Op: "Post", URL: address, Err: err})
					}
					return fmt.Errorf("send message: %w", fmt.Errorf("send msg err. http code: %d, token: %s, msg: %s",
						response.StatusCode, []string{n.Config["access_token"]}, "{}"))
				}
			},
		},
		"email": {
			fields: Email{},
			config: map[string]string{
				"host": "127.0.0.1", "port": "1", "from": "ui@example.com", "to": "ops@example.com",
				"username": testUsername, "password": testPassword, "html": "true",
				"html_template": "<p>{{.Title}}</p><img src=\"https://img.example.com/" + testPathKey + "\">",
			},
			secrets: []string{testUsername, testPassword, testPathKey, "\x00" + testUsername + "\x00" + testPassword},
			host:    "127.0.0.1",
		},
		"gotify": {
			fields:  Gotify{},
			config:  map[string]string{"url": webhook, "token": testToken, "priority": "5"},
			secrets: append(urlSecrets, testToken), host: "hooks.example.com",
		},
		"lark": {
			fields: Lark{}, config: map[string]string{"webhook_url": webhook}, secrets: urlSecrets, host: "hooks.example.com",
		},
		"lark_custom": {
			fields: LarkCustom{},
			config: map[string]string{
				"app_id": "cli_" + testQueryKey, "app_secret": testToken, "open_id": "ou_open_id_value", "user_id": "user-id-value-1",
				"union_id": "on_union_id_value", "email": "someone@example.com", "chat_id": "oc_chat_id_value",
				"domain": "https://lark.example.com/" + testPathKey,
			},
			secrets: []string{testToken, testPathKey, testQueryKey, "ou_open_id_value", "user-id-value-1", "on_union_id_value", "oc_chat_id_value"},
			host:    "lark.example.com",
		},
		"mattermost": {
			fields:  Mattermost{},
			config:  map[string]string{"url": "https://chat.example.com/" + testQueryKey, "token": testPathKey, "username": "Nginx UI"},
			secrets: urlSecrets, host: "chat.example.com",
		},
		"ntfy": {
			fields: Ntfy{},
			config: map[string]string{
				"server_url": webhook, "topic": "secret-topic", "priority": "4", "tags": `["warning"]`,
				"click":    "https://click.example.com/?token=cl1ck-S3cret",
				"actions":  `[{"action":"http","label":"Open","url":"https://door.example.com/","headers":{"Authorization":"Bearer zAzsx1sk"}}]`,
				"username": testUsername, "password": testPassword, "token": testToken,
			},
			secrets: append(urlSecrets, testToken, testUsername, testPassword, "secret-topic", "cl1ck-S3cret", "zAzsx1sk"),
			host:    "hooks.example.com",
		},
		"opush": {
			fields:  Opush{},
			config:  map[string]string{"push_url": "https://opu.example.com/c/" + testPathKey, "group": "nginx-ui"},
			secrets: []string{testPathKey},
			// The notifier leaves out the whole address.
		},
		"teams": {
			fields: Teams{},
			config: map[string]string{
				"tenant_id": "tenant-id-value-1", "client_id": "client-id-value-1", "client_secret": testToken, "workflow_webhook_url": webhook,
				"message_body": `[{"type":"Image","url":"https://img.example.com/b0dy-S3cret"}]`,
			},
			secrets: append(urlSecrets, testToken, "tenant-id-value-1", "client-id-value-1", "b0dy-S3cret"),
			host:    "login.microsoftonline.com",
		},
		"telegram": {
			fields:  Telegram{},
			config:  map[string]string{"bot_token": testBotToken, "chat_id": "42", "message_thread_id": "7", "http_proxy": ""},
			secrets: []string{testBotToken, testPathKey}, host: "api.telegram.org",
		},
		"wecom": {
			fields: WeCom{}, config: map[string]string{"webhook_url": webhook}, secrets: urlSecrets, host: "hooks.example.com",
		},
	}
}

// answerTestMessage passes the result of a test message to the handler the API
// uses. It returns the answer and the log.
func answerTestMessage(t *testing.T, runMode string, err error) (answer, log string) {
	t.Helper()
	require.Error(t, err)
	previous := cosysettings.ServerSettings.RunMode
	cosysettings.ServerSettings.RunMode = runMode
	t.Cleanup(func() { cosysettings.ServerSettings.RunMode = previous })
	recorder := recordLog(t)

	gin.SetMode(gin.TestMode)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/external_notifies/test", nil)
	cosy.ErrHandler(c, err)
	return response.Body.String(), strings.Join(waitForEntries(t, recorder, 1), "\n")
}

// requireSafeTestError checks everything the API does with the error of a test
// message, and what a caller can still find below it.
func requireSafeTestError(t *testing.T, err error, secrets []string) {
	t.Helper()
	require.Error(t, err)
	for _, runMode := range []string{gin.DebugMode, gin.ReleaseMode} {
		answer, log := answerTestMessage(t, runMode, err)
		// The answer escapes characters like "<" once more.
		var fields map[string]any
		require.NoError(t, json.Unmarshal([]byte(answer), &fields))
		requireNoSecret(t, answer+fmt.Sprint(fields)+log, secrets...)
	}
	for current := err; current != nil; current = errors.Unwrap(current) {
		requireNoSecret(t, fmt.Sprintf("%v %+v", current, current), secrets...)
	}
}

func registeredNotifierTypes() []string {
	externalNotifierRegistryMutex.RLock()
	defer externalNotifierRegistryMutex.RUnlock()
	return slices.Sorted(maps.Keys(externalNotifierRegistry))
}

// A new notifier must be added to builtinTestChannels, with a secret in every
// field that is not plain.
func TestEveryNotifierHasATestChannel(t *testing.T) {
	channels := builtinTestChannels()
	assert.Equal(t, registeredNotifierTypes(), slices.Sorted(maps.Keys(channels)))
	for notifierType, channel := range channels {
		fields := reflect.TypeOf(channel.fields)
		for i := range fields.NumField() {
			key := fields.Field(i).Tag.Get("json")
			if !slices.Contains(plainNotifierFields[notifierType], key) {
				assert.Contains(t, channel.config, key, notifierType)
			}
		}
	}
}

func TestTestMessageErrorsHoldNoSecrets(t *testing.T) {
	failures := map[string]func(*http.Request) (*http.Response, error){
		"refused connection": func(*http.Request) (*http.Response, error) { return nil, errors.New("connection refused") },
		"error that repeats the request": func(request *http.Request) (*http.Response, error) {
			return nil, errors.New("rejected: " + describeRequest(request))
		},
		"answer that repeats the request": func(request *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusForbidden, Header: make(http.Header), Request: request,
				Body: io.NopCloser(strings.NewReader("rejected: " + describeRequest(request))),
			}, nil
		},
	}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	for notifierType, channel := range builtinTestChannels() {
		for name, fail := range failures {
			t.Run(notifierType+"/"+name, func(t *testing.T) {
				http.DefaultTransport = roundTripFunc(fail)
				if channel.handler != nil {
					replaceNotifier(t, notifierType, channel.handler(fail))
				}
				err := SendTestMessageContext(context.Background(), notifierType, "en", channel.config)
				requireSafeTestError(t, err, channel.secrets)

				// The rest of the reason helps to find the mistake.
				answer, log := answerTestMessage(t, gin.DebugMode, err)
				switch {
				case name == "refused connection" || notifierType == "email":
					for _, text := range []string{answer, log} {
						assert.Contains(t, text, "connection refused")
						assert.Contains(t, text, channel.host)
					}
				case strings.Contains(answer, hiddenTestReason):
					// The answer of the service has a secret in a form that cannot be
					// cut out.
				case name == "answer that repeats the request" && !strings.HasPrefix(notifierType, "lark"):
					assert.Contains(t, answer, "403")
				}
			})
		}
	}
}

// replaceNotifier replaces a built-in notifier for one test.
func replaceNotifier(t *testing.T, notifierType string, handler ExternalNotifierHandlerFunc) {
	t.Helper()
	original, ok := builtinHandler(notifierType)
	require.True(t, ok)
	RegisterExternalNotifier(notifierType, handler)
	t.Cleanup(func() { RegisterExternalNotifier(notifierType, original) })
}

func TestEmailTestMessageErrorHoldsNoCredentials(t *testing.T) {
	const password = "sm tp+pa&ss/word"
	host, port, err := net.SplitHostPort(startRefusingSMTPServer(t, testUsername, password))
	require.NoError(t, err)
	channel := builtinTestChannels()["email"]
	channel.config["host"], channel.config["port"] = host, port
	channel.config["password"] = password
	err = SendTestMessageContext(context.Background(), "email", "en", channel.config)
	requireSafeTestError(t, err, []string{testUsername, password, "\x00" + testUsername + "\x00" + password})
	assert.Contains(t, err.Error(), "535")
	assert.Contains(t, err.Error(), "authentication failed")
}

// A Telegram channel with a proxy uses a transport of its own. The proxy is a
// local server, so nothing reaches Telegram.
func TestTelegramProxyTestMessageErrorHoldsNoCredentials(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodConnect, r.Method)
		http.Error(w, "refused", http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	host := strings.TrimPrefix(proxy.URL, "http://")
	config := map[string]string{"bot_token": testBotToken, "chat_id": "42", "http_proxy": "http://proxyuser1:pr0xy-S3cret@" + host}
	secrets := []string{testBotToken, testPathKey, "proxyuser1", "pr0xy-S3cret"}

	err := SendTestMessageContext(context.Background(), "telegram", "en", config)
	requireSafeTestError(t, err, secrets)
	assert.Contains(t, err.Error(), "Forbidden")

	proxy.Close()
	err = SendTestMessageContext(context.Background(), "telegram", "en", config)
	requireSafeTestError(t, err, secrets)
	assert.Contains(t, err.Error(), "connection refused")
	assert.Contains(t, err.Error(), host)
}

// The API shows the message and the parameters of an error with a code in every
// run mode, also when another error wraps it.
func TestTestMessageErrorsWithACodeHoldNoSecrets(t *testing.T) {
	const notifierType = "plugin:sms"
	scope := cosy.NewErrorScope("plugin")
	var result error
	withNotifierSource(t, &handlerSource{
		fakeSource: fakeSource{channels: []ExternalNotifierChannel{{
			Type: notifierType, Fields: []ExternalNotifierField{{Key: "api_key", Secret: true}},
		}}},
		handler: func(context.Context, *model.ExternalNotify, *ExternalMessage) error { return result },
	})
	send := func() error {
		return SendTestMessageContext(context.Background(), notifierType, "en", map[string]string{"api_key": testToken})
	}
	redacted := "__NGINX_UI_REDACTED__"

	for name, test := range map[string]struct {
		err        error
		wantText   string
		wantParams []string
	}{
		"field": {
			cosy.WrapErrorWithParams(ErrInvalidNotifierField, "api_key", testToken+" is revoked"),
			"notifier config field api_key is invalid: " + redacted + " is revoked", []string{"api_key", redacted + " is revoked"},
		},
		"answer of a plugin": {
			scope.NewWithParams(55017, "plugin answered: {0}", "401 for "+testToken),
			"plugin answered: 401 for " + redacted, []string{"401 for " + redacted},
		},
		"message": {scope.New(1, "bad key "+testToken), "bad key " + redacted, nil},
		"wrapped": {
			fmt.Errorf("send with %s: %w", testToken, scope.NewWithParams(2, "refused {0}", testToken)),
			"send with " + redacted + ": refused " + redacted, []string{redacted},
		},
		"wrapped by a fixed text": {
			fmt.Errorf("%w (key %s)", ErrInvalidNotifierConfig, testToken), "invalid notifier config (key " + redacted + ")", nil,
		},
		"escaped": {
			scope.NewWithParams(3, "refused: {0}", url.QueryEscape(url.QueryEscape(testToken))),
			"refused: " + hiddenTestReason, []string{hiddenTestReason},
		},
		"empty parameter": {scope.NewWithParams(4, "refused{0}", ""), "refused", []string{""}},
	} {
		t.Run(name, func(t *testing.T) {
			result = cosy.WithHTTPStatus(test.err, http.StatusTeapot)
			if strings.HasPrefix(name, "wrapped") {
				result = test.err
			}
			original, _ := errors.AsType[*cosy.Error](result)
			before := fmt.Sprint(original.Params)

			err := send()
			requireSafeTestError(t, err, []string{testToken})
			assert.EqualError(t, err, test.wantText)
			coded, ok := errors.AsType[*cosy.Error](err)
			require.True(t, ok)
			assert.Equal(t, test.wantParams, coded.Params)
			assert.Equal(t, []any{original.Scope, original.Code, original.HTTPStatus}, []any{coded.Scope, coded.Code, coded.HTTPStatus})
			// The error of a notifier can be shared.
			assert.Equal(t, before, fmt.Sprint(original.Params))
		})
	}

	t.Run("broken error", func(t *testing.T) {
		var broken *url.Error
		result = broken
		assert.EqualError(t, send(), hiddenTestReason)
	})
}

// handlerSource is a source with a handler of its own.
type handlerSource struct {
	fakeSource
	handler ExternalNotifierHandlerFunc
}

func (s *handlerSource) Handler(notifierType string) (ExternalNotifierHandlerFunc, bool) {
	_, ok := s.fakeSource.Handler(notifierType)
	return s.handler, ok
}

func TestTestMessageErrorsStayReadable(t *testing.T) {
	// The words of these secrets are parts of the messages.
	assert.Equal(t, ErrInvalidNotifierConfig.Error(),
		SendTestMessageContext(context.Background(), "gotify", "en", map[string]string{"token": "in"}).Error())
	assert.ErrorContains(t, SendTestMessageContext(context.Background(), "lark_custom", "en", map[string]string{
		"app_id": "cli_app", "app_secret": "receiver",
	}), "enter at least one receiver")
	err := SendTestMessageContext(context.Background(), "lark_custom", "en", map[string]string{
		"app_id": "cli_app", "app_secret": larkAppSecret, "domain": "https://bob:S3cretDomain@open.feishu.cn",
	})
	assert.EqualError(t, err, "notifier config field domain is invalid: enter an address like https://open.feishu.cn")

	fake := startFakeLark(t)
	fake.answer = func(w http.ResponseWriter, _ *http.Request, _ string) { _, _ = io.WriteString(w, `{"code":19001}`) }
	err = SendTestMessageContext(context.Background(), "lark", "en", larkChannels()["lark"])
	assert.EqualError(t, err, "send failed with error code 19001"+larkRefusal)

	assert.EqualError(t, SendTestMessageContext(context.Background(), "unknown", "en", nil), "notifier not found")
}

func TestPanicOfATestMessageIsReturnedWithoutSecrets(t *testing.T) {
	registerTestNotifier(t, "panicking-test", func(_ context.Context, n *model.ExternalNotify, _ *ExternalMessage) error {
		panic("no use for " + n.Config["token"])
	})
	err := SendTestMessageContext(context.Background(), "panicking-test", "en", map[string]string{"token": testToken})
	requireSafeTestError(t, err, []string{testToken})
	assert.ErrorContains(t, err, "the notifier panicked: no use for ")
}

// An address can end with a slash or lack its scheme. The host must stay
// readable then.
func TestTestMessageErrorsNameTheHostOfEveryAddressForm(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("dial tcp: lookup %s: no such host", request.URL.Hostname())
	})
	for _, test := range []struct{ notifierType, field, address, url string }{
		{"mattermost", "url", "https://chat.example.com/", "https://chat.example.com"},
		{"mattermost", "url", "https://chat.example.com/" + testPathKey + "/", "https://chat.example.com"},
		{"bark", "server_url", "https://bark.example.com/", "https://bark.example.com"},
		{"bark", "server_url", "http://bark.internal:8080/", "http://bark.internal:8080"},
		{"gotify", "url", "https://gotify.example.com/", "https://gotify.example.com"},
		{"ntfy", "server_url", "https://ntfy.example.com/", "https://ntfy.example.com"},
		{"lark_custom", "domain", "https://open.feishu.cn/", "https://open.feishu.cn"},
		{"lark_custom", "domain", "open.feishu.cn", "https://open.feishu.cn"},
		{"lark_custom", "domain", "open.feishu.cn/", "https://open.feishu.cn"},
		{"lark_custom", "domain", "lark.internal:8080", "https://lark.internal:8080"},
		{"lark_custom", "domain", "http://lark.internal:8080/", "http://lark.internal:8080"},
		{"lark_custom", "domain", "lark.example.com/" + testPathKey, "https://lark.example.com"},
	} {
		t.Run(test.notifierType+"/"+test.address, func(t *testing.T) {
			config := map[string]string{
				"device_key": testToken, "token": testQueryKey, "topic": "secret-topic", "app_id": "cli_app", "app_secret": testToken, "chat_id": "oc_chat_id_value",
			}
			config[test.field] = test.address
			err := SendTestMessageContext(context.Background(), test.notifierType, "en", config)
			require.Error(t, err)
			host, _ := url.Parse(test.url)
			assert.Contains(t, err.Error(), `Post "`+test.url+`": dial tcp: lookup `+host.Hostname()+": no such host")
			requireNoSecret(t, err.Error(), testToken, testPathKey, testQueryKey)
		})
	}
}

func TestTestMessageNamesTheFieldThatIsNoNumber(t *testing.T) {
	for _, test := range []struct {
		notifierType, field, value string
	}{
		{"ntfy", "priority", "max"}, {"ntfy", "priority", "6"},
		{"telegram", "chat_id", "ops"}, {"telegram", "message_thread_id", "abc"}, {"telegram", "message_thread_id", "-1"},
	} {
		config := map[string]string{"server_url": "https://ntfy.example.com", "topic": "topic", "bot_token": testBotToken, "chat_id": "42"}
		config[test.field] = test.value
		err := SendTestMessageContext(context.Background(), test.notifierType, "en", config)
		require.ErrorContains(t, err, "notifier config field "+test.field+" is invalid: must be a ")
	}
}

// The hints of this package must stay whole when a value has a word of them.
func TestHintsOfInvalidFieldsStayWhole(t *testing.T) {
	for _, test := range []struct {
		notifierType string
		config       map[string]string
		want         string
	}{
		{
			"lark_custom", map[string]string{"app_id": "cli_app", "app_secret": larkAppSecret, "open_id": "ou_1", "domain": "feishu"},
			"notifier config field domain is invalid: " + hintLarkDomain,
		},
		{
			"telegram", map[string]string{"bot_token": testBotToken, "chat_id": "42", "http_proxy": "http://u:p%zz@127.0.0.1:1"},
			"notifier config field http_proxy is invalid: " + hintProxy,
		},
	} {
		assert.EqualError(t, SendTestMessageContext(context.Background(), test.notifierType, "en", test.config), test.want)
		recorder := recordLog(t)
		testMessage().sendToChannel(context.Background(), testRecord(3, test.notifierType, "Ops", test.config))
		assert.Contains(t, waitForEntries(t, recorder, 1)[0], `"Ops" (ID 3) failed: `+test.want)
	}
}

// A credential can be entered in the field of an address.
func TestTokenInAnAddressFieldStaysOutOfTheLog(t *testing.T) {
	const token = "a1b2c3d4.secretkey"
	for _, record := range []*model.ExternalNotify{
		testRecord(1, "ntfy", "", map[string]string{"server_url": token}),
		testRecord(1, "email", "", map[string]string{"host": "::1%" + token}),
	} {
		requireNoSecret(t, failureReason(record, fmt.Errorf(`Post "%s": unsupported protocol scheme ""`, record.Config["server_url"]+record.Config["host"])), token)
	}
}

func TestEmailTestMessageErrorNamesAnIPv6Host(t *testing.T) {
	err := SendTestMessageContext(context.Background(), "email", "en", map[string]string{
		"host": "::1", "port": "1", "from": "ui@example.com", "to": "ops@example.com",
	})
	require.ErrorContains(t, err, "dial tcp [::1]:1: ")
}

func TestTeamsErrorHoldsNoAccessToken(t *testing.T) {
	const accessToken = "eyJ0b2tlbg.S3cret"
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		status, body := http.StatusOK, `{"access_token":"`+accessToken+`"}`
		if request.URL.Host == "hooks.example.com" {
			status, body = http.StatusUnauthorized, "rejected: "+describeRequest(request)
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Request: request, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	channel := builtinTestChannels()["teams"]
	err := SendTestMessageContext(context.Background(), "teams", "en", channel.config)
	requireSafeTestError(t, err, append(channel.secrets, accessToken))
	assert.ErrorContains(t, err, "teams workflow webhook returned status code: 401")
}
