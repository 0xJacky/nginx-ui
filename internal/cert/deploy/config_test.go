package deploy

import (
	"context"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The config test source lists its kinds while iterating a map, so their order
// is not fixed; the runner kind test asserts membership, not the first entry.
const (
	configTestKind        = "plugin:test-config-secret"
	configAltKind         = "plugin:test-config-alt"
	configDynamicKind     = "plugin:test-config-dynamic"
	configPairSecretKind  = "plugin:test-config-pair"
	configUnservedKind    = "plugin:test-config-gone"
	configSecretSentinel  = settings.RedactedSensitiveValue
	configNonSecretZoneID = "zone_id"
)

// configSource serves the kinds of the redaction tests; a test can redefine
// the dynamic kind to simulate a plugin update.
type configSource struct {
	mu    sync.Mutex
	kinds map[string]TargetKind
}

func defaultConfigTestKinds() map[string]TargetKind {
	return map[string]TargetKind{
		configTestKind: {Kind: configTestKind, Name: "Config Secret", Fields: []KindField{
			{Key: configNonSecretZoneID, DisplayName: "Zone ID"},
			{Key: "api_token", DisplayName: "API token", Secret: true},
			{Key: "tags", DisplayName: "Tags"},
		}},
		configAltKind: {Kind: configAltKind, Name: "Config Alt", Fields: []KindField{
			{Key: configNonSecretZoneID, DisplayName: "Zone ID"},
			{Key: "api_token", DisplayName: "API token", Secret: true},
		}},
		configPairSecretKind: {Kind: configPairSecretKind, Name: "Config Pair", Fields: []KindField{
			{Key: configNonSecretZoneID, DisplayName: "Zone ID"},
			{Key: "token", DisplayName: "Token", Secret: true},
			{Key: "api_token", DisplayName: "API token", Secret: true},
		}},
		configDynamicKind: {Kind: configDynamicKind, Name: "Config Dynamic", Fields: []KindField{
			{Key: configNonSecretZoneID, DisplayName: "Zone ID"},
			{Key: "api_token", DisplayName: "API token", Secret: true},
		}},
	}
}

func (s *configSource) Kinds() []TargetKind {
	s.mu.Lock()
	defer s.mu.Unlock()
	kinds := make([]TargetKind, 0, len(s.kinds))
	for _, kind := range s.kinds {
		kinds = append(kinds, kind)
	}
	return kinds
}

func (*configSource) Validate(context.Context, string, map[string]string, *CertificateContext) error {
	return nil
}

func (*configSource) Push(context.Context, string, map[string]string, Certificate, bool) (string, error) {
	return "", nil
}

func (s *configSource) setKind(kind TargetKind) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kinds[kind.Kind] = kind
}

func (s *configSource) removeKind(kind string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.kinds, kind)
}

var registerConfigSource = sync.OnceValue(func() *configSource {
	source := &configSource{kinds: defaultConfigTestKinds()}
	RegisterSource(source)
	return source
})

// resetDynamicKind restores the dynamic kind after a test redefined it.
func resetDynamicKind(t *testing.T, source *configSource) {
	t.Helper()
	base := defaultConfigTestKinds()[configDynamicKind]
	t.Cleanup(func() { source.setKind(base) })
}

func TestDecodeConfigSecretKeys(t *testing.T) {
	keys, recorded := DecodeConfigSecretKeys("")
	assert.Nil(t, keys)
	assert.False(t, recorded, "empty metadata means nothing was recorded")

	keys, recorded = DecodeConfigSecretKeys("[]")
	assert.Empty(t, keys)
	assert.True(t, recorded, "an empty array records that no value is secret")

	keys, recorded = DecodeConfigSecretKeys(`["api_token","zone_id"]`)
	assert.Equal(t, []string{"api_token", "zone_id"}, keys)
	assert.True(t, recorded)

	for _, raw := range []string{"not json", "null", `{"api_token":true}`, "[1]"} {
		keys, recorded = DecodeConfigSecretKeys(raw)
		assert.Nil(t, keys, raw)
		assert.False(t, recorded, "malformed metadata fails closed")
	}
}

func TestEncodeConfigSecretKeys(t *testing.T) {
	assert.Equal(t, "[]", EncodeConfigSecretKeys(nil))
	assert.Equal(t, "[]", EncodeConfigSecretKeys([]string{}))

	encoded := EncodeConfigSecretKeys([]string{"zone_id", "api_token", "api_token"})
	assert.Equal(t, `["api_token","zone_id"]`, encoded)

	keys, recorded := DecodeConfigSecretKeys(encoded)
	require.True(t, recorded)
	assert.Equal(t, []string{"api_token", "zone_id"}, keys)

	assert.NotEmpty(t, EncodeConfigSecretKeys(nil), "the metadata column is never empty after a save")
}

func TestConfigSecretKeysOf(t *testing.T) {
	registerConfigSource()

	keys := ConfigSecretKeysOf(configTestKind, map[string]string{
		configNonSecretZoneID: "z",
		"api_token":           "tok",
		"empty":               "",
	})
	assert.Equal(t, []string{"api_token"}, keys, "a served non-secret value is readable and a secret one is recorded")

	keys = ConfigSecretKeysOf(configTestKind, map[string]string{"legacy_secret": "old"})
	assert.Equal(t, []string{"legacy_secret"}, keys, "an undeclared key is of unknown sensitivity")

	keys = ConfigSecretKeysOf(configUnservedKind, map[string]string{"api_secret": "tok", "empty": ""})
	assert.Equal(t, []string{"api_secret"}, keys, "an unserved kind records every non-empty value")

	keys = ConfigSecretKeysOf(configTestKind, nil)
	assert.Empty(t, keys)

	keys = ConfigSecretKeysOf(configTestKind, map[string]string{"api_token": ""})
	assert.Empty(t, keys, "an empty value is never recorded secret")
}

// TestStoredValueMaskedMatrix pins the redaction predicate: only a value that
// was recorded non-secret at save time and is still declared non-secret stays
// readable.
func TestStoredValueMaskedMatrix(t *testing.T) {
	registerConfigSource()
	zone := map[string]struct{}{}
	token := map[string]struct{}{"api_token": {}}

	tests := []struct {
		name     string
		kind     string
		set      map[string]struct{}
		recorded bool
		key      string
		value    string
		want     bool
	}{
		{name: "a legacy value is unknown and hides", kind: configTestKind, recorded: false, key: configNonSecretZoneID, value: "z", want: true},
		{name: "an empty value never hides", kind: configTestKind, recorded: false, key: "api_token", value: "", want: false},
		{name: "a recorded secret hides", kind: configTestKind, set: token, recorded: true, key: "api_token", value: "tok", want: true},
		{name: "a recorded non-secret declared non-secret reads", kind: configTestKind, set: zone, recorded: true, key: configNonSecretZoneID, value: "z", want: false},
		{name: "a secret field hides even when the key was not recorded", kind: configTestKind, set: zone, recorded: true, key: "api_token", value: "tok", want: true},
		{name: "an undeclared key hides", kind: configTestKind, set: zone, recorded: true, key: "legacy_secret", value: "old", want: true},
		{name: "an unserved kind hides every value", kind: configUnservedKind, set: zone, recorded: true, key: configNonSecretZoneID, value: "z", want: true},
		{name: "a value recorded secret stays hidden after a non-secret declaration", kind: configAltKind, set: token, recorded: true, key: "api_token", value: "tok", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, storedValueMasked(tt.kind, tt.set, tt.recorded, tt.key, tt.value))
		})
	}
}

func TestRedactConfig(t *testing.T) {
	registerConfigSource()

	tests := []struct {
		name     string
		kind     string
		config   map[string]string
		set      []string
		recorded bool
		want     map[string]string
	}{
		{
			name:   "nil stays nil",
			kind:   configTestKind,
			config: nil,
			want:   nil,
		},
		{
			name:     "a recorded save shows only declared non-secret values",
			kind:     configTestKind,
			config:   map[string]string{configNonSecretZoneID: "z", "api_token": "tok", "tags": "a"},
			set:      []string{"api_token"},
			recorded: true,
			want:     map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel, "tags": "a"},
		},
		{
			name:     "legacy metadata hides every non-empty value",
			kind:     configTestKind,
			config:   map[string]string{configNonSecretZoneID: "z", "api_token": "tok", "tags": ""},
			recorded: false,
			want:     map[string]string{configNonSecretZoneID: configSecretSentinel, "api_token": configSecretSentinel, "tags": ""},
		},
		{
			name:     "a value recorded secret hides after a non-secret declaration",
			kind:     configTestKind,
			config:   map[string]string{"api_token": "tok"},
			set:      []string{"api_token"},
			recorded: true,
			want:     map[string]string{"api_token": configSecretSentinel},
		},
		{
			name:     "a non-secret value recorded as secret hides",
			kind:     configTestKind,
			config:   map[string]string{configNonSecretZoneID: "z"},
			set:      []string{configNonSecretZoneID},
			recorded: true,
			want:     map[string]string{configNonSecretZoneID: configSecretSentinel},
		},
		{
			name:     "an undeclared key hides",
			kind:     configTestKind,
			config:   map[string]string{configNonSecretZoneID: "z", "legacy_secret": "old"},
			set:      []string{},
			recorded: true,
			want:     map[string]string{configNonSecretZoneID: "z", "legacy_secret": configSecretSentinel},
		},
		{
			name:     "an unserved kind hides every non-empty value",
			kind:     configUnservedKind,
			config:   map[string]string{"api_secret": "tok", "empty": ""},
			set:      []string{},
			recorded: true,
			want:     map[string]string{"api_secret": configSecretSentinel, "empty": ""},
		},
		{
			name:     "empty values stay empty",
			kind:     configTestKind,
			config:   map[string]string{configNonSecretZoneID: "", "api_token": ""},
			recorded: false,
			want:     map[string]string{configNonSecretZoneID: "", "api_token": ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, RedactConfig(tt.kind, tt.config, tt.set, tt.recorded))
		})
	}
}

func TestRedactedConfigField(t *testing.T) {
	_, ok := RedactedConfigField(nil)
	require.False(t, ok)
	_, ok = RedactedConfigField(map[string]string{configNonSecretZoneID: "z"})
	require.False(t, ok)

	field, ok := RedactedConfigField(map[string]string{
		configNonSecretZoneID: configSecretSentinel,
		"api_token":           configSecretSentinel,
	})
	require.True(t, ok)
	require.Equal(t, "api_token", field)
}

// storedPair is the stored configuration of a target whose two secrets were
// recorded when the values were saved.
func storedPair() map[string]string {
	return map[string]string{configNonSecretZoneID: "z", "token": "old-token", "api_token": "tok"}
}

func TestRestoreRedactedConfig(t *testing.T) {
	registerConfigSource()
	recordedPair := []string{"api_token", "token"}

	tests := []struct {
		name        string
		originKind  string
		updateKind  string
		originKeys  []string
		originSaved bool
		stored      map[string]string
		submitted   map[string]string
		want        map[string]string
		wantSecret  []string
		conflict    *ConfigRestoreConflict
	}{
		{
			name:        "a full typed submission records the declared secrets",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "changed", "api_token": "new"},
			want:        map[string]string{configNonSecretZoneID: "changed", "api_token": "new"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "a partial submission may not omit a masked stored value",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "changed"},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictKeyMismatch, Field: "api_token"},
		},
		{
			name:        "a typed undeclared key is rejected",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": "new", "extra": "typed"},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictUndeclaredField, Field: "extra"},
		},
		{
			name:        "an empty stored configuration accepts declared typed keys",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  nil,
			originSaved: true,
			stored:      nil,
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": "new"},
			want:        map[string]string{configNonSecretZoneID: "z", "api_token": "new"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "an empty stored configuration rejects a placeholder",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  nil,
			originSaved: true,
			stored:      nil,
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictPlaceholderInvalid, Placeholder: "api_token", Field: "api_token"},
		},
		{
			name:        "an empty stored and submitted configuration stays empty",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  nil,
			originSaved: true,
			stored:      nil,
			submitted:   nil,
			want:        map[string]string{},
			wantSecret:  nil,
		},
		{
			name:        "an untouched echo keeps the stored values",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel},
			want:        map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "a placeholder over an empty stored value is a no-op",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  nil,
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": ""},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel},
			want:        map[string]string{configNonSecretZoneID: "z", "api_token": ""},
			wantSecret:  nil,
		},
		{
			name:        "an explicit clear deletes the key and its metadata",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": ""},
			want:        map[string]string{configNonSecretZoneID: "z"},
			wantSecret:  nil,
		},
		{
			name:        "a placeholder beside an explicit clear keeps the other secret",
			originKind:  configPairSecretKind,
			updateKind:  configPairSecretKind,
			originKeys:  recordedPair,
			originSaved: true,
			stored:      storedPair(),
			submitted:   map[string]string{"token": configSecretSentinel, "api_token": ""},
			want:        map[string]string{"token": "old-token"},
			wantSecret:  []string{"token"},
		},
		{
			name:        "an explicit clear of an undeclared key is accepted",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token", "legacy_secret"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok", "legacy_secret": "old"},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel, "legacy_secret": ""},
			want:        map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "an explicit clear of an added key is a no-op",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{"api_token": "tok"},
			submitted:   map[string]string{"api_token": configSecretSentinel, "tags": ""},
			want:        map[string]string{"api_token": "tok"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "a changed non-secret value keeps the stored secret",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "changed", "api_token": configSecretSentinel},
			want:        map[string]string{configNonSecretZoneID: "changed", "api_token": "tok"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "multiple placeholders keep every stored secret",
			originKind:  configPairSecretKind,
			updateKind:  configPairSecretKind,
			originKeys:  recordedPair,
			originSaved: true,
			stored:      map[string]string{"token": "old-token", "api_token": "tok"},
			submitted:   map[string]string{"token": configSecretSentinel, "api_token": configSecretSentinel},
			want:        map[string]string{"token": "old-token", "api_token": "tok"},
			wantSecret:  []string{"api_token", "token"},
		},
		{
			name:        "a typed new secret beside a placeholder uses the new value",
			originKind:  configPairSecretKind,
			updateKind:  configPairSecretKind,
			originKeys:  recordedPair,
			originSaved: true,
			stored:      map[string]string{"token": "old-token", "api_token": "tok"},
			submitted:   map[string]string{"token": configSecretSentinel, "api_token": "new-token"},
			want:        map[string]string{"token": "old-token", "api_token": "new-token"},
			wantSecret:  []string{"api_token", "token"},
		},
		{
			name:        "a kind change with a placeholder needs every value entered again",
			originKind:  configTestKind,
			updateKind:  configAltKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictKindChanged, Placeholder: "api_token", Kind: configAltKind},
		},
		{
			name:        "a kind change without a placeholder is used as sent",
			originKind:  configTestKind,
			updateKind:  configAltKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "changed", "api_token": "new"},
			want:        map[string]string{configNonSecretZoneID: "changed", "api_token": "new"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "a kind change with an explicit clear stores no key",
			originKind:  configTestKind,
			updateKind:  configAltKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "changed", "api_token": ""},
			want:        map[string]string{configNonSecretZoneID: "changed"},
			wantSecret:  []string{},
		},
		{
			name:        "a kind change keeps a typed value beside an explicit clear",
			originKind:  configTestKind,
			updateKind:  configAltKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "", "api_token": "new"},
			want:        map[string]string{"api_token": "new"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "a non-secret field the form clears is removed while a placeholder keeps the secret",
			originKind:  configPairSecretKind,
			updateKind:  configPairSecretKind,
			originKeys:  recordedPair,
			originSaved: true,
			stored:      storedPair(),
			submitted:   map[string]string{"token": configSecretSentinel, "api_token": configSecretSentinel},
			want:        map[string]string{"token": "old-token", "api_token": "tok"},
			wantSecret:  []string{"api_token", "token"},
		},
		{
			name:        "a non-secret field the form adds is saved beside a placeholder",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{"api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel},
			want:        map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "an omitted stored secret is refused instead of deleted",
			originKind:  configPairSecretKind,
			updateKind:  configPairSecretKind,
			originKeys:  recordedPair,
			originSaved: true,
			stored:      map[string]string{"token": "old-token", "api_token": "tok"},
			submitted:   map[string]string{"token": configSecretSentinel},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictKeyMismatch, Placeholder: "token", Field: "api_token"},
		},
		{
			name:        "a typed secret the submission alone carries is added",
			originKind:  configPairSecretKind,
			updateKind:  configPairSecretKind,
			originKeys:  []string{"token"},
			originSaved: true,
			stored:      map[string]string{"token": "old-token"},
			submitted:   map[string]string{"token": configSecretSentinel, "api_token": "new-token"},
			want:        map[string]string{"token": "old-token", "api_token": "new-token"},
			wantSecret:  []string{"api_token", "token"},
		},
		{
			name:        "a placeholder the submission alone carries has no stored value",
			originKind:  configPairSecretKind,
			updateKind:  configPairSecretKind,
			originKeys:  []string{"token"},
			originSaved: true,
			stored:      map[string]string{"token": "old-token"},
			submitted:   map[string]string{"token": configSecretSentinel, "api_token": configSecretSentinel},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictPlaceholderInvalid, Placeholder: "api_token", Field: "api_token"},
		},
		{
			name:        "a placeholder key the kind does not declare is rejected when the submission alone carries it",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel, "extra": configSecretSentinel},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictUndeclaredField, Placeholder: "api_token", Field: "extra"},
		},
		{
			name:        "an omitted stored secret with an empty value is dropped",
			originKind:  configPairSecretKind,
			updateKind:  configPairSecretKind,
			originKeys:  []string{"token", "api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "token": "", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "z2", "api_token": configSecretSentinel},
			want:        map[string]string{configNonSecretZoneID: "z2", "api_token": "tok"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "a stored key the kind does not declare is dropped when the form leaves it out",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token", "legacy_secret"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok", "legacy_secret": "old"},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel},
			want:        map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			wantSecret:  []string{"api_token"},
		},
		{
			name:        "a guess for a key the schema does not declare is rejected without comparison",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token", "legacy_secret"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok", "legacy_secret": "old"},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel, "legacy_secret": "old"},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictUndeclaredField, Placeholder: "api_token", Field: "legacy_secret"},
		},
		{
			name:        "an echoed placeholder on an undeclared key keeps the stored legacy value",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token", "legacy_secret"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok", "legacy_secret": "old"},
			submitted:   map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel, "legacy_secret": configSecretSentinel},
			want:        map[string]string{configNonSecretZoneID: "z", "api_token": "tok", "legacy_secret": "old"},
			wantSecret:  []string{"api_token", "legacy_secret"},
		},
		{
			name:        "a placeholder in a non-secret field is rejected",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  []string{"api_token"},
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "tags": "a", "api_token": "tok"},
			submitted:   map[string]string{"tags": configSecretSentinel, "api_token": "new-token"},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictPlaceholderInvalid, Placeholder: "tags", Field: "tags"},
		},
		{
			name:        "the conflict names the first placeholder in key order",
			originKind:  configPairSecretKind,
			updateKind:  configPairSecretKind,
			originKeys:  recordedPair,
			originSaved: true,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{"api_token": configSecretSentinel, "zone_id": configSecretSentinel},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictPlaceholderInvalid, Placeholder: "api_token", Field: configNonSecretZoneID},
		},
		{
			name:        "the stored kind must still be served",
			originKind:  configUnservedKind,
			updateKind:  configUnservedKind,
			originKeys:  []string{"api_secret"},
			originSaved: true,
			stored:      map[string]string{"api_secret": "tok", "empty": ""},
			submitted:   map[string]string{"api_secret": configSecretSentinel, "empty": ""},
			conflict:    &ConfigRestoreConflict{Reason: RestoreConflictKindUnavailable, Placeholder: "api_secret", Kind: configUnservedKind},
		},
		{
			name:        "a legacy target keeps its stored values and records them all secret",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  nil,
			originSaved: false,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok", "tags": ""},
			submitted:   map[string]string{configNonSecretZoneID: configSecretSentinel, "api_token": configSecretSentinel, "tags": ""},
			want:        map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			wantSecret:  []string{"api_token", configNonSecretZoneID},
		},
		{
			name:        "a legacy read echo keeps even a formerly non-secret value hidden",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  nil,
			originSaved: false,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: configSecretSentinel, "api_token": configSecretSentinel},
			want:        map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			wantSecret:  []string{"api_token", configNonSecretZoneID},
		},
		{
			name:        "a legacy target lets the form type a visible replacement",
			originKind:  configTestKind,
			updateKind:  configTestKind,
			originKeys:  nil,
			originSaved: false,
			stored:      map[string]string{configNonSecretZoneID: "z", "api_token": "tok"},
			submitted:   map[string]string{configNonSecretZoneID: "new-zone", "api_token": configSecretSentinel},
			want:        map[string]string{configNonSecretZoneID: "new-zone", "api_token": "tok"},
			wantSecret:  []string{"api_token"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, secretKeys, conflict := RestoreRedactedConfig(tt.originKind, tt.updateKind,
				tt.originKeys, tt.originSaved, tt.stored, tt.submitted)
			if tt.conflict != nil {
				require.NotNil(t, conflict)
				assert.Equal(t, tt.conflict, conflict)
				assert.Nil(t, got)
				assert.Nil(t, secretKeys)
				return
			}
			require.Nil(t, conflict)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantSecret, secretKeys)
		})
	}

	// A typed secret is used as sent and never compared with the stored one;
	// an equal guess and a different guess behave identically.
	t.Run("a typed secret is never compared with the stored one", func(t *testing.T) {
		stored := map[string]string{"token": "old-token", "api_token": "tok"}
		for _, guess := range []string{"tok", "wrong"} {
			got, _, conflict := RestoreRedactedConfig(configPairSecretKind, configPairSecretKind,
				recordedPair, true, stored,
				map[string]string{"token": configSecretSentinel, "api_token": guess})
			assert.Nil(t, conflict)
			assert.Equal(t, map[string]string{"token": "old-token", "api_token": guess}, got)
		}
	})

	// A guess for a field that may not carry a submitted value is rejected
	// without comparing it with the stored one: both guesses behave alike.
	t.Run("an undeclared guess never confirms equality", func(t *testing.T) {
		stored := map[string]string{configNonSecretZoneID: "z", "api_token": "tok", "legacy_secret": "old"}
		for _, guess := range []string{"old", "wrong"} {
			got, _, conflict := RestoreRedactedConfig(configTestKind, configTestKind,
				[]string{"api_token", "legacy_secret"}, true, stored,
				map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel, "legacy_secret": guess})
			assert.Nil(t, got)
			assert.Equal(t, &ConfigRestoreConflict{Reason: RestoreConflictUndeclaredField, Placeholder: "api_token", Field: "legacy_secret"}, conflict)
		}
	})
}

func TestRedactTargetConfig(t *testing.T) {
	registerConfigSource()
	recorded := EncodeConfigSecretKeys([]string{"api_token"})

	tests := []struct {
		name   string
		target *model.CertDeployTarget
		want   map[string]string
	}{
		{
			name:   "nil target stays nil",
			target: nil,
			want:   nil,
		},
		{
			name:   "nil config stays nil",
			target: &model.CertDeployTarget{Kind: configTestKind, ConfigSecretKeys: recorded},
			want:   nil,
		},
		{
			name: "a recorded target redacts by its metadata",
			target: &model.CertDeployTarget{Kind: configTestKind, ConfigSecretKeys: recorded, Config: map[string]string{
				configNonSecretZoneID: "z", "api_token": "tok",
			}},
			want: map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel},
		},
		{
			name: "a legacy target hides every non-empty value",
			target: &model.CertDeployTarget{Kind: configTestKind, Config: map[string]string{
				configNonSecretZoneID: "z", "api_token": "tok", "empty": "",
			}},
			want: map[string]string{configNonSecretZoneID: configSecretSentinel, "api_token": configSecretSentinel, "empty": ""},
		},
		{
			name: "a malformed metadata hides every non-empty value",
			target: &model.CertDeployTarget{Kind: configTestKind, ConfigSecretKeys: "not json", Config: map[string]string{
				configNonSecretZoneID: "z", "api_token": "tok",
			}},
			want: map[string]string{configNonSecretZoneID: configSecretSentinel, "api_token": configSecretSentinel},
		},
		{
			name: "an unserved kind hides every non-empty value",
			target: &model.CertDeployTarget{Kind: configUnservedKind, ConfigSecretKeys: recorded, Config: map[string]string{
				"api_secret": "tok", "empty": "",
			}},
			want: map[string]string{"api_secret": configSecretSentinel, "empty": ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, RedactTargetConfig(tt.target))
		})
	}
}

// TestFormChangesDoNotForceReentry covers plugin updates that add, remove or
// retype a field: the recorded classification of existing values is kept, so
// a save that echoes their placeholders needs no re-entry.
func TestFormChangesDoNotForceReentry(t *testing.T) {
	source := registerConfigSource()
	resetDynamicKind(t, source)

	recorded := []string{"api_token"}
	stored := map[string]string{configNonSecretZoneID: "z", "api_token": "tok"}

	assertNoReentry := func(t *testing.T, kind TargetKind, submitted map[string]string) {
		t.Helper()
		source.setKind(kind)
		got, secretKeys, conflict := RestoreRedactedConfig(configDynamicKind, configDynamicKind,
			recorded, true, stored, submitted)
		require.Nil(t, conflict)
		assert.Equal(t, stored, got)
		assert.Equal(t, []string{"api_token"}, secretKeys)
	}

	// A field is added: the stored keys keep their classification.
	t.Run("a field is added", func(t *testing.T) {
		assertNoReentry(t, TargetKind{Kind: configDynamicKind, Name: "Config Dynamic", Fields: []KindField{
			{Key: configNonSecretZoneID},
			{Key: "api_token", Secret: true},
			{Key: "region"},
		}}, map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel})
	})

	// A field is removed: its stored key is dropped when the form leaves it
	// out, and nothing forces a re-entry.
	t.Run("a field is removed", func(t *testing.T) {
		source.setKind(TargetKind{Kind: configDynamicKind, Name: "Config Dynamic", Fields: []KindField{
			{Key: "api_token", Secret: true},
		}})
		got, secretKeys, conflict := RestoreRedactedConfig(configDynamicKind, configDynamicKind,
			recorded, true, stored, map[string]string{"api_token": configSecretSentinel})
		require.Nil(t, conflict)
		assert.Equal(t, map[string]string{"api_token": "tok"}, got)
		assert.Equal(t, []string{"api_token"}, secretKeys)
	})

	// A field is retyped: the type plays no part in the classification.
	t.Run("a field is retyped", func(t *testing.T) {
		assertNoReentry(t, TargetKind{Kind: configDynamicKind, Name: "Config Dynamic", Fields: []KindField{
			{Key: configNonSecretZoneID},
			{Key: "api_token", Type: "textarea", Secret: true},
		}}, map[string]string{configNonSecretZoneID: "z", "api_token": configSecretSentinel})
	})

	// A secret field reclassified non-secret stays masked: the key is in the
	// recorded secret set, so the echo keeps the value and keeps recording it.
	t.Run("a secret field reclassified non-secret stays masked", func(t *testing.T) {
		source.setKind(TargetKind{Kind: configDynamicKind, Name: "Config Dynamic", Fields: []KindField{
			{Key: configNonSecretZoneID},
			{Key: "api_token"},
		}})
		target := &model.CertDeployTarget{Kind: configDynamicKind, ConfigSecretKeys: EncodeConfigSecretKeys(recorded),
			Config: stored}
		redacted := RedactTargetConfig(target)
		assert.Equal(t, configSecretSentinel, redacted["api_token"], "the read must stay a placeholder")

		got, secretKeys, conflict := RestoreRedactedConfig(configDynamicKind, configDynamicKind,
			recorded, true, stored, redacted)
		require.Nil(t, conflict)
		assert.Equal(t, "tok", got["api_token"], "an echo keeps the stored plaintext")
		assert.Equal(t, []string{"api_token"}, secretKeys, "the key stays recorded secret")

		// Only a typed replacement drops the secret marking and becomes
		// visible as the new value.
		got, secretKeys, conflict = RestoreRedactedConfig(configDynamicKind, configDynamicKind,
			recorded, true, stored, map[string]string{configNonSecretZoneID: "z", "api_token": "replacement"})
		require.Nil(t, conflict)
		assert.Equal(t, "replacement", got["api_token"])
		assert.Empty(t, secretKeys)
		target.Config = got
		target.ConfigSecretKeys = EncodeConfigSecretKeys(secretKeys)
		assert.Equal(t, "replacement", RedactTargetConfig(target)["api_token"])
	})

	// A non-secret field reclassified secret masks immediately and the echo
	// records it secret.
	t.Run("a non-secret field reclassified secret masks", func(t *testing.T) {
		source.setKind(TargetKind{Kind: configDynamicKind, Name: "Config Dynamic", Fields: []KindField{
			{Key: configNonSecretZoneID, Secret: true},
			{Key: "api_token", Secret: true},
		}})
		readStored := map[string]string{configNonSecretZoneID: "z", "api_token": "tok"}
		target := &model.CertDeployTarget{Kind: configDynamicKind,
			ConfigSecretKeys: EncodeConfigSecretKeys([]string{"api_token"}), Config: readStored}
		redacted := RedactTargetConfig(target)
		assert.Equal(t, configSecretSentinel, redacted[configNonSecretZoneID])

		got, secretKeys, conflict := RestoreRedactedConfig(configDynamicKind, configDynamicKind,
			[]string{"api_token"}, true, readStored, redacted)
		require.Nil(t, conflict)
		assert.Equal(t, readStored, got)
		assert.Equal(t, []string{"api_token", configNonSecretZoneID}, secretKeys)
	})
}

// TestUnservedKindMasksEveryValue covers a target whose plugin is disabled:
// every non-empty value hides, an enabled-only change keeps the metadata, and
// a save waits until the kind is served again.
func TestUnservedKindMasksEveryValue(t *testing.T) {
	registerConfigSource()

	target := &model.CertDeployTarget{Kind: configUnservedKind,
		ConfigSecretKeys: `["api_token"]`,
		Config:           map[string]string{configNonSecretZoneID: "z", "api_token": "tok", "empty": ""}}
	redacted := RedactTargetConfig(target)
	assert.Equal(t, configSecretSentinel, redacted[configNonSecretZoneID])
	assert.Equal(t, configSecretSentinel, redacted["api_token"])
	assert.Equal(t, "", redacted["empty"])

	_, _, conflict := RestoreRedactedConfig(configUnservedKind, configUnservedKind,
		[]string{"api_token"}, true, target.Config, redacted)
	require.NotNil(t, conflict)
	assert.Equal(t, RestoreConflictKindUnavailable, conflict.Reason)
}
