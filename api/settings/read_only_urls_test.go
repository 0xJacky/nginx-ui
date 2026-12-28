package settings

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// answeredSettings are the sections of the settings answer.
func answeredSettings() map[string]any {
	sections := settingsSectionSources()
	sections["listener"] = appsettings.ListenerSettings
	sections["database"] = appsettings.DatabaseSettings
	sections["webauthn"] = appsettings.WebAuthnSettings
	return sections
}

// settingsWithoutURL cannot hold a URL: two choose how Nginx is reached, one
// is a fixed choice, and one is answered as an absolute path.
var settingsWithoutURL = map[string]bool{
	"nginx.host_mode":      true,
	"nginx.container_name": true,
	"openai.provider":      true,
	"plugin.dir":           true,
}

// fillSettings stores value in every text field of the settings answer.
func fillSettings(t *testing.T, value string) {
	t.Helper()
	for name, section := range answeredSettings() {
		target := reflect.ValueOf(section).Elem()
		previous := reflect.New(target.Type()).Elem()
		previous.Set(target)
		t.Cleanup(func() { target.Set(previous) })
		for i := range target.NumField() {
			if !settingsWithoutURL[name+"."+jsonFieldName(target.Type().Field(i))] {
				fillText(target.Field(i), value)
			}
		}
	}
}

// fillText stores value in every text a setting of any type can hold.
func fillText(target reflect.Value, value string) {
	switch target.Kind() {
	case reflect.String:
		target.SetString(value)
	case reflect.Pointer:
		if !target.IsNil() || holdsText(target.Type().Elem()) {
			target.Set(reflect.New(target.Type().Elem()))
			fillText(target.Elem(), value)
		}
	case reflect.Struct:
		for i := range target.NumField() {
			if target.Type().Field(i).IsExported() {
				fillText(target.Field(i), value)
			}
		}
	case reflect.Slice:
		if holdsText(target.Type().Elem()) {
			target.Set(reflect.MakeSlice(target.Type(), 2, 2))
			fillText(target.Index(0), value)
			fillText(target.Index(1), value)
		}
	case reflect.Map:
		if target.Type().Key().Kind() == reflect.String && holdsText(target.Type().Elem()) {
			item := reflect.New(target.Type().Elem()).Elem()
			fillText(item, value)
			target.Set(reflect.MakeMap(target.Type()))
			target.SetMapIndex(reflect.ValueOf("key").Convert(target.Type().Key()), item)
		}
	case reflect.Interface:
		target.Set(reflect.ValueOf(value))
	}
}

func holdsText(target reflect.Type) bool {
	switch target.Kind() {
	case reflect.String, reflect.Struct, reflect.Interface:
		return true
	case reflect.Pointer, reflect.Slice, reflect.Map:
		return holdsText(target.Elem())
	}
	return false
}

func TestFillTextReachesEveryType(t *testing.T) {
	type record struct{ URL string }
	var target struct {
		Text    string
		List    []string
		Map     map[string]string
		Records []record
		Nested  map[string][]*record
		Any     any
		Number  int
		Numbers []int
	}
	fillText(reflect.ValueOf(&target).Elem(), "x")
	encoded, err := json.Marshal(target)
	require.NoError(t, err)
	assert.JSONEq(t, `{"Text":"x","List":["x","x"],"Map":{"key":"x"},"Records":[{"URL":"x"},{"URL":"x"}],
		"Nested":{"key":[{"URL":"x"},{"URL":"x"}]},"Any":"x","Number":0,"Numbers":null}`, string(encoded))
}

func getSettingsAs(t *testing.T, scopes ...string) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/settings", nil)
	if len(scopes) > 0 {
		c.Set(internalmcp.ServiceTokenPrincipalKey, &internalmcp.ServiceTokenPrincipal{Scopes: scopes})
	}
	GetSettings(c)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	return recorder.Body.String()
}

// eachText calls visit with the path and the value of every text in an answer.
func eachText(decoded any, path string, visit func(path, text string)) {
	switch value := decoded.(type) {
	case map[string]any:
		for key, item := range value {
			eachText(item, strings.TrimPrefix(path+"."+key, "."), visit)
		}
	case []any:
		for _, item := range value {
			eachText(item, path, visit)
		}
	case string:
		visit(path, value)
	}
}

// Every text field of the answer that can hold a URL is filled with one that
// carries a password. A field or a section added later is caught here: it either
// reaches the read-only caller with the password, or is not filled at all.
func TestReadOnlyCallersGetSettingsWithoutURLPasswords(t *testing.T) {
	const mark = "MARK-password"
	for _, form := range []string{
		"http://user:%s@proxy.example:3128",
		"user:%s@proxy.example:3128",
		"http://%s@proxy.example",
		"http://user:p%%40%s%%2F@proxy.example",
		"http://user:p@/%s@proxy.example",
		"http://user:pa/%s@proxy.example",
		"https://proxy.example/path?token=%s",
		"https://mirror.example/https://%s@proxy.example/path",
	} {
		t.Run(form, func(t *testing.T) {
			fillSettings(t, fmt.Sprintf(form, mark))

			full := getSettingsAs(t)
			var decoded map[string]any
			require.NoError(t, json.Unmarshal([]byte(full), &decoded))
			eachText(decoded, "", func(path, text string) {
				assert.True(t, settingsWithoutURL[path] || text == appsettings.RedactedSensitiveValue || strings.Contains(text, mark),
					"%s is not filled: add its section to answeredSettings, or the field to settingsWithoutURL if it cannot hold a URL", path)
			})
			assert.Equal(t, full, getSettingsAs(t, model.APITokenScopeWrite))

			redacted := getSettingsAs(t, model.APITokenScopeRead)
			var redactedFields map[string]map[string]any
			require.NoError(t, json.Unmarshal([]byte(redacted), &redactedFields))
			for section, fields := range redactedFields {
				eachText(fields, section, func(path, text string) {
					assert.NotContains(t, text, mark, path)
				})
			}
			for section, fields := range decoded {
				for field := range fields.(map[string]any) {
					assert.Contains(t, redactedFields[section], field, section)
				}
			}
		})
	}
}

func TestReadOnlyCallersGetPlainSettingsUnchanged(t *testing.T) {
	previous := *appsettings.HTTPSettings
	t.Cleanup(func() { *appsettings.HTTPSettings = previous })
	appsettings.HTTPSettings.HTTPProxy = "http://proxy.example:3128"
	appsettings.HTTPSettings.GithubProxy = "https://mirror.example/"
	assert.JSONEq(t, getSettingsAs(t), getSettingsAs(t, model.APITokenScopeRead))
}

// A client that writes back what it read keeps the stored addresses and the
// token that is bound to them.
func TestSettingsReadBackKeepURLPasswords(t *testing.T) {
	previous := *appsettings.OpenAISettings
	t.Cleanup(func() { *appsettings.OpenAISettings = previous })
	appsettings.OpenAISettings.BaseUrl = "https://user:base-password@llm.example/v1"
	appsettings.OpenAISettings.Proxy = "http://user:proxy-password@proxy.example:3128"
	appsettings.OpenAISettings.Token = "stored-token"

	for _, scopes := range [][]string{nil, {model.APITokenScopeWrite}} {
		var answer struct {
			Openai appsettings.OpenAI `json:"openai"`
		}
		require.NoError(t, json.Unmarshal([]byte(getSettingsAs(t, scopes...)), &answer))
		assert.Equal(t, appsettings.OpenAISettings.BaseUrl, answer.Openai.BaseUrl)
		assert.Equal(t, appsettings.OpenAISettings.Proxy, answer.Openai.Proxy)
		openAISection.restore(&answer.Openai)
		assert.Equal(t, "stored-token", answer.Openai.Token)
	}
}
