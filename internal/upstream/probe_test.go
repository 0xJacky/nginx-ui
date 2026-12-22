package upstream

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/probe"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const testProbeKind = "plugin:upstream-test"

// fakeProbe answers testProbeKind with run and records its requests.
type fakeProbe struct {
	mu       sync.Mutex
	requests []probe.Request
	run      func() (probe.Outcome, error)
}

func (f *fakeProbe) ProbeKinds() []probe.Kind { return []probe.Kind{{Kind: testProbeKind}} }

func (f *fakeProbe) Probe(_ context.Context, _ string, req probe.Request) (probe.Outcome, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.mu.Unlock()
	return f.run()
}

func (f *fakeProbe) calls() []probe.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]probe.Request(nil), f.requests...)
}

func setupProbeTest(t *testing.T, run func() (probe.Outcome, error)) (*Service, *gorm.DB, *fakeProbe) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.UpstreamConfig{}))
	originalDB, originalEnabled := model.UseDB(), settings.UpstreamCheckSettings.Enabled
	model.Use(db)
	settings.UpstreamCheckSettings.Enabled = true

	service := GetUpstreamService()
	service.ClearTargets()
	service.InvalidateDisabledSocketsCache()
	source := &fakeProbe{run: run}
	unregister := probe.RegisterSource(source)
	t.Cleanup(func() {
		unregister()
		service.ClearTargets()
		service.InvalidateDisabledSocketsCache()
		model.Use(originalDB)
		settings.UpstreamCheckSettings.Enabled = originalEnabled
	})
	return service, db, source
}

func scan(t *testing.T, content string) {
	t.Helper()
	require.NoError(t, ScanConfig("/etc/nginx/conf.d/probe.conf", []byte(content)))
}

func TestPluginProbeReplacesTheConnectOfOneServer(t *testing.T) {
	service, db, source := setupProbeTest(t, func() (probe.Outcome, error) {
		return probe.Outcome{Status: probe.Down, Message: "login refused"}, nil
	})
	// Both servers accept a connection, so only the probe can call one down.
	listeners := make([]net.Listener, 2)
	for i := range listeners {
		var err error
		listeners[i], err = net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		defer listeners[i].Close()
	}
	probed, plain := listeners[0].Addr().String(), listeners[1].Addr().String()
	require.NoError(t, db.Create(&model.UpstreamConfig{
		Socket: probed, Enabled: true, ProbeKind: testProbeKind, ProbeConfig: map[string]string{"user": "monitor"}, ProbeTimeout: 3,
	}).Error)

	content := "upstream app { server " + probed + "; server " + plain + "; }\nserver { location / { proxy_pass http://app; } }"
	scan(t, content)
	service.PerformAvailabilityTest()
	require.Eventually(t, func() bool { return service.GetAvailabilityMap()[probed] != nil }, 5*time.Second, 10*time.Millisecond)

	results := service.GetAvailabilityMap()
	assert.Equal(t, &Status{ProbeKind: testProbeKind, Message: "login refused"}, results[probed])
	assert.True(t, results[plain].Online)
	assert.Empty(t, results[plain].ProbeKind)
	require.Len(t, source.calls(), 1)
	assert.Equal(t, probe.Request{Target: "http://" + probed, Config: map[string]string{"user": "monitor"}, Timeout: 3 * time.Second}, source.calls()[0])

	// The next sweep keeps the result until the probe is due again.
	service.PerformAvailabilityTest()
	assert.Equal(t, results[probed], service.GetAvailabilityMap()[probed])
	assert.Len(t, source.calls(), 1)

	// Going back to the built-in check forgets the result of the probe.
	require.NoError(t, db.Model(&model.UpstreamConfig{}).Where("socket = ?", probed).Update("probe_kind", "").Error)
	service.ProbeConfigChanged(probed)
	require.Eventually(t, func() bool {
		status := service.GetAvailabilityMap()[probed]
		return status != nil && status.Online && status.ProbeKind == ""
	}, 5*time.Second, 10*time.Millisecond)
}

func TestSlowProbeDoesNotDelayOtherServers(t *testing.T) {
	release := make(chan struct{})
	service, db, source := setupProbeTest(t, func() (probe.Outcome, error) {
		<-release
		return probe.Outcome{Status: probe.Degraded, Latency: 7 * time.Millisecond, Message: "one replica is missing"}, nil
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	require.NoError(t, db.Create(&model.UpstreamConfig{Socket: "10.255.255.1:5432", Enabled: true, ProbeKind: testProbeKind}).Error)
	scan(t, "upstream app { server 10.255.255.1:5432; server "+listener.Addr().String()+"; }")

	service.PerformAvailabilityTest()
	assert.True(t, service.GetAvailabilityMap()[listener.Addr().String()].Online)
	assert.NotContains(t, service.GetAvailabilityMap(), "10.255.255.1:5432")

	// It is not started a second time while it runs.
	service.PerformAvailabilityTest()
	close(release)
	require.Eventually(t, func() bool { return service.GetAvailabilityMap()["10.255.255.1:5432"] != nil }, 5*time.Second, 10*time.Millisecond)
	assert.Len(t, source.calls(), 1)
	assert.Equal(t, &Status{Online: true, Latency: 7, ProbeKind: testProbeKind, Message: "one replica is missing"},
		service.GetAvailabilityMap()["10.255.255.1:5432"])
}

// The result of a probe that finishes after its server was removed is dropped.
func TestProbeOfARemovedServerIsDropped(t *testing.T) {
	release, done := make(chan struct{}), make(chan struct{})
	service, db, _ := setupProbeTest(t, func() (probe.Outcome, error) {
		defer close(done)
		<-release
		return probe.Outcome{Status: probe.Up}, nil
	})
	require.NoError(t, db.Create(&model.UpstreamConfig{Socket: "10.0.0.9:80", Enabled: true, ProbeKind: testProbeKind}).Error)
	scan(t, "upstream app { server 10.0.0.9:80; }")
	service.PerformAvailabilityTest()
	service.ClearTargets()
	close(release)
	<-done
	assert.Never(t, func() bool { return len(service.GetAvailabilityMap()) > 0 }, 100*time.Millisecond, 10*time.Millisecond)
}

func TestProbeStatusMapping(t *testing.T) {
	assert.Equal(t, &Status{ProbeKind: "k", Online: true, Latency: 2.5}, probeStatus("k", probe.Outcome{Status: probe.Up, Latency: 2500 * time.Microsecond}, nil))
	assert.Equal(t, &Status{ProbeKind: "k", CheckFailed: true, Message: "plugin is gone"}, probeStatus("k", probe.Outcome{}, errors.New("plugin is gone")))
	assert.True(t, probeStatus("k", probe.Outcome{Status: "maybe"}, nil).CheckFailed)
}

func TestProbeTarget(t *testing.T) {
	for want, target := range map[string]ProxyTarget{
		"https://10.0.0.1:8443":  {Host: "10.0.0.1", Port: "8443", Scheme: "https"},
		"tcp://db.internal:5432": {Host: "db.internal", Port: "5432"},
		"http://[::1]:80":        {Host: "::1", Port: "80", Scheme: "http"},
		"unix:/run/app.sock":     parseServerAddress("unix:/run/app.sock", "upstream", nil),
	} {
		assert.Equal(t, want, ProbeTarget(target))
	}
}

func TestProbeSettingsApply(t *testing.T) {
	stored := model.UpstreamConfig{ProbeKind: testProbeKind, ProbeConfig: map[string]string{"password": "secret"}, ProbeInterval: 30}

	kept := stored
	require.NoError(t, (&ProbeSettings{Kind: testProbeKind, Interval: 120}).Apply(&kept))
	assert.Equal(t, "secret", kept.ProbeConfig["password"])
	assert.Equal(t, 120, kept.ProbeInterval)

	other := stored
	require.NoError(t, (&ProbeSettings{Kind: "plugin:other"}).Apply(&other))
	assert.Empty(t, other.ProbeConfig, "the values belong to the form of the previous kind")

	builtin := stored
	require.NoError(t, (&ProbeSettings{Kind: probe.KindHTTP}).Apply(&builtin))
	assert.Equal(t, model.UpstreamConfig{}, builtin)

	for _, invalid := range []ProbeSettings{
		{Kind: "Not Valid"},
		{Kind: testProbeKind, Interval: 5},
		{Kind: testProbeKind, Timeout: 61},
		{Kind: testProbeKind, Config: map[string]string{"password": settings.RedactedSensitiveValue}},
	} {
		assert.Error(t, invalid.Apply(&stored))
	}
}
