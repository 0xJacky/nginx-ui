package certreplace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/cert"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type env struct {
	t       *testing.T
	confDir string
	db      *gorm.DB
}

// newEnv builds a configuration directory with a database file: the tests use
// the database from several goroutines.
func newEnv(t *testing.T) *env {
	t.Helper()
	confDir := useConfDir(t)
	for _, dir := range []string{"sites-available", "sites-enabled", "streams-available", "streams-enabled", "ssl"} {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, dir), 0o755))
	}
	settings.NginxSettings.PIDPath = filepath.Join(confDir, "nginx.pid")
	settings.NginxSettings.TestConfigCmd = "true"
	settings.NginxSettings.ReloadCmd = "true"
	settings.NginxSettings.RestartCmd = "true"
	require.NoError(t, os.WriteFile(settings.NginxSettings.PIDPath, []byte(strconv.Itoa(os.Getpid())), 0o644))

	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")+"?_busy_timeout=10000"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Cert{}, &model.Site{}, &model.Stream{}, &model.Namespace{},
		&model.ConfigBackup{}, &model.Notification{}, &model.ExternalNotify{}, &model.Node{}))
	model.Use(db)
	query.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		WaitForSync()
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	return &env{t: t, confDir: confDir, db: db}
}

func (e *env) path(parts ...string) string {
	return filepath.Join(append([]string{e.confDir}, parts...)...)
}

// addCert creates a certificate record with its files.
func (e *env) addCert(name string, keyType certcrypto.KeyType, domains ...string) *model.Cert {
	e.t.Helper()
	certPEM, keyPEM, err := cert.GenerateSelfSigned(cert.SelfSignedOptions{
		CommonName: domains[0], DNSNames: domains, KeyType: keyType,
	})
	require.NoError(e.t, err)
	record := &model.Cert{
		Name: name, Domains: domains, KeyType: keyType,
		SSLCertificatePath:    e.path("ssl", name, "fullchain.cer"),
		SSLCertificateKeyPath: e.path("ssl", name, "private.key"),
	}
	require.NoError(e.t, os.MkdirAll(e.path("ssl", name), 0o755))
	require.NoError(e.t, os.WriteFile(record.SSLCertificatePath, []byte(certPEM), 0o644))
	require.NoError(e.t, os.WriteFile(record.SSLCertificateKeyPath, []byte(keyPEM), 0o600))
	require.NoError(e.t, e.db.Create(record).Error)
	return record
}

func directives(records ...*model.Cert) string {
	var b strings.Builder
	for _, record := range records {
		fmt.Fprintf(&b, "    ssl_certificate %s;\n    ssl_certificate_key %s;\n",
			record.SSLCertificatePath, record.SSLCertificateKeyPath)
	}
	return b.String()
}

func server(name string, records ...*model.Cert) string {
	return "server {\n    listen 443 ssl;\n    server_name " + name + ";\n" + directives(records...) + "}\n"
}

func (e *env) write(dir, name, content string, enable bool) {
	e.t.Helper()
	require.NoError(e.t, os.WriteFile(e.path(dir+"-available", name), []byte(content), 0o640))
	if enable {
		require.NoError(e.t, os.Symlink(e.path(dir+"-available", name), e.path(dir+"-enabled", name)))
	}
}

func (e *env) read(dir, name string) string {
	e.t.Helper()
	content, err := os.ReadFile(e.path(dir+"-available", name))
	require.NoError(e.t, err)
	return string(content)
}

func (e *env) preview(id uint64) map[string]*Target {
	e.t.Helper()
	preview, err := List(id)
	require.NoError(e.t, err)
	targets := make(map[string]*Target, len(preview.Targets))
	for _, target := range preview.Targets {
		targets[target.Name] = target
	}
	return targets
}

func choose(target *Target, pairs ...int) Selection {
	return Selection{Kind: target.Kind, Name: target.Name, Revision: target.Revision, Pairs: pairs}
}

func requireCode(t *testing.T, want, got error) {
	t.Helper()
	var wantErr, gotErr *cosy.Error
	require.ErrorAs(t, want, &wantErr)
	require.ErrorAs(t, got, &gotErr)
	require.Equal(t, wantErr.Code, gotErr.Code, got.Error())
	require.Equal(t, wantErr.Scope, gotErr.Scope)
}

func TestReplaceChangesSitesAndStreamsTogether(t *testing.T) {
	e := newEnv(t)
	old := e.addCert("old", certcrypto.EC256, "*.example.com")
	next := e.addCert("next", certcrypto.EC384, "*.example.com")
	e.write("sites", "a.conf", server("a.example.com", old), true)
	e.write("sites", "b.conf", server("b.example.com", old), false)
	e.write("streams", "tls", "server {\n    listen 853 ssl;\n"+directives(old)+"}\n", true)
	e.write("sites", "untouched.conf", server("c.example.com", old), true)
	e.write("sites", "plain.conf", "server { listen 80; }\n", true)

	// The test command sees the whole batch on disk.
	seen := e.path("seen")
	settings.NginxSettings.TestConfigCmd = fmt.Sprintf("cat %q %q > %q",
		e.path("sites-available", "a.conf"), e.path("streams-available", "tls"), seen)
	reloaded := e.path("reloaded")
	settings.NginxSettings.ReloadCmd = fmt.Sprintf("touch %q", reloaded)

	targets := e.preview(next.ID)
	require.Len(t, targets, 4)
	assert.Equal(t, "old", targets["a.conf"].Pairs[0].CertificateName)
	assert.Equal(t, config.StatusDisabled, targets["b.conf"].Status)
	assert.Equal(t, site.CertificateUsageStream, targets["tls"].Kind)

	result, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{
		choose(targets["a.conf"], 0), choose(targets["b.conf"], 0), choose(targets["tls"], 0),
	}})
	require.NoError(t, err)
	require.Len(t, result.Targets, 3)
	assert.Equal(t, config.ApplyStateApplied, result.Targets[0].ApplyState)
	assert.Equal(t, config.ApplyStateNotEnabled, result.Targets[1].ApplyState)

	assert.Equal(t, server("a.example.com", next), e.read("sites", "a.conf"))
	assert.Equal(t, server("b.example.com", next), e.read("sites", "b.conf"))
	assert.Equal(t, "server {\n    listen 853 ssl;\n"+directives(next)+"}\n", e.read("streams", "tls"))
	assert.Equal(t, server("c.example.com", old), e.read("sites", "untouched.conf"))
	info, err := os.Stat(e.path("sites-available", "a.conf"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())
	_, err = os.Lstat(e.path("sites-enabled", "b.conf"))
	assert.ErrorIs(t, err, os.ErrNotExist)
	tested, err := os.ReadFile(seen)
	require.NoError(t, err)
	assert.NotContains(t, string(tested), old.SSLCertificatePath)
	assert.FileExists(t, reloaded)

	var backups []model.ConfigBackup
	require.NoError(t, e.db.Find(&backups).Error)
	require.Len(t, backups, 3)
	assert.Contains(t, backups[0].Content, old.SSLCertificatePath)

	assert.Equal(t, PairCurrent, e.preview(next.ID)["a.conf"].Pairs[0].State)
}

func TestReplaceKeepsTheOtherCertificatesOfAFile(t *testing.T) {
	e := newEnv(t)
	ec := e.addCert("ec", certcrypto.EC256, "example.com")
	rsa := e.addCert("rsa", certcrypto.RSA2048, "example.com")
	other := e.addCert("other", certcrypto.EC256, "other.example.com")
	next := e.addCert("next", certcrypto.EC384, "example.com")
	e.write("sites", "dual.conf", server("example.com", ec, rsa)+server("other.example.com", other), true)

	target := e.preview(next.ID)["dual.conf"]
	require.Len(t, target.Pairs, 3)
	assert.Equal(t, PairReady, target.Pairs[0].State)
	// The server keeps an ECDSA certificate, so a second one would push RSA out.
	assert.Equal(t, PairBlocked, target.Pairs[1].State)
	assert.Equal(t, ReasonKeyAlgorithm, target.Pairs[1].Reason)
	assert.Equal(t, []string{"other.example.com"}, target.Pairs[2].UncoveredNames)

	_, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{choose(target, 1)}})
	requireCode(t, ErrPairNotAllowed, err)

	_, err = Replace(context.Background(), next.ID, Request{Targets: []Selection{choose(target, 0)}})
	require.NoError(t, err)
	assert.Equal(t, server("example.com", next, rsa)+server("other.example.com", other), e.read("sites", "dual.conf"))

	// Once the server loads the certificate, its RSA pair stays protected.
	target = e.preview(next.ID)["dual.conf"]
	assert.Equal(t, PairCurrent, target.Pairs[0].State)
	assert.Equal(t, ReasonKeyAlgorithm, target.Pairs[1].Reason)
}

func TestReplaceRefusesTwoPairsOfOneServer(t *testing.T) {
	e := newEnv(t)
	next := e.addCert("next", certcrypto.EC384, "example.com")
	content := server("example.com", e.addCert("a", certcrypto.RSA2048, "example.com"), e.addCert("b", certcrypto.RSA3072, "example.com"))
	e.write("sites", "two.conf", content, true)
	_, err := Replace(context.Background(), next.ID,
		Request{Targets: []Selection{choose(e.preview(next.ID)["two.conf"], 0, 1)}})
	requireCode(t, ErrTwoPairsInOne, err)
	assert.Equal(t, content, e.read("sites", "two.conf"))
}

func TestReplaceRelativePath(t *testing.T) {
	e := newEnv(t)
	e.addCert("old", certcrypto.EC256, "example.com")
	next := e.addCert("next", certcrypto.EC384, "example.com")
	e.write("sites", "rel.conf", "server { server_name example.com; ssl_certificate ssl/old/fullchain.cer; ssl_certificate_key ssl/old/private.key; }", true)
	target := e.preview(next.ID)["rel.conf"]
	assert.Equal(t, "old", target.Pairs[0].CertificateName)
	_, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{choose(target, 0)}})
	require.NoError(t, err)
	assert.Equal(t, "server { server_name example.com; ssl_certificate "+next.SSLCertificatePath+
		"; ssl_certificate_key "+next.SSLCertificateKeyPath+"; }", e.read("sites", "rel.conf"))
}

func TestReplaceNeedsConfirmationForUncoveredNames(t *testing.T) {
	e := newEnv(t)
	old := e.addCert("old", certcrypto.EC256, "example.com", "www.example.com")
	next := e.addCert("next", certcrypto.EC384, "example.com")
	content := server(`example.com www.example.com _ "" ~^x\d+$ .example.com`, old)
	e.write("sites", "a.conf", content, true)
	target := e.preview(next.ID)["a.conf"]
	assert.Equal(t, []string{"www.example.com", ".example.com"}, target.Pairs[0].UncoveredNames)
	assert.Equal(t, []string{`~^x\d+$`}, target.Pairs[0].UncheckedNames)

	request := Request{Targets: []Selection{choose(target, 0)}}
	_, err := Replace(context.Background(), next.ID, request)
	requireCode(t, ErrNamesUncovered, err)
	assert.Contains(t, err.Error(), "www.example.com")
	assert.Equal(t, content, e.read("sites", "a.conf"))

	request.AcceptUncoveredNames = true
	_, err = Replace(context.Background(), next.ID, request)
	require.NoError(t, err)
	assert.NotContains(t, e.read("sites", "a.conf"), old.SSLCertificatePath)
}

// twoSites prepares two enabled sites and a request for both.
func twoSites(e *env) (next *model.Cert, before [2]string, request Request) {
	old := e.addCert("old", certcrypto.EC256, "*.example.com")
	next = e.addCert("next", certcrypto.EC384, "*.example.com")
	for i, name := range []string{"a", "b"} {
		before[i] = server(name+".example.com", old)
		e.write("sites", name, before[i], true)
	}
	targets := e.preview(next.ID)
	return next, before, Request{Targets: []Selection{choose(targets["a"], 0), choose(targets["b"], 0)}}
}

func (e *env) requireRestored(before [2]string) {
	e.t.Helper()
	for i, name := range []string{"a", "b"} {
		assert.Equal(e.t, before[i], e.read("sites", name))
		link, err := os.Readlink(e.path("sites-enabled", name))
		require.NoError(e.t, err)
		assert.Equal(e.t, e.path("sites-available", name), link)
		info, err := os.Stat(e.path("sites-available", name))
		require.NoError(e.t, err)
		assert.Equal(e.t, os.FileMode(0o640), info.Mode().Perm())
	}
}

func TestReplaceRestoresEveryFileWhenTheTestFails(t *testing.T) {
	e := newEnv(t)
	next, before, request := twoSites(e)
	reloaded := e.path("reloaded")
	settings.NginxSettings.TestConfigCmd = "echo 'nginx: [emerg] cannot load certificate' >&2; exit 1"
	settings.NginxSettings.ReloadCmd = fmt.Sprintf("touch %q", reloaded)

	_, err := Replace(context.Background(), next.ID, request)
	requireCode(t, ErrTestFailed, err)
	assert.Contains(t, err.Error(), "cannot load certificate")
	e.requireRestored(before)
	assert.NoFileExists(t, reloaded)
}

func TestReplaceRestoresEveryFileWhenTheReloadFails(t *testing.T) {
	e := newEnv(t)
	next, before, request := twoSites(e)
	marker := e.path("failed-once")
	settings.NginxSettings.ReloadCmd = fmt.Sprintf(
		"if [ ! -e %q ]; then touch %q; echo 'reload failed' >&2; exit 1; fi", marker, marker)

	_, err := Replace(context.Background(), next.ID, request)
	requireCode(t, ErrReloadFailed, err)
	e.requireRestored(before)
	assert.FileExists(t, marker)
}

func TestReplaceReportsAFailedRestore(t *testing.T) {
	e := newEnv(t)
	next, _, request := twoSites(e)
	settings.NginxSettings.ReloadCmd = "echo 'reload failed' >&2; exit 1"
	_, err := Replace(context.Background(), next.ID, request)
	requireCode(t, ErrRollbackFailed, err)
}

func TestReplaceRestoresEveryFileWhenAWriteFails(t *testing.T) {
	e := newEnv(t)
	next, before, request := twoSites(e)
	tested := e.path("tested")
	settings.NginxSettings.TestConfigCmd = fmt.Sprintf("touch %q", tested)

	restore := nginx.UseRootedTargetFilesystemForTesting("/")
	defer restore()
	failed := false
	defer nginx.FailTargetFilesystemForTesting(func(op, path string) error {
		if op == "WriteFile" && filepath.Base(path) == "b" && !failed {
			failed = true
			// A connection that drops during the write leaves a part of it.
			require.NoError(t, os.WriteFile(path, []byte("server {"), 0o640))
			return errors.New("connection lost")
		}
		return nil
	})()

	_, err := Replace(context.Background(), next.ID, request)
	require.True(t, failed)
	requireCode(t, ErrWriteFailed, err)
	assert.Contains(t, err.Error(), "connection lost")
	e.requireRestored(before)
	assert.NoFileExists(t, tested)
}

func TestReplaceWritesNothingWithoutABackup(t *testing.T) {
	e := newEnv(t)
	next, before, request := twoSites(e)
	require.NoError(t, e.db.Migrator().DropTable(&model.ConfigBackup{}))
	_, err := Replace(context.Background(), next.ID, request)
	requireCode(t, ErrBackupFailed, err)
	e.requireRestored(before)
}

func TestReplaceRefusesChangedTargets(t *testing.T) {
	for name, change := range map[string]func(e *env, next *model.Cert){
		"content": func(e *env, _ *model.Cert) {
			require.NoError(e.t, os.WriteFile(e.path("sites-available", "b"),
				[]byte(e.read("sites", "b")+"# edited\n"), 0o640))
		},
		"deleted": func(e *env, _ *model.Cert) {
			require.NoError(e.t, os.Remove(e.path("sites-available", "b")))
		},
		"disabled": func(e *env, _ *model.Cert) {
			require.NoError(e.t, os.Remove(e.path("sites-enabled", "b")))
		},
		"managed by an ingress": func(e *env, _ *model.Cert) {
			require.NoError(e.t, e.db.Create(&model.Site{Path: e.path("sites-available", "b"), ManagedBy: "ingress:x"}).Error)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			next, before, request := twoSites(e)
			change(e, next)
			_, err := Replace(context.Background(), next.ID, request)
			requireCode(t, ErrTargetsChanged, err)
			assert.Contains(t, err.Error(), "b")
			assert.Equal(t, before[0], e.read("sites", "a"), "the unchanged target must not be written")
		})
	}
}

func TestReplaceRefusesAReissuedCertificate(t *testing.T) {
	e := newEnv(t)
	next, before, request := twoSites(e)
	certPEM, keyPEM, err := cert.GenerateSelfSigned(cert.SelfSignedOptions{
		CommonName: "*.example.com", DNSNames: []string{"*.example.com"}, KeyType: certcrypto.EC384,
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(next.SSLCertificatePath, []byte(certPEM), 0o644))
	require.NoError(t, os.WriteFile(next.SSLCertificateKeyPath, []byte(keyPEM), 0o600))
	_, err = Replace(context.Background(), next.ID, request)
	requireCode(t, ErrTargetsChanged, err)
	e.requireRestored(before)
}

func TestReplaceBlockedTargets(t *testing.T) {
	e := newEnv(t)
	old := e.addCert("old", certcrypto.EC256, "example.com")
	next := e.addCert("next", certcrypto.EC384, "example.com")
	content := server("example.com", old)

	e.write("sites", "maintenance", content, false)
	require.NoError(t, os.WriteFile(e.path("sites-enabled", "maintenance"+site.MaintenanceSuffix), []byte(content), 0o644))
	e.write("sites", "ingress", content, true)
	require.NoError(t, e.db.Create(&model.Site{Path: e.path("sites-available", "ingress"), ManagedBy: "ingress:x"}).Error)
	e.write("sites", "copy", content, false)
	require.NoError(t, os.WriteFile(e.path("sites-enabled", "copy"), []byte(content), 0o644))
	e.write("sites", "broken", content+"server {", false)
	require.NoError(t, os.WriteFile(e.path("sites-available", "passwords"), []byte("user:{hash}\n"), 0o600))

	targets := e.preview(next.ID)
	assert.NotContains(t, targets, "passwords")
	for name, reason := range map[string]Reason{
		"maintenance": ReasonMaintenance, "ingress": ReasonIngress, "copy": ReasonEnabledCopy, "broken": ReasonUnreadable,
	} {
		require.Contains(t, targets, name)
		assert.Equal(t, reason, targets[name].Reason, name)
		before := e.read("sites", name)
		_, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{choose(targets[name], 0)}})
		requireCode(t, ErrPairNotAllowed, err)
		assert.Equal(t, before, e.read("sites", name))
	}
}

func TestReplaceRefusesOtherNames(t *testing.T) {
	e := newEnv(t)
	next, before, request := twoSites(e)
	secret := e.path("nginx.conf")
	require.NoError(t, os.WriteFile(secret, []byte(before[0]), 0o644))
	require.NoError(t, os.Symlink("a", e.path("sites-available", "alias")))

	for _, name := range []string{"../nginx.conf", "/a", " a", "a ", ".", "..", "", `..\nginx.conf`, "sites/../a", "a\x00"} {
		selection := request.Targets[0]
		selection.Name = name
		_, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{selection}})
		require.Error(t, err, "%q", name)
	}
	selection := request.Targets[0]
	selection.Kind = "config"
	_, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{selection}})
	requireCode(t, ErrInvalidTarget, err)

	// The same file twice, by its name and through a link.
	_, err = Replace(context.Background(), next.ID, Request{Targets: []Selection{request.Targets[0], request.Targets[0]}})
	requireCode(t, ErrInvalidTarget, err)
	alias := e.preview(next.ID)["alias"]
	require.NotNil(t, alias)
	_, err = Replace(context.Background(), next.ID, Request{Targets: []Selection{request.Targets[0], choose(alias, 0)}})
	requireCode(t, ErrInvalidTarget, err)

	_, err = Replace(context.Background(), next.ID, Request{})
	requireCode(t, ErrNothingChosen, err)
	for _, pairs := range [][]int{{-1}, {1}, {0, 0}} {
		selection := request.Targets[0]
		selection.Pairs = pairs
		_, err = Replace(context.Background(), next.ID, Request{Targets: []Selection{selection}})
		requireCode(t, ErrPairNotAllowed, err)
	}
	e.requireRestored(before)
	content, err := os.ReadFile(secret)
	require.NoError(t, err)
	assert.Equal(t, before[0], string(content))
}

// A site or stream file that links out of its directory is not written.
func TestReplaceRefusesAFileOutsideTheConfigurationDirectory(t *testing.T) {
	e := newEnv(t)
	old := e.addCert("old", certcrypto.EC256, "example.com")
	next := e.addCert("next", certcrypto.EC384, "example.com")
	outside := filepath.Join(t.TempDir(), "outside")
	require.NoError(t, os.WriteFile(outside, []byte(server("example.com", old)), 0o644))
	require.NoError(t, os.Symlink(outside, e.path("sites-available", "link")))
	assert.Equal(t, ReasonUnreadable, e.preview(next.ID)["link"].Reason)
	_, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{
		{Kind: site.CertificateUsageSite, Name: "link", Revision: "x", Pairs: []int{0}},
	}})
	requireCode(t, ErrInvalidTarget, err)
}

func TestListRefusesUnusableCertificates(t *testing.T) {
	e := newEnv(t)
	_, err := List(404)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)

	delegated := e.addCert("delegated", certcrypto.EC256, "example.com")
	require.NoError(t, e.db.Model(delegated).Update("delegated_node_id", 3).Error)
	_, err = List(delegated.ID)
	requireCode(t, ErrCertDelegated, err)

	pending := &model.Cert{Name: "pending"}
	require.NoError(t, e.db.Create(pending).Error)
	_, err = List(pending.ID)
	requireCode(t, ErrCertUnusable, err)

	// The key of another certificate.
	mixed, other := e.addCert("mixed", certcrypto.EC256, "example.com"), e.addCert("other", certcrypto.EC256, "example.com")
	require.NoError(t, e.db.Model(mixed).Update("ssl_certificate_key_path", other.SSLCertificateKeyPath).Error)
	_, err = List(mixed.ID)
	requireCode(t, ErrCertUnusable, err)

	outside := e.addCert("outside", certcrypto.EC256, "example.com")
	require.NoError(t, e.db.Model(outside).Update("ssl_certificate_path", filepath.Join(t.TempDir(), "a.cer")).Error)
	_, err = List(outside.ID)
	requireCode(t, ErrCertUnusable, err)
}

// Files only other nodes serve are changed without testing the local Nginx.
func TestReplaceRemoteDeployDoesNotTouchTheLocalNginx(t *testing.T) {
	e := newEnv(t)
	old := e.addCert("old", certcrypto.EC256, "example.com")
	next := e.addCert("next", certcrypto.EC384, "example.com")
	e.write("sites", "remote", server("example.com", old), false)
	namespace := &model.Namespace{Name: "remote", DeployMode: model.DeployModeRemote, SyncNodeIds: []uint64{99}}
	require.NoError(t, e.db.Create(namespace).Error)
	require.NoError(t, e.db.Create(&model.Site{Path: e.path("sites-available", "remote"), NamespaceID: namespace.ID, RemoteEnabled: true}).Error)
	settings.NginxSettings.TestConfigCmd = "false"

	target := e.preview(next.ID)["remote"]
	assert.True(t, target.RemoteDeploy)
	assert.Equal(t, 1, target.SyncNodes)
	assert.Equal(t, config.StatusEnabled, target.Status)
	result, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{choose(target, 0)}})
	require.NoError(t, err)
	assert.Equal(t, config.ApplyStateNotEnabled, result.Targets[0].ApplyState)
	assert.Equal(t, server("example.com", next), e.read("sites", "remote"))
}

// Of two batches for the same sites, one wins as a whole and the other changes
// nothing.
func TestConcurrentBatchesDoNotMix(t *testing.T) {
	e := newEnv(t)
	first, _, _ := twoSites(e)
	second := e.addCert("second", certcrypto.EC384, "*.example.com")
	settings.NginxSettings.TestConfigCmd = "sleep 0.05"

	records := []*model.Cert{first, second}
	requests := make([]Request, 2)
	for i, record := range records {
		targets := e.preview(record.ID)
		requests[i] = Request{Targets: []Selection{choose(targets["a"], 0), choose(targets["b"], 0)}}
	}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range records {
		wg.Go(func() { _, errs[i] = Replace(context.Background(), records[i].ID, requests[i]) })
	}
	wg.Wait()

	winner := 0
	if errs[0] != nil {
		winner = 1
	}
	require.NoError(t, errs[winner])
	requireCode(t, ErrTargetsChanged, errs[1-winner])
	assert.Equal(t, server("a.example.com", records[winner]), e.read("sites", "a"))
	assert.Equal(t, server("b.example.com", records[winner]), e.read("sites", "b"))
}

// A save that lands between the preview and the batch is kept.
func TestReplaceWaitsForASaveAndThenRefuses(t *testing.T) {
	e := newEnv(t)
	next, before, request := twoSites(e)
	release := config.LockApply()
	done := make(chan error, 1)
	go func() {
		_, err := Replace(context.Background(), next.ID, request)
		done <- err
	}()
	saved := before[1] + "# saved\n"
	require.NoError(t, site.SaveLocked(context.Background(), "b", saved, true, 0, nil, model.PostSyncActionReloadNginx))
	release()
	requireCode(t, ErrTargetsChanged, <-done)
	site.WaitForSync()
	assert.Equal(t, before[0], e.read("sites", "a"))
	assert.Equal(t, saved, e.read("sites", "b"))
}

// Restricted directives a file already holds do not stop the replacement, and
// stay as they are.
func TestReplaceKeepsRestrictedDirectives(t *testing.T) {
	e := newEnv(t)
	old := e.addCert("old", certcrypto.EC256, "example.com")
	next := e.addCert("next", certcrypto.EC384, "example.com")
	content := "server {\n    server_name example.com;\n    js_content main.hello;\n" + directives(old) + "}\n"
	e.write("sites", "js", content, true)
	require.Error(t, config.ValidateConfigFile(e.path("sites-available", "js"), content))
	_, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{choose(e.preview(next.ID)["js"], 0)}})
	require.NoError(t, err)
	assert.Equal(t, "server {\n    server_name example.com;\n    js_content main.hello;\n"+directives(next)+"}\n", e.read("sites", "js"))
}

// Without knowing the key type of the other certificate of a server block, the
// replacement could push it out.
func TestReplaceRefusesNextToAnUnknownKeyType(t *testing.T) {
	e := newEnv(t)
	next := e.addCert("next", certcrypto.EC384, "example.com")
	rsa := e.addCert("rsa", certcrypto.RSA2048, "example.com")
	dir := t.TempDir()
	foreign := &model.Cert{SSLCertificatePath: filepath.Join(dir, "ec.pem"), SSLCertificateKeyPath: filepath.Join(dir, "ec.key")}
	e.write("sites", "dual", server("example.com", rsa, foreign), true)
	e.write("sites", "single", server("example.com", foreign), true)

	targets := e.preview(next.ID)
	assert.Equal(t, ReasonUnknownKey, targets["dual"].Pairs[0].Reason)
	// The unreadable one can go: the server keeps a certificate of another type.
	assert.Equal(t, PairReady, targets["dual"].Pairs[1].State)
	assert.Equal(t, PairReady, targets["single"].Pairs[0].State)
	_, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{choose(targets["dual"], 0)}})
	requireCode(t, ErrPairNotAllowed, err)
}

// A file Nginx loads is tested even when the site does not count as enabled.
func TestReplaceTestsEveryLoadedFile(t *testing.T) {
	e := newEnv(t)
	old := e.addCert("old", certcrypto.EC256, "example.com")
	next := e.addCert("next", certcrypto.EC384, "example.com")
	content := server("example.com", old)
	e.write("sites", "renamed", content, false)
	require.NoError(t, os.Symlink(e.path("sites-available", "renamed"), e.path("sites-enabled", "00-renamed")))
	for name, enabled := range map[string]string{"hard": "hard", "hard-renamed": "00-hard"} {
		e.write("sites", name, content, false)
		require.NoError(t, os.Link(e.path("sites-available", name), e.path("sites-enabled", enabled)))
	}
	e.write("sites", "moved", content, true)
	namespace := &model.Namespace{Name: "remote", DeployMode: model.DeployModeRemote}
	require.NoError(t, e.db.Create(namespace).Error)
	require.NoError(t, e.db.Create(&model.Site{Path: e.path("sites-available", "moved"), NamespaceID: namespace.ID}).Error)
	settings.NginxSettings.TestConfigCmd = "false"

	for name, status := range map[string]config.Status{
		"renamed": config.StatusDisabled, "moved": config.StatusDisabled,
		"hard": config.StatusEnabled, "hard-renamed": config.StatusDisabled,
	} {
		target := e.preview(next.ID)[name]
		assert.Equal(t, status, target.Status, name)
		assert.True(t, target.Loaded, name)
		_, err := Replace(context.Background(), next.ID, Request{Targets: []Selection{choose(target, 0)}})
		requireCode(t, ErrTestFailed, err)
		assert.Equal(t, content, e.read("sites", name))
	}
}

func TestListReportsUnreadableFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	e := newEnv(t)
	next := e.addCert("next", certcrypto.EC384, "example.com")
	e.write("sites", "secret", server("example.com", next), true)
	require.NoError(t, os.Chmod(e.path("sites-available", "secret"), 0))
	require.NoError(t, os.Symlink(e.path("ssl"), e.path("sites-available", "directory")))
	targets := e.preview(next.ID)
	require.Contains(t, targets, "secret")
	assert.Equal(t, ReasonUnreadable, targets["secret"].Reason)
	assert.NotContains(t, targets, "directory")
}
