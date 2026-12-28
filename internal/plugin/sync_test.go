package plugin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/analytic"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/go-resty/resty/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// fakeSyncNode is a child node exposing the plugin endpoints the syncer drives.
type fakeSyncNode struct {
	server *httptest.Server

	mu sync.Mutex
	// inventory is what GET /api/plugins answers.
	inventory []Info
	// apiVersions is what GET /api/plugins/spec advertises.
	apiVersions []int
	// marketplaceStatus lets a test simulate an offline catalog.
	marketplaceStatus int
	// platform is what GET /api/plugins/spec reports, empty for an older node.
	platform string

	uploaded     []byte
	uploadEnable string
	uploadAuthor string
	uploadCalls  int
	marketCalls  int
	enableCalls  []string
	// replaceFlags records replace_conflicts of the enable, marketplace
	// install and upload calls, in call order.
	replaceFlags  []string
	disableCalls  []string
	channelCalls  []string
	settingsCalls []map[string]any
}

func newFakeSyncNode(t *testing.T) *fakeSyncNode {
	t.Helper()

	node := &fakeSyncNode{
		inventory:         []Info{},
		apiVersions:       []int{protocol.APIVersion},
		marketplaceStatus: http.StatusNotFound,
	}
	mux := http.NewServeMux()

	mux.HandleFunc("/api/plugins/spec", func(w http.ResponseWriter, _ *http.Request) {
		node.mu.Lock()
		spec := Spec{APIVersions: node.apiVersions, WebappAPIVersion: protocol.APIVersion, Platform: node.platform}
		node.mu.Unlock()
		writeSyncJSON(w, spec)
	})

	mux.HandleFunc("/api/plugins/marketplace/install", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ReplaceConflicts bool `json:"replace_conflicts"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		node.mu.Lock()
		node.replaceFlags = append(node.replaceFlags, "market:"+boolText(body.ReplaceConflicts))
		node.marketCalls++
		status := node.marketplaceStatus
		node.mu.Unlock()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{}`))
	})

	mux.HandleFunc("/api/plugins", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			node.mu.Lock()
			inventory := append([]Info(nil), node.inventory...)
			node.mu.Unlock()
			writeSyncJSON(w, inventory)
			return
		}

		file, _, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		payload, err := io.ReadAll(file)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		node.mu.Lock()
		node.uploadCalls++
		node.uploaded = payload
		node.uploadEnable = r.FormValue("enable")
		node.uploadAuthor = r.FormValue("author_public_key")
		node.replaceFlags = append(node.replaceFlags, "upload:"+r.FormValue("replace_conflicts"))
		node.mu.Unlock()
		writeSyncJSON(w, Info{})
	})

	mux.HandleFunc("/api/plugins/", func(w http.ResponseWriter, r *http.Request) {
		id, action := splitSyncPluginPath(r.URL.Path)
		node.mu.Lock()
		defer node.mu.Unlock()
		switch action {
		case "enable":
			var body struct {
				ReplaceConflicts bool `json:"replace_conflicts"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			node.replaceFlags = append(node.replaceFlags, "enable:"+boolText(body.ReplaceConflicts))
			node.enableCalls = append(node.enableCalls, id)
		case "disable":
			node.disableCalls = append(node.disableCalls, id)
		case "channel":
			var body struct {
				Channel string `json:"channel"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			node.channelCalls = append(node.channelCalls, id+":"+body.Channel)
		case "settings":
			var body struct {
				Settings map[string]any `json:"settings"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			node.settingsCalls = append(node.settingsCalls, body.Settings)
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeSyncJSON(w, map[string]any{})
	})

	node.server = httptest.NewServer(mux)
	t.Cleanup(node.server.Close)
	return node
}

func writeSyncJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

// splitSyncPluginPath reads "/api/plugins/<id>/<action>".
func splitSyncPluginPath(path string) (string, string) {
	rest := path[len("/api/plugins/"):]
	for index := len(rest) - 1; index >= 0; index-- {
		if rest[index] == '/' {
			return rest[:index], rest[index+1:]
		}
	}
	return rest, ""
}

// useFakeSyncCluster points the syncer at plain HTTP clients and at a fixed node
// status snapshot, so no cluster credentials and no monitor are needed.
func useFakeSyncCluster(t *testing.T, online map[uint64]bool) {
	t.Helper()

	previousClient := nodeRestyClient
	nodeRestyClient = func(_ *model.Node) *resty.Client { return resty.New() }

	previousStatus := nodeStatusSnapshot
	nodeStatusSnapshot = func() analytic.TNodeMap {
		snapshot := analytic.TNodeMap{}
		for id, up := range online {
			snapshot[id] = &analytic.Node{NodeStat: analytic.NodeStat{Status: up}}
		}
		return snapshot
	}

	t.Cleanup(func() {
		nodeRestyClient = previousClient
		nodeStatusSnapshot = previousStatus
	})
}

// setupSyncTestDB wires a database that also knows about nodes.
func setupSyncTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Plugin{}, &model.PluginKV{}, &model.Node{}))
	model.Use(db)
	query.Init(db)
	t.Cleanup(func() { model.Use(nil) })
	return db
}

// newSyncTestManager returns a manager and its syncer, both rooted in a fresh
// directory and database.
func newSyncTestManager(t *testing.T) (*Manager, *Syncer) {
	t.Helper()
	setupSyncTestDB(t)
	useDeveloperMode(t, true)
	m := newManager(t.TempDir())
	m.offline = true
	require.NoError(t, m.discover(context.Background()))
	t.Cleanup(func() { m.Stop(context.Background()) })
	return m, m.Syncer()
}

// webappOnlyManifest describes a plugin that spawns no process.
func webappOnlyManifest(id, version string) *protocol.Manifest {
	return &protocol.Manifest{
		ID:         id,
		Name:       id,
		Version:    version,
		APIVersion: protocol.APIVersion,
		Webapp:     &protocol.ManifestWebapp{BundlePath: "webapp/main.js"},
		SettingsSchema: &protocol.SettingsSchema{
			Settings: []protocol.SettingsField{
				{Key: "endpoint", Type: "text", DisplayName: "Endpoint"},
				{Key: "token", Type: "secret", DisplayName: "Token"},
			},
		},
	}
}

// installSyncTestPlugin packs and installs a process free plugin.
func installSyncTestPlugin(t *testing.T, m *Manager, id, version string, enable bool) {
	t.Helper()
	archive := buildTestPackage(t, webappOnlyManifest(id, version), map[string]string{
		"webapp/main.js": "export default {}",
	})
	_, err := m.Install(context.Background(), archive, InstallOptions{Enable: enable})
	require.NoError(t, err)
}

// addNode stores an enabled node pointing at the fake server.
func addSyncTestNode(t *testing.T, name, url string, acceptPluginSync bool) *model.Node {
	t.Helper()
	node := &model.Node{Name: name, URL: url, Enabled: true, AcceptPluginSync: acceptPluginSync}
	require.NoError(t, model.UseDB().Create(node).Error)
	// The column default is true, so opting out has to be written back.
	require.NoError(t, model.UseDB().Model(node).
		Update("accept_plugin_sync", acceptPluginSync).Error)
	node.AcceptPluginSync = acceptPluginSync
	return node
}

func TestKeepArchiveStoresTheInstalledPackage(t *testing.T) {
	m, _ := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", false)

	path, ok := m.ArchivePath("official.alpha")
	require.True(t, ok)
	assert.Equal(t, "official.alpha-1.0.0.tar.gz", filepath.Base(path))

	// An upgrade replaces the kept package instead of piling versions up.
	installSyncTestPlugin(t, m, "official.alpha", "1.1.0", false)
	path, ok = m.ArchivePath("official.alpha")
	require.True(t, ok)
	assert.Equal(t, "official.alpha-1.1.0.tar.gz", filepath.Base(path))

	entries, err := os.ReadDir(m.archivesDir())
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}

func TestArchivePathTellsHyphenatedSiblingsApart(t *testing.T) {
	m, _ := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", false)
	installSyncTestPlugin(t, m, "official.alpha-extra", "2.0.0", false)

	path, ok := m.ArchivePath("official.alpha")
	require.True(t, ok)
	assert.Equal(t, "official.alpha-1.0.0.tar.gz", filepath.Base(path))
	path, ok = m.ArchivePath("official.alpha-extra")
	require.True(t, ok)
	assert.Equal(t, "official.alpha-extra-2.0.0.tar.gz", filepath.Base(path))

	// Upgrading one plugin leaves the package of its sibling alone.
	installSyncTestPlugin(t, m, "official.alpha", "1.1.0", false)
	_, ok = m.ArchivePath("official.alpha-extra")
	assert.True(t, ok)
	entries, err := os.ReadDir(m.archivesDir())
	require.NoError(t, err)
	assert.Len(t, entries, 2)
}

func TestEnsureArchiveBuildsOneWhenNoneWasKept(t *testing.T) {
	m, _ := newSyncTestManager(t)
	// A plugin dropped into the directory by hand never goes through Install.
	writePluginDir(t, filepath.Join(m.Dir(), "official.copied"), webappOnlyManifest("official.copied", "2.0.0"))
	require.NoError(t, m.discover(context.Background()))

	_, ok := m.ArchivePath("official.copied")
	require.False(t, ok)

	archive, cleanup, err := m.EnsureArchive("official.copied")
	defer cleanup()
	require.NoError(t, err)

	manifest, err := ExtractPackage(archive, filepath.Join(t.TempDir(), "payload"))
	require.NoError(t, err)
	assert.Equal(t, "official.copied", manifest.ID)
	assert.Equal(t, "2.0.0", manifest.Version)
}

func TestSyncPluginUploadsThePackageWhenTheMarketplaceIsUnavailable(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)

	fake := newFakeSyncNode(t)
	node := addSyncTestNode(t, "node-a", fake.server.URL, true)
	useFakeSyncCluster(t, map[uint64]bool{node.ID: true})

	results, err := syncer.SyncPlugin(context.Background(), "official.alpha", nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.True(t, results[0].Success)
	assert.Equal(t, SyncStateInSync, results[0].State)
	assert.Equal(t, []string{"installed"}, results[0].Actions)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	assert.Equal(t, 1, fake.marketCalls)
	assert.Equal(t, 1, fake.uploadCalls)
	assert.Equal(t, "true", fake.uploadEnable)
	assert.Equal(t, []string{"market:true", "upload:true"}, fake.replaceFlags)
	assert.NotEmpty(t, fake.uploaded)
	// An unsigned package has no author key to hand on.
	assert.Empty(t, fake.uploadAuthor)
}

func TestSyncPluginPushesTheAuthorKeyOfACommunityPackage(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	authorPublic, author := newSigningKey(t)
	authorKey := encodeKey(t, authorPublic)

	// The controller installed the package from a catalog entry naming the
	// author key, which the node does not have.
	archive := buildSignedTestPackage(t, webappOnlyManifest("com.example.community", "1.0.0"),
		map[string]string{"webapp/main.js": "export default {}"}, &author)
	info, err := m.Install(context.Background(), archive, InstallOptions{Enable: true, AuthorPublicKey: authorKey})
	require.NoError(t, err)
	require.Equal(t, TrustCommunity, info.Trust)

	fake := newFakeSyncNode(t)
	node := addSyncTestNode(t, "node-a", fake.server.URL, true)
	useFakeSyncCluster(t, map[uint64]bool{node.ID: true})

	results, err := syncer.SyncPlugin(context.Background(), "com.example.community", nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.True(t, results[0].Success, results[0].Error)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	assert.Equal(t, 1, fake.uploadCalls)
	// The node gets the key the install recorded, without surrounding whitespace.
	assert.Equal(t, strings.TrimSpace(authorKey), fake.uploadAuthor)
}

func TestSyncPluginRefusesToPushAWithdrawnVersion(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	server := newCatalogServer(t)
	useMarketplace(t, server.catalogURL())
	authorPublic, author := newSigningKey(t)
	authorKey := encodeKey(t, authorPublic)

	archive := buildSignedTestPackage(t, webappOnlyManifest("com.example.community", "1.0.0"),
		map[string]string{"webapp/main.js": "export default {}"}, &author)
	_, err := m.Install(context.Background(), archive, InstallOptions{Enable: true, AuthorPublicKey: authorKey})
	require.NoError(t, err)
	// The catalog revoked the key that signed the installed version.
	server.publish(t, marketplaceManifest("com.example.community", "1.0.0"), &author, func(entry *CatalogEntry, _ *CatalogRelease) {
		entry.AuthorPublicKey = authorKey
		entry.RevokedSigners = []string{keyID(&author)}
	})

	fake := newFakeSyncNode(t)
	node := addSyncTestNode(t, "node-a", fake.server.URL, true)
	useFakeSyncCluster(t, map[uint64]bool{node.ID: true})

	results, err := syncer.SyncPlugin(context.Background(), "com.example.community", nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.False(t, results[0].Success)
	assert.Contains(t, results[0].Error, "withdrawn")

	fake.mu.Lock()
	defer fake.mu.Unlock()
	assert.Equal(t, 0, fake.uploadCalls)
}

func TestSyncPluginPrefersTheMarketplace(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)

	fake := newFakeSyncNode(t)
	fake.marketplaceStatus = http.StatusOK
	node := addSyncTestNode(t, "node-a", fake.server.URL, true)
	useFakeSyncCluster(t, map[uint64]bool{node.ID: true})

	results, err := syncer.SyncPlugin(context.Background(), "official.alpha", nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.True(t, results[0].Success)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	assert.Equal(t, 1, fake.marketCalls)
	assert.Equal(t, 0, fake.uploadCalls)
}

func TestSyncPluginAlignsEnabledStateAndPushesSettings(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)
	require.NoError(t, m.SaveSettings(context.Background(), "official.alpha", map[string]any{
		"endpoint": "https://plugin.example",
		"token":    "s3cret",
	}))
	require.NoError(t, m.setSyncPolicy(context.Background(), "official.alpha",
		model.PluginSyncPolicyAuto, nil, true))

	fake := newFakeSyncNode(t)
	fake.inventory = []Info{{ID: "official.alpha", Version: "1.0.0", Enabled: false}}
	node := addSyncTestNode(t, "node-a", fake.server.URL, true)
	useFakeSyncCluster(t, map[uint64]bool{node.ID: true})

	results, err := syncer.SyncPlugin(context.Background(), "official.alpha", nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.True(t, results[0].Success)
	assert.Equal(t, []string{"enabled", "settings"}, results[0].Actions)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	assert.Equal(t, 0, fake.uploadCalls)
	assert.Equal(t, []string{"official.alpha"}, fake.enableCalls)
	// The main node decides what runs, so the node replaces conflicts.
	assert.Equal(t, []string{"enable:true"}, fake.replaceFlags)
	require.Len(t, fake.settingsCalls, 1)
	// Secrets are read from the row, not through the redacting API.
	assert.Equal(t, "s3cret", fake.settingsCalls[0]["token"])
}

func TestSyncPluginAlignsTheFollowedChannel(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)
	_, err := m.SetChannel(context.Background(), "official.alpha", ChannelBeta)
	require.NoError(t, err)

	fake := newFakeSyncNode(t)
	fake.inventory = []Info{{ID: "official.alpha", Version: "1.0.0", Enabled: true, FollowedChannel: ChannelStable}}
	node := addSyncTestNode(t, "node-a", fake.server.URL, true)
	useFakeSyncCluster(t, map[uint64]bool{node.ID: true})

	results, err := syncer.SyncPlugin(context.Background(), "official.alpha", nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.True(t, results[0].Success)
	assert.Equal(t, []string{"channel"}, results[0].Actions)
	fake.mu.Lock()
	assert.Equal(t, []string{"official.alpha:beta"}, fake.channelCalls)
	fake.mu.Unlock()

	// A node that reports no channel predates channels and is left alone.
	fake.mu.Lock()
	fake.channelCalls = nil
	fake.inventory = []Info{{ID: "official.alpha", Version: "1.0.0", Enabled: true}}
	fake.mu.Unlock()
	results, err = syncer.SyncPlugin(context.Background(), "official.alpha", nil)
	require.NoError(t, err)
	assert.Empty(t, results[0].Actions)
	fake.mu.Lock()
	assert.Empty(t, fake.channelCalls)
	fake.mu.Unlock()
}

func TestReconcilePushesSettingsOnlyWhenTheyChange(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	ctx := context.Background()
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)
	require.NoError(t, m.SaveSettings(ctx, "official.alpha", map[string]any{"endpoint": "https://plugin.example"}))
	require.NoError(t, m.setSyncPolicy(ctx, "official.alpha", model.PluginSyncPolicyAuto, nil, true))

	fake := newFakeSyncNode(t)
	fake.inventory = []Info{{ID: "official.alpha", Version: "1.0.0", Enabled: true}}
	node := addSyncTestNode(t, "node-a", fake.server.URL, true)
	useFakeSyncCluster(t, map[uint64]bool{node.ID: true})

	// A background pass pushes once and then leaves the node alone.
	for range 2 {
		results, err := syncer.syncPlugin(ctx, "official.alpha", nil, false)
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.True(t, results[0].Success)
	}
	fake.mu.Lock()
	assert.Len(t, fake.settingsCalls, 1)
	fake.mu.Unlock()

	// Changed settings are pushed again, and a manual run always pushes.
	require.NoError(t, m.SaveSettings(ctx, "official.alpha", map[string]any{"endpoint": "https://other.example"}))
	_, err := syncer.syncPlugin(ctx, "official.alpha", nil, false)
	require.NoError(t, err)
	_, err = syncer.SyncPlugin(ctx, "official.alpha", nil)
	require.NoError(t, err)
	fake.mu.Lock()
	assert.Len(t, fake.settingsCalls, 3)
	assert.Equal(t, "https://other.example", fake.settingsCalls[1]["endpoint"])
	fake.mu.Unlock()
}

func TestReconcileRepeatsAnOldSettingsPush(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	ctx := context.Background()
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)
	require.NoError(t, m.SaveSettings(ctx, "official.alpha", map[string]any{"endpoint": "https://plugin.example"}))
	require.NoError(t, m.setSyncPolicy(ctx, "official.alpha", model.PluginSyncPolicyAuto, nil, true))

	fake := newFakeSyncNode(t)
	fake.inventory = []Info{{ID: "official.alpha", Version: "1.0.0", Enabled: true}}
	node := addSyncTestNode(t, "node-a", fake.server.URL, true)
	useFakeSyncCluster(t, map[uint64]bool{node.ID: true})

	reconcile := func() {
		t.Helper()
		results, err := syncer.syncPlugin(ctx, "official.alpha", nil, false)
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.True(t, results[0].Success)
	}
	settingsCalls := func() []map[string]any {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return append([]map[string]any(nil), fake.settingsCalls...)
	}

	// A recent push is trusted.
	reconcile()
	reconcile()
	assert.Len(t, settingsCalls(), 1)

	// A zero interval makes every earlier push old, so the unchanged settings
	// go out again and repair whatever the node holds.
	previous := settingsRepushInterval
	settingsRepushInterval = 0
	t.Cleanup(func() { settingsRepushInterval = previous })

	reconcile()
	calls := settingsCalls()
	require.Len(t, calls, 2)
	assert.Equal(t, "https://plugin.example", calls[1]["endpoint"])
}

func TestSyncPluginSkipsAnOptedOutNode(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)

	fake := newFakeSyncNode(t)
	node := addSyncTestNode(t, "node-a", fake.server.URL, false)
	useFakeSyncCluster(t, map[uint64]bool{node.ID: true})

	results, err := syncer.SyncPlugin(context.Background(), "official.alpha", nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, SyncStateOptedOut, results[0].State)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	assert.Equal(t, 0, fake.uploadCalls)
	assert.Equal(t, 0, fake.marketCalls)
}

func TestSyncPluginRefusesANodeSpeakingAnotherAPIVersion(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)

	fake := newFakeSyncNode(t)
	fake.apiVersions = []int{protocol.APIVersion + 7}
	node := addSyncTestNode(t, "node-a", fake.server.URL, true)
	useFakeSyncCluster(t, map[uint64]bool{node.ID: true})

	results, err := syncer.SyncPlugin(context.Background(), "official.alpha", nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.False(t, results[0].Success)
	assert.Equal(t, SyncStateUnsupported, results[0].State)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	assert.Equal(t, 0, fake.uploadCalls)
}

func TestSyncPluginHonoursTheConfiguredNodeSet(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)

	first := newFakeSyncNode(t)
	second := newFakeSyncNode(t)
	nodeA := addSyncTestNode(t, "node-a", first.server.URL, true)
	nodeB := addSyncTestNode(t, "node-b", second.server.URL, true)
	useFakeSyncCluster(t, map[uint64]bool{nodeA.ID: true, nodeB.ID: true})

	require.NoError(t, m.setSyncPolicy(context.Background(), "official.alpha",
		model.PluginSyncPolicyAuto, []uint64{nodeB.ID}, false))

	results, err := syncer.SyncPlugin(context.Background(), "official.alpha", nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "node-b", results[0].Node)

	first.mu.Lock()
	assert.Equal(t, 0, first.uploadCalls)
	first.mu.Unlock()
	second.mu.Lock()
	assert.Equal(t, 1, second.uploadCalls)
	second.mu.Unlock()
}

func TestMatrixReportsEveryStatePerNode(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "2.0.0", true)

	inSync := newFakeSyncNode(t)
	inSync.inventory = []Info{{
		ID: "official.alpha", Version: "2.0.0", Enabled: true, Status: StatusRunning,
	}}
	outdated := newFakeSyncNode(t)
	outdated.inventory = []Info{{ID: "official.alpha", Version: "1.0.0", Enabled: true}}
	missing := newFakeSyncNode(t)

	nodeSync := addSyncTestNode(t, "a-in-sync", inSync.server.URL, true)
	nodeOutdated := addSyncTestNode(t, "b-outdated", outdated.server.URL, true)
	nodeMissing := addSyncTestNode(t, "c-missing", missing.server.URL, true)
	nodeOffline := addSyncTestNode(t, "d-offline", "http://127.0.0.1:1", true)
	nodeOptedOut := addSyncTestNode(t, "e-opted-out", inSync.server.URL, false)

	useFakeSyncCluster(t, map[uint64]bool{
		nodeSync.ID: true, nodeOutdated.ID: true, nodeMissing.ID: true,
		nodeOffline.ID: false, nodeOptedOut.ID: true,
	})

	matrix, err := syncer.Matrix(context.Background())
	require.NoError(t, err)
	require.Len(t, matrix.Nodes, 5)
	require.Len(t, matrix.Rows, 1)

	row := matrix.Rows[0]
	assert.Equal(t, "official.alpha", row.PluginID)
	assert.Equal(t, "2.0.0", row.Version)
	assert.Equal(t, model.PluginSyncPolicyManual, row.SyncPolicy)
	require.Len(t, row.Cells, 5)

	states := map[uint64]string{}
	for _, cell := range row.Cells {
		states[cell.NodeID] = cell.State
	}
	assert.Equal(t, SyncStateInSync, states[nodeSync.ID])
	assert.Equal(t, SyncStateOutdated, states[nodeOutdated.ID])
	assert.Equal(t, SyncStateMissing, states[nodeMissing.ID])
	assert.Equal(t, SyncStateOffline, states[nodeOffline.ID])
	assert.Equal(t, SyncStateOptedOut, states[nodeOptedOut.ID])
}

func TestSetPolicyPersistsTheSyncIntent(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", false)

	require.NoError(t, syncer.SetPolicy(context.Background(), "official.alpha",
		model.PluginSyncPolicyAuto, []uint64{7, 9}, true))

	info, err := m.Get("official.alpha")
	require.NoError(t, err)
	assert.Equal(t, model.PluginSyncPolicyAuto, info.SyncPolicy)
	assert.Equal(t, []uint64{7, 9}, info.SyncNodeIDs)
	assert.True(t, info.SyncSettings)

	stored, err := query.Plugin.WithContext(context.Background()).
		Where(query.Plugin.PluginID.Eq("official.alpha")).First()
	require.NoError(t, err)
	assert.Equal(t, model.PluginSyncPolicyAuto, stored.SyncPolicy)
	assert.Equal(t, []uint64{7, 9}, stored.SyncNodeIDs)

	// An unknown policy falls back to manual instead of being stored verbatim.
	require.NoError(t, syncer.SetPolicy(context.Background(), "official.alpha", "nonsense", nil, false))
	info, err = m.Get("official.alpha")
	require.NoError(t, err)
	assert.Equal(t, model.PluginSyncPolicyManual, info.SyncPolicy)
}

func TestSyncPluginRejectsAnUnknownPlugin(t *testing.T) {
	_, syncer := newSyncTestManager(t)
	_, err := syncer.SyncPlugin(context.Background(), "official.ghost", nil)
	assert.ErrorIs(t, err, ErrPluginNotFound)
}

// A disabled node is never pushed to, and a selection that holds only disabled
// nodes does not turn into every node.
func TestSyncPluginSkipsDisabledNodes(t *testing.T) {
	// The node set each case names, on a cluster of nodes a and b, enabled,
	// and node off, disabled.
	const nodeA, nodeOff = "a", "off"
	cases := []struct {
		name      string
		policy    []string
		requested []string
		want      []string
	}{
		{name: "empty policy", want: []string{"a", "b"}},
		{name: "disabled policy", policy: []string{nodeOff}},
		{name: "mixed policy", policy: []string{nodeA, nodeOff}, want: []string{"a"}},
		{name: "disabled request", requested: []string{nodeOff}},
		{name: "mixed request", requested: []string{nodeA, nodeOff}, want: []string{"a"}},
		{name: "disabled request beats the policy", policy: []string{nodeA}, requested: []string{nodeOff}},
	}

	for _, tc := range cases {
		for _, automatic := range []bool{false, true} {
			// The engine never names nodes, it follows the policy.
			if automatic && tc.requested != nil {
				continue
			}
			name := tc.name + ", manual"
			if automatic {
				name = tc.name + ", automatic"
			}
			t.Run(name, func(t *testing.T) {
				m, syncer := newSyncTestManager(t)
				require.NoError(t, model.UseDB().AutoMigrate(&model.Notification{}, &model.ExternalNotify{}))
				installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)

				fakes := map[string]*fakeSyncNode{}
				ids := map[string]uint64{}
				online := map[uint64]bool{}
				for _, name := range []string{"a", "b", nodeOff} {
					fakes[name] = newFakeSyncNode(t)
					node := addSyncTestNode(t, name, fakes[name].server.URL, true)
					ids[name] = node.ID
					online[node.ID] = true
				}
				require.NoError(t, model.UseDB().Model(&model.Node{}).
					Where("id = ?", ids[nodeOff]).Update("enabled", false).Error)
				useFakeSyncCluster(t, online)

				idsOf := func(names []string) (list []uint64) {
					for _, name := range names {
						list = append(list, ids[name])
					}
					return list
				}
				require.NoError(t, m.setSyncPolicy(context.Background(), "official.alpha",
					model.PluginSyncPolicyAuto, idsOf(tc.policy), false))

				if automatic {
					syncer.process(context.Background(), syncJob{pluginID: "official.alpha"})
				} else {
					results, err := syncer.SyncPlugin(context.Background(), "official.alpha", idsOf(tc.requested))
					require.NoError(t, err)
					var synced []string
					for _, result := range results {
						assert.True(t, result.Success)
						synced = append(synced, result.Node)
					}
					assert.Equal(t, tc.want, synced)
				}

				var pushed []string
				for _, name := range []string{"a", "b", nodeOff} {
					fakes[name].mu.Lock()
					if fakes[name].uploadCalls > 0 {
						pushed = append(pushed, name)
					}
					fakes[name].mu.Unlock()
				}
				assert.Equal(t, tc.want, pushed)

				var notices []model.Notification
				require.NoError(t, model.UseDB().Find(&notices).Error)
				if len(tc.want) == 0 {
					assert.Empty(t, notices, "nothing was synced, so nothing is in sync")
					return
				}
				require.Len(t, notices, 1)
				assert.Equal(t, model.NotificationInfo, notices[0].Type)
				assert.EqualValues(t, len(tc.want), notices[0].Details.(map[string]any)["total"])
			})
		}
	}
}

// A node that opted out is reported, but it is not one the plugin is in sync on.
func TestSyncPluginDoesNotCountAnOptedOutNodeAsSynced(t *testing.T) {
	m, syncer := newSyncTestManager(t)
	require.NoError(t, model.UseDB().AutoMigrate(&model.Notification{}, &model.ExternalNotify{}))
	installSyncTestPlugin(t, m, "official.alpha", "1.0.0", true)

	fake := newFakeSyncNode(t)
	addSyncTestNode(t, "opted-out", fake.server.URL, false)
	useFakeSyncCluster(t, map[uint64]bool{})

	_, err := syncer.SyncPlugin(context.Background(), "official.alpha", nil)
	require.NoError(t, err)
	var count int64
	require.NoError(t, model.UseDB().Model(&model.Notification{}).Count(&count).Error)
	assert.Zero(t, count)

	addSyncTestNode(t, "node-a", fake.server.URL, true)
	_, err = syncer.SyncPlugin(context.Background(), "official.alpha", nil)
	require.NoError(t, err)
	var notice model.Notification
	require.NoError(t, model.UseDB().First(&notice).Error)
	assert.EqualValues(t, 1, notice.Details.(map[string]any)["total"])
}
