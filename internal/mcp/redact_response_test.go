package mcp

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
)

func redactText(t *testing.T, body string, redact func(any)) string {
	t.Helper()
	redacted, err := RedactedJSON(json.RawMessage(body), redact)
	require.NoError(t, err)
	encoded, err := json.Marshal(redacted)
	require.NoError(t, err)
	return string(encoded)
}

func TestRedactSettings(t *testing.T) {
	got := redactText(t, `{
		"http":{"http_proxy":"u:s3cret@p.example:3128","websocket_trusted_origins":["https://u:s3cret@a.example","https://b.example"]},
		"openai":{"base_url":"https://llm.example/v1?api-key=s3cret","model":"@cf/meta/llama"},
		"new_section":{"new_field":"https://u:s3cret@new.example","list":[{"x":"u:s3cret@new.example"}],"command":"curl https://u:s3cret@c.example/ -o x","proxied":"curl -x u:s3cret@p.example:3128 https://d.example"},
		"cert":{"email":"admin@example.com","renewal_interval":7},
		"nginx":{"reload_cmd":"nginx -s reload","host_systemd_unit_name":"nginx@main.service","host_address":"host:22"},
		"node":{"big":9007199254740993,"empty":"","none":null}
	}`, RedactSettings)
	assert.NotContains(t, got, "s3cret")
	for _, keep := range []string{
		`"https://a.example"`, `"https://b.example"`, `"https://llm.example"`, "@cf/meta/llama", `"https://new.example"`,
		"curl https://c.example -o x", " https://d.example", "admin@example.com", "nginx -s reload", "nginx@main.service", "host:22", "9007199254740993",
	} {
		assert.Contains(t, got, keep)
	}
}

func TestCatalogSourceView(t *testing.T) {
	const plain = "https://catalog.example/index.json"
	assert.Equal(t, plain, CatalogSourceView(plain))

	first := CatalogSourceView("https://u:s3cret-1@catalog.example/index.json")
	second := CatalogSourceView("https://u:s3cret-2@catalog.example/index.json")
	assert.NotEqual(t, first, second)
	assert.Equal(t, first, CatalogSourceView("https://u:s3cret-1@catalog.example/index.json"))
	for _, view := range []string{first, second, CatalogSourceView("https://catalog.example/#s3cret"), CatalogSourceView("https://%zz s3cret")} {
		assert.NotContains(t, view, "s3cret")
	}
	assert.Regexp(t, `^https://catalog\.example#[0-9a-f]{12}$`, first)
	assert.Regexp(t, `^`+settings.RedactedSensitiveValue+`#[0-9a-f]{12}$`, CatalogSourceView("https://%zz s3cret"))
}

func TestRedactCatalog(t *testing.T) {
	got := redactText(t, `{"plugins":[{
		"id":"com.example.a","source":"https://u:s3cret@c.example/index.json",
		"icon_url":"https://c.example/i.png?v=2","homepage_url":"https://u:s3cret@h.example/?tab=docs","readme_url":"https://c.example/r.md?sig=s3cret",
		"screenshots":[{"url":"https://c.example/s.png?v=3","dark_url":"https://u:s3cret@c.example/d.png"}],
		"releases":[{"version":"1.0.0","download_url":"https://u:s3cret@c.example/a.zip","downloads":{"any":{"url":"https://c.example/b.zip?sig=s3cret","sha256":"abc"}}}],
		"installable_release":{"download_url":"https://u:s3cret@c.example/a.zip"}
	}],"delisted":[{"id":"b","source":"https://u:s3cret@c.example/index.json"}],
	"sources":[{"url":"https://u:s3cret@c.example/index.json","catalog_icon":"https://c.example/c.png?v=4"}],"default":"https://o.example/index.json"}`, RedactCatalog)
	assert.NotContains(t, got, "s3cret")
	for _, keep := range []string{"i.png?v=2", "s.png?v=3", "c.png?v=4", "?tab=docs", `"sha256":"abc"`, `"default":"https://o.example/index.json"`} {
		assert.Contains(t, got, keep)
	}
	view := CatalogSourceView("https://u:s3cret@c.example/index.json")
	assert.Equal(t, 3, strings.Count(got, view), "the lists and the entries name the catalog alike")
	assert.Contains(t, redactText(t, `{"sources":["https://u:s3cret@c.example/index.json"]}`, RedactCatalog), view)
}

func TestRedactBackupEndpoint(t *testing.T) {
	for _, tc := range []struct{ endpoint, lastError, keep string }{
		{"https://u:s3cret@s3.example", "Endpoint: u:s3cret@s3.example is not valid", "is not valid"},
		{"https://u:s3cret@s3.example", `Put "https://u:s3cret@s3.example/a": EOF`, `Put "https://s3.example/a": EOF`},
		{"u:s3cret@s3.example", "Endpoint: u:s3cret@s3.example is not valid", "is not valid"},
		{"https://u:s3cret/x@s3.example", `parse "https://u:s3cret/x@s3.example": invalid port ":s3cret" after host`, invalidAddressText},
		{"https://s3.example", "access denied", "access denied"},
		{"", "", ""},
	} {
		endpoint, lastError := RedactBackupEndpoint(tc.endpoint, tc.lastError)
		assert.NotContains(t, endpoint+lastError, "s3cret")
		assert.Contains(t, lastError, tc.keep)
	}
}

func TestRedactURLsInError(t *testing.T) {
	plain := errors.New("connection refused")
	assert.Same(t, plain, RedactURLsInError(plain))

	coded := cosy.WrapErrorWithParams(cosy.NewErrorScope("plugin").New(55102, "source is unavailable: {0}"), `Get "https://s3cret@c.example": EOF`)
	var redacted *cosy.Error
	require.ErrorAs(t, RedactURLsInError(coded), &redacted)
	assert.Equal(t, int32(55102), redacted.Code)
	assert.Equal(t, "plugin", redacted.Scope)
	assert.NotContains(t, redacted.Error(), "s3cret")
	assert.Contains(t, redacted.Error(), "c.example")
	assert.Contains(t, coded.Error(), "s3cret", "the error itself is not changed")
}

func TestRedactEvent(t *testing.T) {
	notification := redactText(t, `{"title":"Plugin updates available","url":"https://ui.example/#/system","details":{
		"plugins":"A 1 -> 2","error":"Get \"https://s3cret@c.example\": EOF","updates":[{"id":"a","source":"https://u:s3cret@c.example/index.json"}]}}`, RedactEvent)
	assert.NotContains(t, notification, "s3cret")
	assert.Contains(t, notification, "https://ui.example/#/system")
	assert.Contains(t, notification, "A 1 -")

	progress := redactText(t, `{"plugin_id":"a","status":"error","message":"Get \"https://s3cret@c.example\": EOF"}`, RedactEvent)
	assert.NotContains(t, progress, "s3cret")
	assert.Contains(t, progress, "EOF")
	assert.Equal(t, "null", redactText(t, `null`, RedactEvent))
}

func TestStatusTextsFor(t *testing.T) {
	const text = `Get "https://u:MARK@feed.example/list": EOF`
	answer := map[string]any{"name": text, "id": uint64(1<<63 + 1), "items": []any{
		map[string]any{"last_message": text, "last": map[string]any{"message": text, "last_error": "timed out", "error": ""}},
	}}
	assert.Equal(t, answer, StatusTextsFor(false, answer))

	const short = `Get "https://feed.example": EOF`
	assert.Equal(t, map[string]any{"name": text, "id": json.Number("9223372036854775809"), "items": []any{
		map[string]any{"last_message": short, "last": map[string]any{"message": short, "last_error": "timed out", "error": ""}},
	}}, StatusTextsFor(true, answer))
	assert.Contains(t, answer["items"].([]any)[0].(map[string]any)["last_message"], "MARK", "the answer itself stays")
	assert.Nil(t, StatusTextsFor(true, make(chan int)))
}
