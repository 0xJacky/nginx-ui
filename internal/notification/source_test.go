package notification

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSource serves the notifier types it was built with.
type fakeSource struct {
	channels []ExternalNotifierChannel
	rejects  error

	mu   sync.Mutex
	sent []string
}

func (s *fakeSource) Channels() []ExternalNotifierChannel { return s.channels }

func (s *fakeSource) Handler(notifierType string) (ExternalNotifierHandlerFunc, bool) {
	for _, channel := range s.channels {
		if channel.Type != notifierType {
			continue
		}
		return func(_ context.Context, n *model.ExternalNotify, msg *ExternalMessage) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.sent = append(s.sent, n.Type+":"+msg.GetTitle(n.Language))
			return nil
		}, true
	}
	return nil, false
}

func (s *fakeSource) Validate(_ context.Context, notifierType string, _ map[string]string) error {
	for _, channel := range s.channels {
		if channel.Type == notifierType {
			return s.rejects
		}
	}
	return nil
}

// withNotifierSource registers a source for one test only.
func withNotifierSource(t *testing.T, source ExternalNotifierSource) {
	t.Helper()
	externalNotifierSourcesMutex.Lock()
	previous := externalNotifierSources
	externalNotifierSources = append(append([]ExternalNotifierSource(nil), previous...), source)
	externalNotifierSourcesMutex.Unlock()
	t.Cleanup(func() {
		externalNotifierSourcesMutex.Lock()
		externalNotifierSources = previous
		externalNotifierSourcesMutex.Unlock()
	})
}

func TestSourceNotifierIsUsedForUnknownTypes(t *testing.T) {
	withTranslationDict(t, nil)
	source := &fakeSource{channels: []ExternalNotifierChannel{{Type: "plugin:mychat", Name: "MyChat"}}}
	withNotifierSource(t, source)

	msg := &ExternalMessage{Notification: &model.Notification{Title: "Hello"}}
	if err := msg.SendWithConfigContext(t.Context(), "plugin:mychat", "en", map[string]string{"k": "v"}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(source.sent) != 1 || source.sent[0] != "plugin:mychat:Hello" {
		t.Fatalf("sent = %v", source.sent)
	}

	err := msg.SendWithConfigContext(t.Context(), "plugin:gone", "en", nil)
	if !errors.Is(err, ErrNotifierNotFound) {
		t.Fatalf("err = %v, want ErrNotifierNotFound", err)
	}
}

func TestBuiltinNotifierShadowsASource(t *testing.T) {
	source := &fakeSource{channels: []ExternalNotifierChannel{
		{Type: "bark", Name: "Fake Bark"},
		{Type: "plugin:b", Name: "B"},
		{Type: "plugin:a", Name: "A"},
	}}
	withNotifierSource(t, source)

	channels := ExternalNotifierChannels()
	if len(channels) != 2 || channels[0].Type != "plugin:a" || channels[1].Type != "plugin:b" {
		t.Fatalf("channels = %+v", channels)
	}
	if channels[0].Fields == nil {
		t.Fatal("fields must be an empty list, not null")
	}

	handler, err := externalNotifierHandler(&model.ExternalNotify{Type: "bark"})
	if err != nil || handler == nil {
		t.Fatalf("bark handler = %v, %v", handler, err)
	}
	source.rejects = errors.New("rejected")
	if err = ValidateExternalNotifierConfig(t.Context(), "bark", nil, nil); err != nil {
		t.Fatalf("a built-in type must not reach the source: %v", err)
	}
}

func TestValidateExternalNotifierConfigAsksTheSource(t *testing.T) {
	rejected := errors.New("webhook_url is required")
	withNotifierSource(t, &fakeSource{
		channels: []ExternalNotifierChannel{{Type: "plugin:mychat", Name: "MyChat"}},
		rejects:  rejected,
	})

	if err := ValidateExternalNotifierConfig(t.Context(), "plugin:mychat", nil, nil); err == nil || err.Error() != rejected.Error() {
		t.Fatalf("err = %v, want the text of the source error", err)
	}
	if err := ValidateExternalNotifierConfig(t.Context(), "plugin:other", nil, nil); err != nil {
		t.Fatalf("an unknown type has no validator: %v", err)
	}
}

// The first source that rejects a configuration decides, and one that cannot
// check it leaves the decision to the next.
func TestUncheckedConfigIsAccepted(t *testing.T) {
	recorder := recordLog(t)
	channels := []ExternalNotifierChannel{{
		Type: "plugin:mychat", Fields: []ExternalNotifierField{{Key: "token", Secret: true}},
	}}
	source := &fakeSource{channels: channels, rejects: &UncheckedConfigError{
		Action: "check of mychat", Err: errors.New("crashed on " + testToken),
	}}
	withNotifierSource(t, source)
	config := map[string]string{"token": testToken}

	require.NoError(t, ValidateExternalNotifierConfig(t.Context(), "plugin:mychat", config, nil))
	entry := waitForEntries(t, recorder, 1)[0]
	assert.Contains(t, entry, "check of mychat: crashed on __NGINX_UI_REDACTED__")
	requireNoSecret(t, entry, testToken)

	withNotifierSource(t, &fakeSource{channels: channels, rejects: errors.New("token " + testToken + " is too short")})
	err := ValidateExternalNotifierConfig(t.Context(), "plugin:mychat", config, nil)
	assert.EqualError(t, err, "token __NGINX_UI_REDACTED__ is too short")
	requireSafeTestError(t, err, []string{testToken})
}
