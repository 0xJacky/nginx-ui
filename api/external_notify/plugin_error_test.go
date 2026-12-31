package external_notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/0xJacky/Nginx-UI/internal/plugin/capability"
	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy/logger"
	cosysettings "github.com/uozi-tech/cosy/settings"
)

const smsNotifierType = "plugin:sms-test"

// smsHost runs a plugin that offers one channel. Its answers are set by a test.
type smsHost struct {
	// enabled is false outside the tests that use the plugin, since a source
	// cannot be removed.
	enabled  bool
	startErr error
	answer   func(config map[string]string) error
}

func (h *smsHost) OwnerOf(_, code string) (string, bool) {
	return "io.github.example.sms", h.enabled && code == "sms-test"
}

func (h *smsHost) Acquire(context.Context, string) (jsonrpc.Caller, func(), error) {
	return h, func() {}, h.startErr
}

func (h *smsHost) NotifyChannels() []plugin.NotifyChannelEntry {
	if !h.enabled {
		return nil
	}
	return []plugin.NotifyChannelEntry{{PluginID: "io.github.example.sms", Channel: protocol.NotifyChannel{
		Code: "sms-test", Name: "SMS",
		Configuration: &protocol.ConfigurationSchema{Fields: []protocol.ConfigurationField{
			{Key: "region", DisplayName: "Region"},
			{Key: "token", DisplayName: "Token", Secret: true},
		}},
	}}}
}

func (h *smsHost) Call(_ context.Context, _ string, params, _ any) error {
	return h.answer(params.(protocol.NotifyValidateParams).Config)
}

func (*smsHost) Notify(context.Context, string, any) error { return nil }

var registerSMSHost = sync.OnceValue(func() *smsHost {
	host := &smsHost{}
	capability.RegisterNotify(host)
	return host
})

func enableSMSPlugin(t *testing.T) *smsHost {
	t.Helper()
	host := registerSMSHost()
	host.enabled, host.startErr = true, nil
	t.Cleanup(func() { host.enabled = false })
	return host
}

func invalidConfig(field, message string) error {
	return &protocol.Error{Code: protocol.CodeInvalidConfig, Message: message, Data: map[string]any{"field": field}}
}

// The answer of a plugin to a configuration goes to the user and to the log.
func TestPluginValidationErrorsHoldNoCredentials(t *testing.T) {
	const token, storedToken = "s3cr3t+t0ken/part", "0ld-T0ken&stored"
	var log *textLog
	gin.SetMode(gin.TestMode)
	host := enableSMSPlugin(t)
	setupExternalNotifyDB(t)
	admin := &model.User{Model: model.Model{ID: 105}, Name: "admin", Status: true, OTPSecret: []byte("enabled")}
	require.NoError(t, model.UseDB().Create(admin).Error)
	session := internaluser.SetSecureSessionID(admin.ID)
	router := newExternalNotifySecurityRouter(nil, nil, admin)
	previous := cosysettings.ServerSettings.RunMode
	t.Cleanup(func() { cosysettings.ServerSettings.RunMode = previous })

	save := func(t *testing.T, path string, body gin.H) *httptest.ResponseRecorder {
		t.Helper()
		content, err := json.Marshal(body)
		require.NoError(t, err)
		return externalNotifyRequest(router, http.MethodPost, path, string(content), session)
	}
	requireLog := func(t *testing.T, want string) {
		t.Helper()
		require.Eventually(t, func() bool { return strings.Contains(log.String(), want) }, 10*time.Second, 5*time.Millisecond)
	}
	requireNoCredential := func(t *testing.T, text string) {
		t.Helper()
		for _, secret := range []string{token, storedToken} {
			for _, form := range []string{secret, url.QueryEscape(secret)} {
				require.NotContains(t, text, form)
			}
		}
	}
	// requireRejected checks that the message names the field and has no secret.
	requireRejected := func(t *testing.T, response *httptest.ResponseRecorder, field, want string) {
		t.Helper()
		require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
		var answer struct {
			Code   int      `json:"code"`
			Params []string `json:"params"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &answer))
		require.Equal(t, 400004, answer.Code)
		require.Equal(t, []string{field, want}, answer.Params)
		requireLog(t, want)
		requireNoCredential(t, response.Body.String()+strings.Join(answer.Params, " ")+log.String())
	}
	stored := func(t *testing.T) string {
		t.Helper()
		record := &model.ExternalNotify{
			Type: smsNotifierType, Language: "en", Config: map[string]string{"region": "eu", "token": storedToken},
		}
		require.NoError(t, query.ExternalNotify.Create(record))
		return "/external_notifies/" + strconv.FormatUint(record.ID, 10)
	}
	const redacted = "__NGINX_UI_REDACTED__"

	for _, runMode := range []string{gin.DebugMode, gin.ReleaseMode} {
		t.Run(runMode, func(t *testing.T) {
			// Each mode has a log of its own, so it must write the lines itself.
			log = &textLog{}
			t.Cleanup(logger.RegisterDestination(logger.KindRuntime, log))
			cosysettings.ServerSettings.RunMode = runMode
			host.startErr = nil

			host.answer = func(config map[string]string) error {
				return invalidConfig("token", "create: key "+url.QueryEscape(config["token"])+" has expired")
			}
			requireRejected(t, save(t, "/external_notifies", gin.H{
				"type": smsNotifierType, "language": "en", "config": gin.H{"token": token},
			}), "token", "create: key "+redacted+" has expired")

			// The name of a field that was left out can be a part of a secret.
			host.answer = func(map[string]string) error { return invalidConfig("region", "choose a region") }
			requireRejected(t, save(t, "/external_notifies", gin.H{
				"type": smsNotifierType, "language": "en", "config": gin.H{"token": "region"},
			}), "region", "choose a "+redacted)

			// The plugin knows the stored value from the messages it sent.
			for name, submitted := range map[string]string{
				"changed": token, "empty": "", "masked": redacted, "start of the stored one": storedToken[:9],
			} {
				host.answer = func(map[string]string) error {
					return invalidConfig("token", name+": still using "+storedToken+", not this one")
				}
				requireRejected(t, save(t, stored(t), gin.H{"config": gin.H{"region": "eu", "token": submitted}}),
					"token", name+": still using "+redacted+", not this one")
			}

			// Without a config in the request the stored one is checked.
			host.answer = func(config map[string]string) error {
				return invalidConfig("token", "type only: "+config["token"]+" is blocked")
			}
			requireRejected(t, save(t, stored(t), gin.H{"type": smsNotifierType}), "token", "type only: "+redacted+" is blocked")

			// A plugin that cannot check the configuration does not stop the user.
			host.answer = func(config map[string]string) error {
				return &protocol.Error{Code: protocol.CodeInternalError, Message: "crashed on " + config["token"] + " and " + storedToken}
			}
			response := save(t, stored(t), gin.H{"config": gin.H{"token": token}})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			requireLog(t, "[plugin:io.github.example.sms] validate notify channel sms-test: crashed on "+redacted+" and "+redacted)

			host.startErr = errors.New("cannot start with " + storedToken)
			response = save(t, stored(t), gin.H{"config": gin.H{"token": token}})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			requireLog(t, "[plugin:io.github.example.sms] cannot validate notify channel sms-test: cannot start with "+redacted)
			requireNoCredential(t, log.String())
		})
	}
}

// Validation stays silent for a plugin that does not offer it.
func TestPluginWithoutValidationAcceptsTheConfig(t *testing.T) {
	host := enableSMSPlugin(t)
	host.answer = func(map[string]string) error {
		return &protocol.Error{Code: protocol.CodeMethodNotFound, Message: "unknown method"}
	}
	require.NoError(t, notification.ValidateExternalNotifierConfig(t.Context(), smsNotifierType, nil, nil))
}
