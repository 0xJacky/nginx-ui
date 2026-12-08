package plugin

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	cSettings "github.com/uozi-tech/cosy/settings"

	"github.com/0xJacky/Nginx-UI/settings"
)

// useTempSettingsFile points settings writes at a scratch app.ini, so
// recording a consent saves end to end.
func useTempSettingsFile(t *testing.T) string {
	t.Helper()

	confPath := filepath.Join(t.TempDir(), "app.ini")
	require.NoError(t, os.WriteFile(confPath, []byte("[app]\n"), 0o600))

	originalPath, originalConf := cSettings.ConfPath, cSettings.Conf
	originalPlugin := *settings.PluginSettings
	t.Cleanup(func() {
		cSettings.ConfPath, cSettings.Conf = originalPath, originalConf
		*settings.PluginSettings = originalPlugin
	})

	cSettings.ConfPath = confPath
	require.NoError(t, cSettings.Reload())
	return confPath
}

// guardedCatalog is a working catalog that counts every request reaching it
// and, while forbidden is set, fails the test for each one. It offers the
// official DNS-01 plugin and one more plugin, so a request that slipped
// through the gate would find something to install.
type guardedCatalog struct {
	*catalogServer
	forbidden atomic.Bool
	seen      atomic.Int64
}

func newGuardedCatalog(t *testing.T) *guardedCatalog {
	t.Helper()

	guarded := &guardedCatalog{catalogServer: newCatalogServer(t)}
	guarded.forbidden.Store(true)
	inner := guarded.Config.Handler
	guarded.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		guarded.seen.Add(1)
		if guarded.forbidden.Load() {
			t.Errorf("a marketplace request left the node: %s %s", r.Method, r.URL.Path)
		}
		inner.ServeHTTP(w, r)
	})
	return guarded
}

// consentFixture is a node with a DNS-01 certificate, no DNS-01 plugin, one
// plugin installed from a file and a catalog that would serve everything.
type consentFixture struct {
	manager *Manager
	catalog *guardedCatalog
	renewed atomic.Int64
}

func newConsentFixture(t *testing.T) *consentFixture {
	t.Helper()

	useTempSettingsFile(t)
	fixture := &consentFixture{manager: newCertAwareManager(t), catalog: newGuardedCatalog(t)}
	signer := useOfficialMarketplace(t, fixture.catalog.catalogURL())
	// The official source serves the partner keyring too.
	useOfficialSource(t, fixture.catalog.catalogServer)
	fixture.catalog.servePartners(t, keyringDocument(t, "2026-09-01T00:00:00Z", nil), signer)

	addDNS01Cert(t)
	fixture.catalog.publish(t, dns01Manifest("1.0.0"), signer, nil)
	fixture.catalog.publish(t, marketplaceManifest("com.nginxui.alpha", "1.0.0"), signer, nil)
	fixture.catalog.publish(t, marketplaceManifest("com.nginxui.alpha", "1.1.0"), signer, nil)

	// An installed plugin the catalog has an update for.
	archive := buildSignedTestPackage(t, marketplaceManifest("com.nginxui.alpha", "1.0.0"),
		map[string]string{"webapp/main.js": "export default {}"}, signer)
	_, err := fixture.manager.Install(context.Background(), archive, InstallOptions{Enable: true})
	require.NoError(t, err)

	previousRenew := renewAfterDNS01Install
	renewAfterDNS01Install = func() { fixture.renewed.Add(1) }
	t.Cleanup(func() { renewAfterDNS01Install = previousRenew })

	// Recording a consent never starts background work in a test: the
	// goroutines would outlive it.
	previousStart := startAfterConsent
	startAfterConsent = func(*Manager) {}
	t.Cleanup(func() { startAfterConsent = previousStart })
	return fixture
}

// setConsent puts the node in one state of the marketplace switch and the
// consent.
func setConsent(enabled bool, consent string) {
	settings.PluginSettings.MarketplaceEnabled = enabled
	settings.PluginSettings.MarketplaceConsent = consent
}

// exerciseEveryPath runs every code path that can contact a catalog or
// download a package, the way the boot, the daily job, the pages and the API
// run them, and returns the errors of the ones that report one.
func (f *consentFixture) exerciseEveryPath(t *testing.T) map[string]error {
	t.Helper()

	ctx := context.Background()
	m, mp := f.manager, f.manager.Marketplace()
	source := f.catalog.catalogURL()
	scratch := t.TempDir()
	failures := map[string]error{}

	// The boot: partner keyring, DNS-01 plugin for a certificate that needs it.
	m.refreshPartners(ctx)
	m.ensureDNS01PluginAndRenew(ctx)
	// The daily job that first runs five minutes after the boot: catalog
	// refresh, update check, automatic updates, DNS-01 plugin again.
	m.runMaintenance()

	// The marketplace page, a plugin's details, the update check of the
	// plugins page and the cluster matrix.
	_, failures["list"] = mp.Search(ctx, CatalogFilter{})
	_, failures["refresh"] = mp.Search(ctx, CatalogFilter{Refresh: true})
	_, _, failures["detail"] = mp.Detail(ctx, OfficialDNS01PluginID, "")
	_, failures["updates"] = mp.Updates(ctx)
	_, failures["delisted"] = mp.DelistedNotices(ctx)
	assert.Nil(t, m.matrixCatalog(ctx), "the matrix reads no catalog")
	assert.False(t, mp.Probe(ctx, source).Reachable, "a probe reaches no catalog")

	// Installs, updates and downloads an API caller or the cluster sync asks for.
	_, failures["install"] = mp.Install(ctx, OfficialDNS01PluginID, "", "", InstallOptions{Enable: true, ApprovePermissions: true})
	_, failures["update"] = mp.Update(ctx, "com.nginxui.alpha", "", true)
	_, failures["replace"] = mp.Replace(ctx, "com.nginxui.alpha", "", false)
	_, failures["fetch"] = mp.FetchPackage(ctx, OfficialDNS01PluginID, "", "", scratch)
	_, _, failures["targets"] = mp.FetchTargets(ctx, OfficialDNS01PluginID, "")
	_, failures["platform package"] = m.platformPackage(ctx, "com.nginxui.alpha", "1.1.0", foreignPlatform())

	// The requests themselves.
	_, _, failures["catalog document"] = fetchCatalog(ctx, source)
	_, failures["text"] = fetchText(ctx, f.catalog.URL+"/"+PartnersFileName, maxPartnersBytes)
	failures["download"] = mp.download(ctx, f.catalog.URL+"/pkg/com.nginxui.alpha-1.1.0.tar.gz", filepath.Join(scratch, "package"), nil)
	return failures
}

// assertNothingLeft checks that the node sent no request and that every path
// that reports an error named the reason.
func (f *consentFixture) assertNothingLeft(t *testing.T, want error) {
	t.Helper()

	for path, err := range f.exerciseEveryPath(t) {
		if path == "platform package" {
			// The cluster sync reports its own error with the reason in it.
			assert.ErrorIs(t, err, errNoPlatformPackage, path)
			continue
		}
		assert.ErrorIs(t, err, want, path)
	}
	assert.Zero(t, f.catalog.seen.Load(), "no request may leave the node")
	assert.Zero(t, f.renewed.Load())

	_, err := f.manager.Get(OfficialDNS01PluginID)
	assert.ErrorIs(t, err, ErrPluginNotFound, "the DNS-01 plugin is not installed behind the administrator's back")
	info, err := f.manager.Get("com.nginxui.alpha")
	require.NoError(t, err)
	assert.Equal(t, "1.0.0", info.Version, "no update is applied")
}

// A new installation that nobody answered for sends nothing, on any path.
func TestNoMarketplaceRequestBeforeConsent(t *testing.T) {
	for name, consent := range map[string]string{
		"pending":        settings.MarketplaceConsentPending,
		"not classified": "",
		"unknown value":  "yes",
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newConsentFixture(t)
			settings.PluginSettings.AutoUpdate = true
			setConsent(true, consent)

			fixture.assertNothingLeft(t, ErrMarketplaceConsentRequired)

			status := fixture.manager.GetConsentStatus()
			assert.Equal(t, settings.MarketplaceConsentPending, status.State)
			assert.True(t, status.Prompt)
			assert.False(t, status.Allowed)
			assert.False(t, status.Notice)
		})
	}
}

// Declining is the existing opt-out: the marketplace is off and nothing is sent.
func TestNoMarketplaceRequestAfterDeclining(t *testing.T) {
	fixture := newConsentFixture(t)
	settings.PluginSettings.AutoUpdate = true
	setConsent(true, settings.MarketplaceConsentPending)

	status, err := fixture.manager.RecordConsent(ConsentDecisionDecline)
	require.NoError(t, err)
	assert.Equal(t, settings.MarketplaceConsentDeclined, status.State)
	assert.False(t, status.Enabled)
	assert.False(t, status.Allowed)
	assert.False(t, status.Prompt, "the prompt appears once")
	assert.False(t, settings.PluginSettings.MarketplaceEnabled)

	fixture.assertNothingLeft(t, ErrMarketplaceDisabled)
}

// An operator who turned the marketplace off keeps it off whatever the
// consent says, and is not asked.
func TestExplicitOptOutSendsNothing(t *testing.T) {
	for _, consent := range []string{
		"",
		settings.MarketplaceConsentPending,
		settings.MarketplaceConsentAccepted,
		settings.MarketplaceConsentImplied,
		settings.MarketplaceConsentAcknowledged,
		settings.MarketplaceConsentDeclined,
	} {
		t.Run("consent "+consent, func(t *testing.T) {
			fixture := newConsentFixture(t)
			settings.PluginSettings.AutoUpdate = true
			setConsent(false, consent)

			fixture.assertNothingLeft(t, ErrMarketplaceDisabled)

			status := fixture.manager.GetConsentStatus()
			assert.False(t, status.Allowed)
			assert.False(t, status.Prompt, "an opted-out node is not asked")
			assert.False(t, status.Notice)
		})
	}
}

// Accepting makes the marketplace work as it did before the disclosure.
func TestMarketplaceWorksAfterAccepting(t *testing.T) {
	fixture := newConsentFixture(t)
	setConsent(true, settings.MarketplaceConsentPending)

	started := 0
	startAfterConsent = func(*Manager) { started++ }

	status, err := fixture.manager.RecordConsent(ConsentDecisionAccept)
	require.NoError(t, err)
	assert.Equal(t, settings.MarketplaceConsentAccepted, status.State)
	assert.True(t, status.Allowed)
	assert.False(t, status.Prompt)
	assert.False(t, status.Notice)
	assert.Equal(t, 1, started, "the work the boot skipped starts with the answer")

	// Accepting again changes nothing and starts nothing.
	_, err = fixture.manager.RecordConsent(ConsentDecisionAccept)
	require.NoError(t, err)
	assert.Equal(t, 1, started)

	fixture.assertRequestsGoOut(t)
}

// assertRequestsGoOut checks the three paths of the disclosure against a
// catalog that may be reached.
func (f *consentFixture) assertRequestsGoOut(t *testing.T) {
	t.Helper()

	f.catalog.forbidden.Store(false)
	ctx := context.Background()
	m, mp := f.manager, f.manager.Marketplace()

	// The boot fetches the partner keyring and installs the DNS-01 plugin a
	// certificate waits for, then renews.
	m.refreshPartners(ctx)
	require.NotNil(t, m.partnerKeyring())
	m.ensureDNS01PluginAndRenew(ctx)
	info, err := m.Get(OfficialDNS01PluginID)
	require.NoError(t, err)
	assert.Equal(t, "1.0.0", info.Version)
	assert.Equal(t, int64(1), f.renewed.Load())

	// The marketplace page lists the catalog and the update check finds the
	// newer release.
	entries, err := mp.Search(ctx, CatalogFilter{Refresh: true})
	require.NoError(t, err)
	assert.Len(t, entries, 2)
	updates, err := mp.Updates(ctx)
	require.NoError(t, err)
	require.Len(t, updates, 1)
	assert.Equal(t, "1.1.0", updates[0].LatestVersion)

	// The daily job applies the update of an official plugin.
	settings.PluginSettings.AutoUpdate = true
	before := f.catalog.seen.Load()
	m.runMaintenance()
	assert.Greater(t, f.catalog.seen.Load(), before, "the daily job refreshes the catalog")
	info, err = m.Get("com.nginxui.alpha")
	require.NoError(t, err)
	assert.Equal(t, "1.1.0", info.Version)
}

// An installation from before the disclosure keeps working and shows the
// notice once.
func TestUpgradedInstanceKeepsWorkingAndDismissesTheNoticeOnce(t *testing.T) {
	fixture := newConsentFixture(t)
	setConsent(true, settings.MarketplaceConsentImplied)

	status := fixture.manager.GetConsentStatus()
	assert.Equal(t, settings.MarketplaceConsentImplied, status.State)
	assert.True(t, status.Allowed)
	assert.True(t, status.Notice, "the notice is pending")
	assert.False(t, status.Prompt, "an upgraded node is not asked")

	fixture.assertRequestsGoOut(t)

	confPath := cSettings.ConfPath
	status, err := fixture.manager.RecordConsent(ConsentDecisionAcknowledge)
	require.NoError(t, err)
	assert.Equal(t, settings.MarketplaceConsentAcknowledged, status.State)
	assert.False(t, status.Notice)
	assert.True(t, status.Allowed)
	assert.True(t, status.Enabled)

	// It stays dismissed: a second dismissal changes nothing, and the
	// answer is in app.ini for the next boot.
	status, err = fixture.manager.RecordConsent(ConsentDecisionAcknowledge)
	require.NoError(t, err)
	assert.Equal(t, settings.MarketplaceConsentAcknowledged, status.State)
	assert.False(t, status.Notice)
	stored, err := os.ReadFile(confPath)
	require.NoError(t, err)
	assert.Contains(t, string(stored), "MarketplaceConsent")
	assert.Contains(t, string(stored), settings.MarketplaceConsentAcknowledged)

	// Requests still go out after the dismissal.
	before := fixture.catalog.seen.Load()
	_, err = fixture.manager.Marketplace().Search(context.Background(), CatalogFilter{Refresh: true})
	require.NoError(t, err)
	assert.Greater(t, fixture.catalog.seen.Load(), before)
}

// Dismissing the notice answers nothing for a node that was never asked or
// that declined.
func TestAcknowledgeOnlyDismissesTheNotice(t *testing.T) {
	for _, tc := range []struct {
		enabled bool
		consent string
	}{
		{true, settings.MarketplaceConsentPending},
		{true, ""},
		{false, settings.MarketplaceConsentDeclined},
		{true, settings.MarketplaceConsentAccepted},
	} {
		t.Run("consent "+tc.consent, func(t *testing.T) {
			fixture := newConsentFixture(t)
			setConsent(tc.enabled, tc.consent)
			allowed := settings.PluginSettings.MarketplaceAllowed()

			_, err := fixture.manager.RecordConsent(ConsentDecisionAcknowledge)
			require.NoError(t, err)
			assert.Equal(t, tc.consent, settings.PluginSettings.MarketplaceConsent)
			assert.Equal(t, tc.enabled, settings.PluginSettings.MarketplaceEnabled)
			assert.Equal(t, allowed, settings.PluginSettings.MarketplaceAllowed())
		})
	}
}

// The choice is reversible: declining after accepting stops the requests and
// accepting again brings them back, without a failure remembered in between.
func TestConsentIsReversible(t *testing.T) {
	fixture := newConsentFixture(t)
	setConsent(true, settings.MarketplaceConsentPending)
	ctx := context.Background()
	mp := fixture.manager.Marketplace()

	_, err := mp.Search(ctx, CatalogFilter{})
	require.ErrorIs(t, err, ErrMarketplaceConsentRequired)

	_, err = fixture.manager.RecordConsent(ConsentDecisionAccept)
	require.NoError(t, err)
	fixture.catalog.forbidden.Store(false)
	entries, err := mp.Search(ctx, CatalogFilter{})
	require.NoError(t, err, "the refusal before the answer is not remembered as a source failure")
	assert.Len(t, entries, 2)

	_, err = fixture.manager.RecordConsent(ConsentDecisionDecline)
	require.NoError(t, err)
	fixture.catalog.forbidden.Store(true)
	_, err = mp.Search(ctx, CatalogFilter{})
	assert.ErrorIs(t, err, ErrMarketplaceDisabled, "the cached catalog is not served either")

	_, err = fixture.manager.RecordConsent(ConsentDecisionAccept)
	require.NoError(t, err)
	fixture.catalog.forbidden.Store(false)
	_, err = mp.Search(ctx, CatalogFilter{})
	assert.NoError(t, err)
}

// The command line downloads the operator runs by hand, such as the one that
// bundles plugins into the Docker image, are not held back by the disclosure
// or the switch.
func TestOperatorRequestPassesTheGate(t *testing.T) {
	for name, tc := range map[string]struct {
		enabled bool
		consent string
	}{
		"empty app.ini of the image build": {true, ""},
		"pending":                          {true, settings.MarketplaceConsentPending},
		"marketplace off":                  {false, settings.MarketplaceConsentDeclined},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newConsentFixture(t)
			setConsent(tc.enabled, tc.consent)
			fixture.catalog.forbidden.Store(false)
			mp := fixture.manager.Marketplace()

			ctx := WithOperatorRequest(context.Background())
			archive, err := mp.FetchPackage(ctx, OfficialDNS01PluginID, "", "", t.TempDir())
			require.NoError(t, err)
			assert.FileExists(t, archive)
			entries, err := mp.Search(ctx, CatalogFilter{})
			require.NoError(t, err)
			assert.Len(t, entries, 2)

			// The server itself still sends nothing.
			fixture.catalog.forbidden.Store(true)
			mp.ClearCache()
			_, err = mp.Search(context.Background(), CatalogFilter{})
			assert.True(t, isMarketplaceGateError(err))
		})
	}
}

// With the plugin system off there is no marketplace, so nobody is asked and
// no notice shows.
func TestNoPromptWhileThePluginSystemIsOff(t *testing.T) {
	for _, consent := range []string{settings.MarketplaceConsentPending, settings.MarketplaceConsentImplied} {
		t.Run(consent, func(t *testing.T) {
			fixture := newConsentFixture(t)
			setConsent(true, consent)
			settings.PluginSettings.Enabled = false

			status := fixture.manager.GetConsentStatus()
			assert.False(t, status.Prompt)
			assert.False(t, status.Notice)
		})
	}
}

// Every request this package sends is built in getURL, where the gate sits.
// A new call site that builds its own request would leave the node without
// asking the gate, so it fails here until it goes through getURL.
func TestOnlyGetURLBuildsRequests(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)

	fileSet := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fileSet, name, nil, 0)
		require.NoError(t, err)

		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				// http.Get, http.NewRequest and the like, and the same
				// methods on anything named like an HTTP client, such as
				// client.Do or http.DefaultClient.Get.
				receiver := ""
				switch x := selector.X.(type) {
				case *ast.Ident:
					receiver = x.Name
				case *ast.SelectorExpr:
					receiver = x.Sel.Name
				}
				sends := false
				switch selector.Sel.Name {
				case "NewRequest", "NewRequestWithContext", "PostForm":
					sends = receiver == "http"
				case "Get", "Head", "Post", "Do":
					sends = receiver == "http" || strings.Contains(strings.ToLower(receiver), "client")
				}
				if sends {
					assert.Equal(t, "getURL", function.Name.Name,
						"%s sends a request in %s; send it through getURL", name, function.Name.Name)
				}
				return true
			})
		}
	}
}

// The answer to the marketplace disclosure is recorded only through the
// consent endpoint, RecordConsent, and decided by the boot for an
// installation that has none. Nothing else in the code base assigns it, and
// the marketplace switch, which is half of whether requests are sent, is only
// set by those two and put back by the settings save. A new writer fails
// here until it is added on purpose. Writers through reflection, such as the
// settings save and a restore, are covered by their own tests.
func TestOnlyTheConsentPathsWriteTheMarketplaceAnswer(t *testing.T) {
	allowed := map[string]map[string]bool{
		"MarketplaceConsent": {
			"internal/plugin/consent.go RecordConsent":                       true,
			"internal/kernel/marketplace_consent.go storeMarketplaceConsent": true,
		},
		"MarketplaceEnabled": {
			"internal/plugin/consent.go RecordConsent": true,
			// Keeps an administrator's "declined" against the variable.
			"internal/kernel/marketplace_consent.go classifyMarketplaceConsent": true,
			// Puts back what the page sent.
			"api/settings/section.go keepMarketplaceAnswer": true,
		},
	}

	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	found := map[string]map[string]bool{"MarketplaceConsent": {}, "MarketplaceEnabled": {}}
	fileSet := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "app" ||
				name == "docs" || name == "e2e" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fileSet, path, nil, 0)
		if err != nil {
			return err
		}
		relative, _ := filepath.Rel(root, path)
		relative = filepath.ToSlash(relative)
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			ast.Inspect(function.Body, func(node ast.Node) bool {
				var targets []ast.Expr
				switch statement := node.(type) {
				case *ast.AssignStmt:
					targets = statement.Lhs
				case *ast.UnaryExpr:
					// &x.MarketplaceConsent hands the field to a writer.
					if statement.Op == token.AND {
						targets = []ast.Expr{statement.X}
					}
				}
				for _, target := range targets {
					selector, ok := target.(*ast.SelectorExpr)
					if !ok {
						continue
					}
					field := selector.Sel.Name
					if _, watched := found[field]; !watched {
						continue
					}
					writer := relative + " " + function.Name.Name
					found[field][writer] = true
					assert.True(t, allowed[field][writer],
						"%s writes %s; the marketplace answer is recorded through RecordConsent", writer, field)
				}
				return true
			})
		}
		return nil
	})
	require.NoError(t, err)
	for field, writers := range allowed {
		for writer := range writers {
			assert.True(t, found[field][writer], "%s no longer writes %s; update this list", writer, field)
		}
	}
}
