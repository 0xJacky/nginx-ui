package cert

import (
	"encoding/json"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func decodeChallengeConfig(t *testing.T, text string) map[string]any {
	t.Helper()
	var config map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &config))
	return config
}

func TestMaskChallengeConfig(t *testing.T) {
	const m = `"` + settings.RedactedSensitiveValue + `"`
	for name, test := range map[string]struct{ config, want string }{
		"null":                      {`null`, `null`},
		"empty":                     {`{}`, `{}`},
		"official options":          {`{"credential_id":"7","disable_cname":true,"other":false}`, `{"credential_id":"7","disable_cname":true,"other":false}`},
		"numeric credential id":     {`{"credential_id":7}`, `{"credential_id":7}`},
		"scalars":                   {`{"pin":"1234","ttl":60,"empty":"","none":null}`, `{"pin":` + m + `,"ttl":` + m + `,"empty":` + m + `,"none":` + m + `}`},
		"nested":                    {`{"a":{"b":[{"c":"x","d":true},"y",[1]]}}`, `{"a":{"b":[{"c":` + m + `,"d":true},` + m + `,[` + m + `]]}}`},
		"nested credential id":      {`{"a":{"credential_id":"x"}}`, `{"a":{"credential_id":` + m + `}}`},
		"credential id as object":   {`{"credential_id":{"x":"y"}}`, `{"credential_id":{"x":` + m + `}}`},
		"credential id as an array": {`{"credential_id":["y"]}`, `{"credential_id":[` + m + `]}`},
	} {
		t.Run(name, func(t *testing.T) {
			config := decodeChallengeConfig(t, test.config)
			masked, err := json.Marshal(MaskChallengeConfig(config))
			require.NoError(t, err)
			require.JSONEq(t, test.want, string(masked))
			require.Equal(t, decodeChallengeConfig(t, test.config), config, "the original must stay as it is")
		})
	}
}

func TestValidateChallengeConfig(t *testing.T) {
	const m = `"` + settings.RedactedSensitiveValue + `"`
	for _, config := range []string{`null`, `{}`, `{"credential_id":"7","ttl":60,"a":[true,{"b":"c"}]}`} {
		require.NoError(t, ValidateChallengeConfig(decodeChallengeConfig(t, config)), config)
	}
	for _, config := range []string{`{"pin":` + m + `}`, `{"a":{"b":` + m + `}}`, `{"a":[1,{"b":[` + m + `]}]}`} {
		require.ErrorIs(t, ValidateChallengeConfig(decodeChallengeConfig(t, config)), ErrChallengeConfigMasked, config)
	}
}

func TestPersistCertDraftRefusesMaskedChallengeConfig(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Cert{}))
	model.Use(db)
	t.Cleanup(func() { model.Use(nil) })

	payload := &ConfigPayload{
		ServerName: []string{"example.com"}, ChallengeMethod: DNS01,
		ChallengeConfig: map[string]any{"pin": "1234"},
	}
	stored, err := PersistCertDraft("example.com", payload)
	require.NoError(t, err)

	payload.ChallengeConfig = MaskChallengeConfig(payload.ChallengeConfig)
	_, err = PersistCertDraft("example.com", payload)
	require.ErrorIs(t, err, ErrChallengeConfigMasked)

	var kept model.Cert
	require.NoError(t, db.First(&kept, stored.ID).Error)
	require.Equal(t, map[string]any{"pin": "1234"}, kept.ChallengeConfig)
}
