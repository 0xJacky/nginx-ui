package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/plugin/grpcbridge"
	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/internal/redact"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// A plugin knows its settings in every call. What it says is logged and shown
// to people who cannot read them.
func TestPluginMessagesHoldNoSecretSettings(t *testing.T) {
	const first, second = "f1rst+T0ken/x", "sec0nd&T0ken"
	configure := func(cfg *SupervisorConfig) {
		cfg.Manifest.SettingsSchema = &protocol.SettingsSchema{Settings: []protocol.SettingsField{
			{Key: "bucket", Type: "text"}, {Key: "token", Type: settingsTypeSecret},
		}}
		cfg.Settings = map[string]any{"bucket": "backups-2024", "token": first}
	}
	ctx := context.Background()

	t.Run("start", func(t *testing.T) {
		supervisor := newTestSupervisor(t, pluginModeLeakyStart, configure)
		err := supervisor.Start(ctx)
		require.ErrorIs(t, err, ErrPluginHandshake)
		require.Contains(t, err.Error(), "401 for "+settings.RedactedSensitiveValue)
		require.NotContains(t, supervisor.LastError().Error(), first)
	})

	t.Run("calls", func(t *testing.T) {
		supervisor := newTestSupervisor(t, pluginModeLeaky, configure)
		require.NoError(t, supervisor.Start(ctx))
		call := func() *protocol.Error {
			caller, release, err := supervisor.Acquire(ctx)
			require.NoError(t, err)
			defer release()
			perr, ok := jsonrpc.AsProtocolError(caller.Call(ctx, "leaky.call", nil, nil))
			require.True(t, ok)
			require.Equal(t, protocol.CodeInvalidConfig, perr.Code)
			require.Equal(t, map[string]any{"field": "token"}, perr.Data)
			return perr
		}
		require.Equal(t, "401 for "+settings.RedactedSensitiveValue, call().Message)

		// The plugin still knows the settings it had before.
		const both = "401 for " + settings.RedactedSensitiveValue + " " + settings.RedactedSensitiveValue
		err := supervisor.Configure(ctx, map[string]any{"token": second})
		require.ErrorIs(t, err, ErrRPC)
		require.EqualError(t, err, "plugin rpc error: "+both)
		require.Equal(t, both, call().Message)
		require.Error(t, supervisor.Configure(ctx, map[string]any{"token": "th1rdT0ken"}))
		require.Equal(t, both+" "+settings.RedactedSensitiveValue, call().Message)
	})
}

func TestSettingsRedactorKeepsTheReason(t *testing.T) {
	manifest := &protocol.Manifest{SettingsSchema: &protocol.SettingsSchema{Settings: []protocol.SettingsField{
		{Key: "bucket", Type: "text"}, {Key: "proxy", Type: "text"}, {Key: "retries", Type: "number"}, {Key: "token", Type: settingsTypeSecret},
	}}}
	redactor := newSettingsRedactor(manifest, map[string]any{
		"bucket": "backups-2024", "proxy": "http://me:pr0xyPass@proxy.example.com:3128", "retries": json.Number("3"), "token": "s3cr3tToken",
	})

	const reason = "PUT https://s3.example.com/backups-2024/a.zip?part=3: 503 after 3 retries\n\ttry again"
	require.Equal(t, reason, redactor.text(reason), "a message without a secret stays as it is")
	proxied := redactor.text("dial http://me:pr0xyPass@proxy.example.com:3128: refused")
	require.Contains(t, proxied, "proxy.example.com:3128")
	require.NotContains(t, proxied, "pr0xyPass")
	require.Equal(t, map[string]any{"field": "token"}, redactor.error(&protocol.Error{
		Code: 1, Data: map[string]any{"field": "token", "value": "s3cr3tToken"},
	}).(*protocol.Error).Data)

	// A secret of the call can start with one of the settings.
	more := redact.OfConfig([]redact.Field{{Key: "key", Secret: true}}, map[string]string{"key": "s3cr3tToken-prod"})
	err := redactor.error(&protocol.Error{Message: "401 for s3cr3tToken-prod"}, more)
	require.EqualError(t, err, "401 for "+settings.RedactedSensitiveValue)
	require.ErrorIs(t, redactor.error(ErrCallTimeout), ErrCallTimeout)
	require.NoError(t, redactor.error(nil))
}

func TestUnavailablePluginHoldsNoSecret(t *testing.T) {
	manifest := &protocol.Manifest{SettingsSchema: &protocol.SettingsSchema{Settings: []protocol.SettingsField{{Key: "token", Type: settingsTypeSecret}}}}
	redactor := newSettingsRedactor(manifest, map[string]any{"token": "s3cr3tToken"})
	harmless := fmt.Errorf("%w: connection refused", grpcbridge.ErrUnavailable)
	require.Equal(t, harmless, redactor.error(harmless))
	call := redact.OfConfig([]redact.Field{{Key: "key", Secret: true}}, map[string]string{"key": "c4llSecret"})
	require.Equal(t, grpcbridge.ErrUnavailable, redactor.error(fmt.Errorf("%w: 401 for c4llSecret", grpcbridge.ErrUnavailable), call))
	require.Equal(t, grpcbridge.ErrUnavailable, redactor.error(fmt.Errorf("%w: 401 for s3cr3tToken", grpcbridge.ErrUnavailable)))
}

// The stream of a log plugin is no call, but its error is logged as well.
func TestLogSinkErrorHoldsNoSecret(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	manifest := &protocol.Manifest{SettingsSchema: &protocol.SettingsSchema{Settings: []protocol.SettingsField{{Key: "token", Type: settingsTypeSecret}}}}
	sink := newLogSink("x", logSinkConfig{batchSize: 1, flushInterval: time.Second}, &logSinkCounters{},
		func(context.Context) (*grpcbridge.ClientStream, func(), error) {
			return nil, nil, &protocol.Error{Code: protocol.CodeInternalError, Message: "loki: 401 for s3cr3tToken"}
		}, nil, zap.New(core).Sugar())
	sink.redact = func(err error) error {
		return newSettingsRedactor(manifest, map[string]any{"token": "s3cr3tToken"}).error(err)
	}
	sink.start()
	t.Cleanup(sink.stop)
	sink.queue <- &protocol.LogSinkPushParams{}
	require.Eventually(t, func() bool { return logs.Len() > 0 }, 10*time.Second, time.Millisecond)
	require.Contains(t, logs.All()[0].Message, "loki: 401 for "+settings.RedactedSensitiveValue)
}
