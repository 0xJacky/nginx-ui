package external_notify

import (
	"context"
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
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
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
