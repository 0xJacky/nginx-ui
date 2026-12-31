package notification

import (
	"context"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The override gets every message instead of the notifier: a test message as
// well as a real one, whatever the type.
func TestSendOverrideReplacesEveryNotifier(t *testing.T) {
	var sent, overridden []string
	record := func(list *[]string) ExternalNotifierHandlerFunc {
		return func(_ context.Context, n *model.ExternalNotify, _ *ExternalMessage) error {
			*list = append(*list, n.Type)
			return nil
		}
	}
	SetSendOverride(record(&overridden))
	t.Cleanup(func() { SetSendOverride(nil) })
	// Both are registered after the override.
	registerTestNotifier(t, "added-later", record(&sent))
	withNotifierSource(t, &handlerSource{
		fakeSource: fakeSource{channels: []ExternalNotifierChannel{{Type: "plugin:mychat"}}},
		handler:    record(&sent),
	})

	types := append(registeredNotifierTypes(), "plugin:mychat")
	require.Contains(t, types, "added-later")
	sendAll := func() {
		for i, notifierType := range types {
			testMessage().sendToChannel(t.Context(), testRecord(uint64(i+1), notifierType, "", nil))
			require.NoError(t, SendTestMessageContext(t.Context(), notifierType, "en", nil))
		}
	}
	sendAll()
	assert.Empty(t, sent)
	var want []string
	for _, notifierType := range types {
		want = append(want, notifierType, notifierType)
	}
	assert.Equal(t, want, overridden)

	SetSendOverride(nil)
	overridden, types = nil, []string{"added-later", "plugin:mychat"}
	sendAll()
	assert.Equal(t, []string{"added-later", "added-later", "plugin:mychat", "plugin:mychat"}, sent)
	assert.Empty(t, overridden)
}
