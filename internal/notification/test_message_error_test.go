package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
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
