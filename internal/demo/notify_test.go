package demo

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// builtinNotifierTypes reads the types internal/notification registers from its
// source, so a new one is part of the test without a change here.
func builtinNotifierTypes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "notification", "*.go"))
	require.NoError(t, err)

	call := regexp.MustCompile(`(?m)^\s+RegisterExternalNotifier\(("[^"]+")?`)
	var types []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, err := os.ReadFile(file)
		require.NoError(t, err)
		for _, match := range call.FindAllStringSubmatch(string(source), -1) {
			require.NotEmpty(t, match[1], "%s registers a type this test cannot read", file)
			types = append(types, strings.Trim(match[1], `"`))
		}
	}
	require.Contains(t, types, "email")
	require.Contains(t, types, "wecom")
	return types
}

// chatSource serves one notifier type the way plugins do. It serves nothing
// without a handler, since a source cannot be removed.
type chatSource struct {
	handler notification.ExternalNotifierHandlerFunc
}

var registerChatSource = sync.OnceValue(func() *chatSource {
	source := &chatSource{}
	notification.RegisterExternalNotifierSource(source)
	return source
})

func (s *chatSource) Channels() []notification.ExternalNotifierChannel {
	if s.handler == nil {
		return nil
	}
	return []notification.ExternalNotifierChannel{{Type: "plugin:demo-chat", Name: "Chat"}}
}

func (s *chatSource) Handler(notifierType string) (notification.ExternalNotifierHandlerFunc, bool) {
	return s.handler, s.handler != nil && notifierType == "plugin:demo-chat"
}

func (*chatSource) Validate(context.Context, string, map[string]string) error { return nil }

// Every notifier refuses an empty configuration before it opens a connection,
// so an error here means that a real one was called.
func TestNotifierStubsCoverEveryType(t *testing.T) {
	var sent []string
	record := func(_ context.Context, n *model.ExternalNotify, _ *notification.ExternalMessage) error {
		sent = append(sent, n.Type)
		return nil
	}
	source := registerChatSource()
	source.handler = record
	t.Cleanup(func() { source.handler = nil })
	send := func(notifierType string) error {
		return notification.SendTestMessageContext(t.Context(), notifierType, "en", map[string]string{})
	}

	// Another test may have installed the stubs.
	notification.SetSendOverride(nil)
	t.Cleanup(func() { notification.SetSendOverride(nil) })
	builtin := builtinNotifierTypes(t)
	for _, notifierType := range builtin {
		require.Error(t, send(notifierType), "%s must be real until the stubs are installed", notifierType)
	}
	require.NoError(t, send("plugin:demo-chat"))
	require.Equal(t, []string{"plugin:demo-chat"}, sent)
	sent = nil

	installNotifierStubs()
	notification.RegisterExternalNotifier("added-later", record)

	for _, notifierType := range append(builtin, "added-later", "plugin:demo-chat") {
		assert.NoError(t, send(notifierType), notifierType)
	}
	assert.Empty(t, sent)
}

func TestInstallIncludesTheNotifierStubs(t *testing.T) {
	var names []string
	for _, o := range overrides() {
		names = append(names, o.name)
	}
	assert.Contains(t, names, "external-notifiers")
}
