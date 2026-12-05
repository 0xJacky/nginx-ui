package plugin

import (
	"context"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEventsReachASubscribedRunningPlugin(t *testing.T) {
	usePluginProcesses(t, pluginModeNormal)
	m := newTestManager(t)
	ctx := context.Background()
	m.Start(ctx)

	manifest := pluginManifest("official.alpha")
	manifest.Events = []string{protocol.EventNginxReloaded}
	_, err := m.Install(ctx, buildTestPackage(t, manifest, nil), InstallOptions{Enable: true})
	require.NoError(t, err)

	event.Publish(event.Event{Type: event.TypeNginxReloaded, Data: map[string]any{"ok": true}})

	assert.Eventually(t, func() bool {
		return logsContain(supervisorOf(m, "official.alpha"), "event "+protocol.EventNginxReloaded)
	}, 10*time.Second, 20*time.Millisecond, "the plugin never received the event")

	// An event nobody subscribed to is not delivered.
	event.Publish(event.Event{Type: event.TypeSiteSaved})
	time.Sleep(100 * time.Millisecond)
	assert.False(t, logsContain(supervisorOf(m, "official.alpha"), "event "+protocol.EventSiteSaved))
}

func TestEventsAreDroppedWhenTheQueueIsFull(t *testing.T) {
	m := newTestManager(t)

	manifest := pluginManifest("official.alpha")
	manifest.Events = []string{protocol.EventNginxReloaded}
	item := &entry{
		id:         "official.alpha",
		manifest:   manifest,
		state:      StateRunning,
		supervisor: NewSupervisor(SupervisorConfig{PluginID: "official.alpha"}),
		// A queue nobody drains is the state the counter exists for.
		events: make(chan protocol.EventNotification, 1),
	}
	m.mu.Lock()
	m.entries[item.id] = item
	m.mu.Unlock()

	m.dispatchEvent(event.Event{Type: event.TypeNginxReloaded})
	assert.Equal(t, int64(0), item.dropped.Load())

	m.dispatchEvent(event.Event{Type: event.TypeNginxReloaded})
	assert.Equal(t, int64(1), item.dropped.Load())

	info := m.infoOf(item)
	assert.Equal(t, int64(1), info.DroppedEvents)
}

// site.deleted and site.renamed follow the rules of site.saved: the manifest
// subscription alone decides who receives them, and they carry names only.
func TestSiteDeletedAndRenamedReachOnlySubscribedRunningPlugins(t *testing.T) {
	m := newTestManager(t)

	addEntry := func(id string, state State, events ...string) *entry {
		manifest := pluginManifest(id)
		manifest.Events = events
		item := &entry{
			id:         id,
			manifest:   manifest,
			state:      state,
			supervisor: NewSupervisor(SupervisorConfig{PluginID: id}),
			// Nothing drains the queue, so the test reads what was enqueued.
			events: make(chan protocol.EventNotification, 8),
		}
		m.mu.Lock()
		m.entries[item.id] = item
		m.mu.Unlock()
		return item
	}

	subscribed := addEntry("official.subscribed", StateRunning, protocol.EventSiteDeleted, protocol.EventSiteRenamed)
	// A plugin that only follows saves must not start receiving the new events.
	savedOnly := addEntry("official.saved-only", StateRunning, protocol.EventSiteSaved)
	unsubscribed := addEntry("official.unsubscribed", StateRunning)
	stopped := addEntry("official.stopped", StateStopped, protocol.EventSiteDeleted, protocol.EventSiteRenamed)

	unsubscribe := event.Subscribe(m.dispatchEvent)
	t.Cleanup(unsubscribe)

	event.PublishSiteDeleted("example.com")
	event.PublishSiteRenamed("old.example.com", "new.example.com")

	require.Len(t, subscribed.events, 2)
	deleted := <-subscribed.events
	assert.Equal(t, protocol.EventSiteDeleted, deleted.Type)
	assert.Equal(t, map[string]any{"name": "example.com"}, deleted.Data)
	renamed := <-subscribed.events
	assert.Equal(t, protocol.EventSiteRenamed, renamed.Type)
	assert.Equal(t, map[string]any{"old_name": "old.example.com", "new_name": "new.example.com"}, renamed.Data)

	assert.Empty(t, savedOnly.events)
	assert.Empty(t, unsubscribed.events)
	assert.Empty(t, stopped.events)
	assert.Equal(t, int64(0), subscribed.dropped.Load())

	// Same gate as site.saved: no permission on top of the subscription.
	assert.Equal(t, eventPermission(protocol.EventSiteSaved), eventPermission(protocol.EventSiteDeleted))
	assert.Equal(t, eventPermission(protocol.EventSiteSaved), eventPermission(protocol.EventSiteRenamed))
}

// The bus types and the protocol names are two constants for one string. A
// mismatch would publish an event no manifest can subscribe to.
func TestSiteEventNamesMatchTheBusTypes(t *testing.T) {
	assert.Equal(t, string(event.TypeSiteDeleted), protocol.EventSiteDeleted)
	assert.Equal(t, string(event.TypeSiteRenamed), protocol.EventSiteRenamed)
}

func TestCronDefinitionUnderstandsBothSyntaxes(t *testing.T) {
	definition, err := cronDefinition("@every 10m")
	require.NoError(t, err)
	assert.NotNil(t, definition)

	definition, err = cronDefinition("*/5 * * * *")
	require.NoError(t, err)
	assert.NotNil(t, definition)

	_, err = cronDefinition("")
	assert.Error(t, err)
	_, err = cronDefinition("@every nonsense")
	assert.Error(t, err)
	// Sub-second periods would turn a task into a busy loop.
	_, err = cronDefinition("@every 500ms")
	assert.Error(t, err)
	_, err = cronDefinition("* * * *")
	assert.Error(t, err)
}
