package external_notify

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

// textLog keeps the text of the log.
type textLog struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *textLog) Send(_ time.Time, fields [][2]string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = fmt.Fprintln(&l.text, fields)
}

func (l *textLog) Close(context.Context) error { return nil }

func (l *textLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// The error of a test message is written to the log and, outside the release
// mode, shown in the answer. For Lark the address of the webhook is a
// credential, and the client library quotes it.
func TestLarkTestMessageErrorsHoldNoWebhookKey(t *testing.T) {
	const pathKey = "T0PSECRETPATHKEY"
	previous := cosysettings.ServerSettings.RunMode
	cosysettings.ServerSettings.RunMode = gin.DebugMode
	t.Cleanup(func() { cosysettings.ServerSettings.RunMode = previous })
	log := &textLog{}
	t.Cleanup(logger.RegisterDestination(logger.KindRuntime, log))
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	user := &model.User{Model: model.Model{ID: 103}, Name: "otp-admin", Status: true, OTPSecret: []byte("enabled")}
	router := newExternalNotifySecurityRouter(nil, nil, user)
	secureSessionID := internaluser.SetSecureSessionID(user.ID)

	var answer string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(server.Close)
	address, err := url.JoinPath(server.URL, "hook", pathKey)
	require.NoError(t, err)
	send := func() *httptest.ResponseRecorder {
		return externalNotifyRequest(router, http.MethodPost, "/external_notifies/test",
			`{"type":"lark","language":"en","config":{"webhook_url":"`+address+`"}}`, secureSessionID)
	}

	answer = `{"code":0}`
	require.Equal(t, http.StatusOK, send().Code)

	answer = `{"code":19001,"msg":"bad token ` + pathKey + `"}`
	response := send()
	require.Equal(t, http.StatusInternalServerError, response.Code)
	require.Contains(t, response.Body.String(), "send failed with error code 19001")
	require.NotContains(t, response.Body.String(), pathKey)

	server.Close()
	response = send()
	require.Equal(t, http.StatusInternalServerError, response.Code)
	require.Contains(t, response.Body.String(), "post webhook message: ")
	require.Contains(t, response.Body.String(), "connection refused")
	require.NotContains(t, response.Body.String(), pathKey)

	require.Eventually(t, func() bool { return strings.Contains(log.String(), "post webhook message: ") }, 10*time.Second, 5*time.Millisecond)
	require.NotContains(t, log.String(), pathKey)
}

// The other notifiers return the errors of their libraries, which quote the
// address of the request or repeat the answer of the service.
func TestTestMessageErrorsHoldNoCredentials(t *testing.T) {
	const pathKey, token = "T0PSECRETPATHKEY", "s3cr3t+t0ken/part"
	log := &textLog{}
	t.Cleanup(logger.RegisterDestination(logger.KindRuntime, log))
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)
	user := &model.User{Model: model.Model{ID: 104}, Name: "otp-admin", Status: true, OTPSecret: []byte("enabled")}
	router := newExternalNotifySecurityRouter(nil, nil, user)
	secureSessionID := internaluser.SetSecureSessionID(user.ID)
	previous := cosysettings.ServerSettings.RunMode
	t.Cleanup(func() { cosysettings.ServerSettings.RunMode = previous })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no access to "+r.URL.String()+" with "+token, http.StatusForbidden)
	}))
	t.Cleanup(server.Close)
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()

	notification.RegisterExternalNotifier("coded-error-test", func(
		_ context.Context, n *model.ExternalNotify, _ *notification.ExternalMessage,
	) error {
		return cosy.WrapErrorWithParams(notification.ErrInvalidNotifierField, "token", n.Config["token"]+" is revoked")
	})

	for _, runMode := range []string{gin.DebugMode, gin.ReleaseMode} {
		for _, test := range []struct {
			notifierType string
			config       map[string]string
			// want is a part of the log, and of the answer unless the release
			// mode replaces it.
			want    string
			isCoded bool
		}{
			{"bark", map[string]string{"device_key": token, "server_url": server.URL + "/" + pathKey}, "bark returned status code 403", false},
			{"bark", map[string]string{"device_key": token, "server_url": closed.URL + "/" + pathKey}, closed.URL, false},
			{"gotify", map[string]string{"url": server.URL + "/" + pathKey, "token": token}, "gotify returned status code 403", false},
			{"wecom", map[string]string{"webhook_url": closed.URL + "/send?key=" + pathKey}, "connection refused", false},
			{"mattermost", map[string]string{"url": closed.URL, "token": pathKey}, "connection refused", false},
			{"coded-error-test", map[string]string{"token": token}, " is revoked", true},
		} {
			t.Run(runMode+"/"+test.notifierType, func(t *testing.T) {
				cosysettings.ServerSettings.RunMode = runMode
				body, err := json.Marshal(gin.H{"type": test.notifierType, "language": "en", "config": test.config})
				require.NoError(t, err)
				response := externalNotifyRequest(router, http.MethodPost, "/external_notifies/test", string(body), secureSessionID)
				require.Equal(t, http.StatusInternalServerError, response.Code)
				answer := response.Body.String()
				if runMode == gin.DebugMode || test.isCoded {
					require.Contains(t, answer, test.want)
				} else {
					require.Contains(t, answer, "Server Error")
				}
				require.Eventually(t, func() bool { return strings.Contains(log.String(), test.want) }, 10*time.Second, 5*time.Millisecond)
				for _, secret := range []string{pathKey, token} {
					require.NotContains(t, answer, secret)
					require.NotContains(t, log.String(), secret)
				}
			})
		}
	}
}
