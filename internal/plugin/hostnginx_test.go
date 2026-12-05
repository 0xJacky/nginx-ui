package plugin

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/plugin/jsonrpc"
	"github.com/0xJacky/Nginx-UI/internal/plugin/protocol"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeNginx stands in for nginx -t and the reload. included lists the
// snippet files the configuration includes, which fail the test when gone.
type fakeNginx struct {
	reject   bool
	included []string
	reloads  int
}

func (n *fakeNginx) test() error {
	if n.reject {
		return errors.New("unknown directive \"nope\"")
	}
	for _, file := range n.included {
		if _, err := os.Stat(file); err != nil {
			return errors.New("open() " + file + " failed")
		}
	}
	return nil
}

func newNginxBackend(t *testing.T) (*hostBackend, *fakeNginx, string) {
	t.Helper()
	dir := t.TempDir()
	n := &fakeNginx{}
	b := &hostBackend{
		writer: config.GeneratedWriter{
			Test:   n.test,
			Reload: func() error { n.reloads++; return nil },
		},
		confDir: func() string { return dir },
	}
	return b, n, dir
}

func requireInvalidParams(t *testing.T, err error) {
	t.Helper()
	perr, ok := jsonrpc.AsProtocolError(err)
	require.True(t, ok, "want a protocol error, got %v", err)
	assert.Equal(t, protocol.CodeInvalidParams, perr.Code)
}

func TestNginxSnippetPutTestsAndReloads(t *testing.T) {
	b, n, dir := newNginxBackend(t)
	file := filepath.Join(dir, "snippets", "plugins", "io.github.example.cache", "static.conf")

	changed, err := b.NginxSnippetPut("io.github.example.cache", "static", "expires 1d;\n")
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, 1, n.reloads)
	content, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.Equal(t, "expires 1d;\n", string(content))

	// The same content changes nothing and reloads nothing.
	changed, err = b.NginxSnippetPut("io.github.example.cache", "static", "expires 1d;\n")
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, 1, n.reloads)

	// A configuration nginx rejects puts the previous snippet back.
	n.reject = true
	_, err = b.NginxSnippetPut("io.github.example.cache", "static", "nope;\n")
	requireInvalidParams(t, err)
	assert.Contains(t, err.Error(), "unknown directive")
	content, err = os.ReadFile(file)
	require.NoError(t, err)
	assert.Equal(t, "expires 1d;\n", string(content))
	assert.Equal(t, 1, n.reloads)

	snippets, err := b.NginxSnippetList("io.github.example.cache")
	require.NoError(t, err)
	assert.Equal(t, []protocol.HostNginxSnippet{{
		Name:    "static",
		Include: "include snippets/plugins/io.github.example.cache/static.conf;",
	}}, snippets)
}

func TestNginxSnippetPutValidatesItsInput(t *testing.T) {
	b, _, _ := newNginxBackend(t)
	for _, name := range []string{"", "-a", "A", "a.b", "a/b", "../a", strings.Repeat("a", 65)} {
		_, err := b.NginxSnippetPut("io.github.example.cache", name, "")
		requireInvalidParams(t, err)
	}
	_, err := b.NginxSnippetPut("io.github.example.cache", "big", strings.Repeat("#", maxSnippetBytes+1))
	requireInvalidParams(t, err)
	_, err = b.NginxSnippetPut("io.github.example.cache", "bytes", "\xff")
	requireInvalidParams(t, err)

	for i := range maxSnippetsPerPlugin {
		_, err = b.NginxSnippetPut("io.github.example.cache", "s"+strings.Repeat("x", i), "")
		require.NoError(t, err)
	}
	_, err = b.NginxSnippetPut("io.github.example.cache", "one-too-many", "")
	requireInvalidParams(t, err)
	// Replacing an existing snippet is still allowed at the limit.
	_, err = b.NginxSnippetPut("io.github.example.cache", "s", "# again\n")
	require.NoError(t, err)
}

func TestNginxSnippetDeleteKeepsAnIncludedSnippet(t *testing.T) {
	b, n, dir := newNginxBackend(t)
	_, err := b.NginxSnippetPut("io.github.example.cache", "static", "expires 1d;\n")
	require.NoError(t, err)
	file := filepath.Join(dir, "snippets", "plugins", "io.github.example.cache", "static.conf")

	n.included = []string{file}
	_, err = b.NginxSnippetDelete("io.github.example.cache", "static")
	requireInvalidParams(t, err)
	assert.FileExists(t, file)

	n.included = nil
	removed, err := b.NginxSnippetDelete("io.github.example.cache", "static")
	require.NoError(t, err)
	assert.True(t, removed)
	assert.NoFileExists(t, file)

	removed, err = b.NginxSnippetDelete("io.github.example.cache", "static")
	require.NoError(t, err)
	assert.False(t, removed)
}

func TestRemoveSnippetsEmptiesWhatIsStillIncluded(t *testing.T) {
	b, n, dir := newNginxBackend(t)
	pluginDir := filepath.Join(dir, "snippets", "plugins", "io.github.example.cache")
	for _, name := range []string{"kept", "gone"} {
		_, err := b.NginxSnippetPut("io.github.example.cache", name, "expires 1d;\n")
		require.NoError(t, err)
	}
	kept := filepath.Join(pluginDir, "kept.conf")
	n.included = []string{kept}

	require.NoError(t, b.removeSnippets("io.github.example.cache"))
	assert.NoFileExists(t, filepath.Join(pluginDir, "gone.conf"))
	content, err := os.ReadFile(kept)
	require.NoError(t, err)
	assert.Equal(t, "# The plugin io.github.example.cache was uninstalled.\n", string(content))

	n.included = nil
	require.NoError(t, b.removeSnippets("io.github.example.cache"))
	assert.NoDirExists(t, pluginDir)

	// A plugin without snippets has nothing to remove.
	require.NoError(t, b.removeSnippets("io.github.example.other"))
}

func writeConfTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
}

func TestNginxConfigListAndGet(t *testing.T) {
	b, _, dir := newNginxBackend(t)
	outside := t.TempDir()
	writeConfTree(t, dir, map[string]string{
		"nginx.conf":                 "events {}",
		"mime.types":                 "types {}",
		"conf.d/gzip.conf":           "gzip on;",
		"sites-available/example":    "server {}",
		"streams-available/dns":      "server {}",
		"ssl/example.key":            "PRIVATE",
		"ssl/example.conf.key":       "PRIVATE",
		".htpasswd":                  "user:hash",
		"sites-available/deep/x.txt": "no",
	})
	writeConfTree(t, outside, map[string]string{"secret.conf": "outside"})
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret.conf"), filepath.Join(dir, "conf.d", "linked.conf")))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "linked-dir")))

	files, err := b.NginxConfigList()
	require.NoError(t, err)
	assert.Equal(t, []string{
		"conf.d/gzip.conf",
		"nginx.conf",
		"sites-available/example",
		"streams-available/dns",
	}, files)

	content, err := b.NginxConfigGet("sites-available/example")
	require.NoError(t, err)
	assert.Equal(t, "server {}", content)

	for _, rel := range []string{
		"", "/etc/passwd", "../outside.conf", "conf.d/../nginx.conf", "./nginx.conf", "conf.d\\gzip.conf",
		"ssl/example.key", ".htpasswd", "mime.types", "missing.conf",
		"conf.d/linked.conf", "linked-dir/secret.conf",
	} {
		_, err = b.NginxConfigGet(rel)
		requireInvalidParams(t, err)
	}
}

// useNginxConfDir points the nginx package at dir for one test.
func useNginxConfDir(t *testing.T, dir string) {
	t.Helper()
	original := settings.NginxSettings.ConfigDir
	settings.NginxSettings.ConfigDir = dir
	t.Cleanup(func() { settings.NginxSettings.ConfigDir = original })
}

func TestSitesList(t *testing.T) {
	db := setupPluginTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Site{}, &model.Namespace{}))
	dir := t.TempDir()
	useNginxConfDir(t, dir)
	writeConfTree(t, dir, map[string]string{
		"sites-available/b.test": "server {}",
		"sites-available/a.test": "server {}",
	})
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "sites-enabled"), 0o755))
	require.NoError(t, os.Symlink(filepath.Join(dir, "sites-available", "a.test"), filepath.Join(dir, "sites-enabled", "a.test")))

	sites, err := (&hostBackend{}).SitesList()
	require.NoError(t, err)
	assert.Equal(t, []protocol.HostSite{
		{Name: "a.test", Status: "enabled", URLs: []string{}, ConfigFile: "sites-available/a.test", ServerNames: []string{}},
		{Name: "b.test", Status: "disabled", URLs: []string{}, ConfigFile: "sites-available/b.test", ServerNames: []string{}},
	}, sites)
}

func TestSitesListServerNames(t *testing.T) {
	db := setupPluginTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Site{}, &model.Namespace{}))
	dir := t.TempDir()
	useNginxConfDir(t, dir)
	outside := t.TempDir()
	writeConfTree(t, outside, map[string]string{"names.conf": "server_name outside.test;"})
	writeConfTree(t, dir, map[string]string{
		"snippets/names.conf": "server_name included.test *.included.test;",
		"sites-available/names.test": `server {
    listen 80;
    server_name names.test www.names.test;
}
server {
    listen 443 ssl;
    server_name names.test ~^(?<sub>.+)\.names\.test$ _;
    include snippets/names.conf;
    include snippets/missing.conf;
    include ` + filepath.ToSlash(filepath.Join(outside, "names.conf")) + `;
}`,
		"sites-available/none.test": "server { listen 80; }",
		// Larger than the file host.nginx.config.get returns.
		"sites-available/large.test": "server { server_name large.test; }\n" + strings.Repeat("#", maxConfigFileBytes),
	})

	sites, err := (&hostBackend{}).SitesList()
	require.NoError(t, err)
	names := map[string][]string{}
	for _, s := range sites {
		names[s.Name] = s.ServerNames
	}
	assert.Equal(t, map[string][]string{
		"names.test": {"names.test", "www.names.test", `~^(?<sub>.+)\.names\.test$`, "_", "included.test", "*.included.test"},
		"none.test":  {},
		"large.test": {},
	}, names)

	// A plugin always receives an array, never null.
	encoded, err := json.Marshal(protocol.HostSitesListResult{Sites: sites})
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "null")
	assert.Contains(t, string(encoded), `"server_names":[]`)
}

// TestSitesListConcurrentCalls asserts that listings made at the same time,
// which share one walk of the site files, all get the whole result.
func TestSitesListConcurrentCalls(t *testing.T) {
	db := setupPluginTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Site{}, &model.Namespace{}))
	dir := t.TempDir()
	useNginxConfDir(t, dir)
	writeConfTree(t, dir, map[string]string{
		"sites-available/a.test": "server { server_name a.test; }",
		"sites-available/b.test": "server { server_name b.test *.b.test; }",
	})
	want := []protocol.HostSite{
		{Name: "a.test", Status: "disabled", URLs: []string{}, ConfigFile: "sites-available/a.test", ServerNames: []string{"a.test"}},
		{Name: "b.test", Status: "disabled", URLs: []string{}, ConfigFile: "sites-available/b.test", ServerNames: []string{"b.test", "*.b.test"}},
	}

	backend := &hostBackend{}
	const callers = 16
	results := make([][]protocol.HostSite, callers)
	errs := make([]error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() { results[i], errs[i] = backend.SitesList() })
	}
	wg.Wait()
	for i := range callers {
		require.NoError(t, errs[i])
		assert.Equal(t, want, results[i])
	}
}

// TestSitesListReusesARecentListing asserts that a listing is reused for
// sitesListReuse and made again after it.
func TestSitesListReusesARecentListing(t *testing.T) {
	db := setupPluginTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Site{}, &model.Namespace{}))
	dir := t.TempDir()
	useNginxConfDir(t, dir)
	writeConfTree(t, dir, map[string]string{"sites-available/a.test": "server { server_name a.test; }"})

	backend := &hostBackend{}
	names := func() []string {
		t.Helper()
		sites, err := backend.SitesList()
		require.NoError(t, err)
		require.Len(t, sites, 1)
		return sites[0].ServerNames
	}
	require.Equal(t, []string{"a.test"}, names())

	writeConfTree(t, dir, map[string]string{"sites-available/a.test": "server { server_name b.test; }"})
	assert.Equal(t, []string{"a.test"}, names(), "a recent listing is reused")

	backend.sitesMu.Lock()
	backend.sitesAt = backend.sitesAt.Add(-sitesListReuse)
	backend.sitesMu.Unlock()
	assert.Equal(t, []string{"b.test"}, names(), "an older listing is made again")
}

// TestSitesListGivesUpOnAStuckListing asserts that a listing that never
// finishes, such as one waiting on a file system that stopped answering,
// fails the calls waiting for it after sitesListTimeout instead of holding
// them, and those of every later caller, forever, and that the next call
// starts a new listing.
func TestSitesListGivesUpOnAStuckListing(t *testing.T) {
	previous := sitesListTimeout
	sitesListTimeout = time.Second
	t.Cleanup(func() { sitesListTimeout = previous })

	stuck := make(chan struct{})
	started := make(chan struct{})
	release := sync.OnceFunc(func() { close(stuck) })
	t.Cleanup(release)
	var calls atomic.Int32
	stale := []protocol.HostSite{{Name: "stale.test"}}
	fresh := []protocol.HostSite{{Name: "fresh.test"}}
	backend := &hostBackend{listSitesFunc: func() ([]protocol.HostSite, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-stuck
			return stale, nil
		}
		return fresh, nil
	}}

	// Every call made while the first listing is stuck waits for it and
	// fails once it is sitesListTimeout old.
	const callers = 4
	errs := make([]error, callers)
	var wg sync.WaitGroup
	wg.Go(func() { _, errs[0] = backend.SitesList() })
	<-started
	for i := 1; i < callers; i++ {
		wg.Go(func() { _, errs[i] = backend.SitesList() })
	}
	wg.Wait()
	for _, err := range errs {
		require.ErrorIs(t, err, errSitesListTimeout)
	}
	require.EqualValues(t, 1, calls.Load(), "the waiting calls share the stuck listing")
	backend.sitesMu.Lock()
	first := backend.sitesListing
	backend.sitesMu.Unlock()

	// The next call does not wait for the stuck listing but makes its own.
	sites, err := backend.SitesList()
	require.NoError(t, err)
	assert.Equal(t, fresh, sites)
	require.EqualValues(t, 2, calls.Load())

	// The stuck listing, finishing late, does not replace the newer result.
	release()
	<-first.done
	sites, err = backend.SitesList()
	require.NoError(t, err)
	assert.Equal(t, fresh, sites)
	backend.sitesMu.Lock()
	assert.Zero(t, backend.sitesAbandoned)
	backend.sitesMu.Unlock()
}

// TestSitesListBoundsTheAbandonedListings asserts that listings that keep
// hanging are not started without end: once maxAbandonedSitesListings of
// them still run, a call fails at once, and a new listing is started again
// when one of them returns.
func TestSitesListBoundsTheAbandonedListings(t *testing.T) {
	previous := sitesListTimeout
	sitesListTimeout = 50 * time.Millisecond
	t.Cleanup(func() { sitesListTimeout = previous })

	stuck := make(chan struct{})
	release := sync.OnceFunc(func() { close(stuck) })
	t.Cleanup(release)
	var calls atomic.Int32
	backend := &hostBackend{listSitesFunc: func() ([]protocol.HostSite, error) {
		calls.Add(1)
		<-stuck
		return []protocol.HostSite{}, nil
	}}

	for range maxAbandonedSitesListings + 1 {
		_, err := backend.SitesList()
		require.ErrorIs(t, err, errSitesListTimeout)
	}
	require.EqualValues(t, maxAbandonedSitesListings+1, calls.Load())

	// The current listing is old too, but no other one is started.
	time.Sleep(sitesListTimeout)
	started := time.Now()
	_, err := backend.SitesList()
	require.ErrorIs(t, err, errSitesListTimeout)
	assert.Less(t, time.Since(started), sitesListTimeout, "the call fails at once")
	require.EqualValues(t, maxAbandonedSitesListings+1, calls.Load())

	release()
	require.Eventually(t, func() bool {
		backend.sitesMu.Lock()
		defer backend.sitesMu.Unlock()
		return backend.sitesAbandoned == 0 && backend.sitesListing == nil
	}, time.Second, 5*time.Millisecond)
	sites, err := backend.SitesList()
	require.NoError(t, err)
	assert.Empty(t, sites)
}

// TestSitesListRecoversAPanic asserts that a panic while listing, which runs
// outside the recovery of the JSON-RPC handler, fails the call instead of
// the process, and that the next call lists the sites again.
func TestSitesListRecoversAPanic(t *testing.T) {
	var calls atomic.Int32
	backend := &hostBackend{listSitesFunc: func() ([]protocol.HostSite, error) {
		if calls.Add(1) == 1 {
			panic("broken site")
		}
		return []protocol.HostSite{{Name: "a.test"}}, nil
	}}
	_, err := backend.SitesList()
	require.ErrorContains(t, err, "broken site")
	sites, err := backend.SitesList()
	require.NoError(t, err)
	assert.Equal(t, []protocol.HostSite{{Name: "a.test"}}, sites)
}

// TestSitesListDoesNotKeepAFailedListing asserts that an error is returned
// to the calls that waited for the listing and that the next call lists the
// sites again.
func TestSitesListDoesNotKeepAFailedListing(t *testing.T) {
	var calls atomic.Int32
	backend := &hostBackend{listSitesFunc: func() ([]protocol.HostSite, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("lost the target")
		}
		return []protocol.HostSite{{Name: "a.test"}}, nil
	}}
	_, err := backend.SitesList()
	require.Error(t, err)
	sites, err := backend.SitesList()
	require.NoError(t, err)
	assert.Equal(t, []protocol.HostSite{{Name: "a.test"}}, sites)
}

func TestCertsListLeavesTheKeyOut(t *testing.T) {
	db := setupPluginTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Cert{}))
	dir := t.TempDir()
	useNginxConfDir(t, dir)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	notBefore := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "a.test"},
		Issuer:       pkix.Name{CommonName: "a.test"},
		DNSNames:     []string{"a.test"},
		NotBefore:    notBefore,
		NotAfter:     notBefore.AddDate(0, 3, 0),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	certPath := filepath.Join(dir, "ssl", "a.test", "fullchain.cer")
	writeConfTree(t, dir, map[string]string{
		"ssl/a.test/fullchain.cer": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
	})

	require.NoError(t, db.Create(&model.Cert{
		Name: "b", Domains: []string{"b.test"}, AutoCert: model.AutoCertDisabled,
		SSLCertificatePath: filepath.Join(dir, "missing.cer"),
	}).Error)
	require.NoError(t, db.Create(&model.Cert{
		Name: "a", Domains: []string{"a.test"}, AutoCert: model.AutoCertEnabled, ChallengeMethod: "dns01",
		KeyType: "P256", SSLCertificatePath: certPath, SSLCertificateKeyPath: filepath.Join(dir, "ssl", "a.test", "private.key"),
	}).Error)

	certs, err := (&hostBackend{}).CertsList()
	require.NoError(t, err)
	require.Len(t, certs, 2)
	assert.Equal(t, protocol.HostCert{
		ID: certs[0].ID, Name: "a", Domains: []string{"a.test"}, AutoRenew: true, ChallengeMethod: "dns01", KeyType: "P256",
		NotBefore: "2026-09-01T00:00:00Z", NotAfter: "2026-12-01T00:00:00Z", Issuer: "a.test",
	}, certs[0])
	// A file that cannot be read leaves the dates empty.
	assert.Equal(t, "b", certs[1].Name)
	assert.Empty(t, certs[1].NotAfter)

	encoded, err := json.Marshal(certs)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "private")
}
