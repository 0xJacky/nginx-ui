package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/certadvisory"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const testLetsEncryptDir = "https://acme-v02.api.letsencrypt.org/directory"

type advisoryCLIEnv struct {
	db          *gorm.DB
	letsEncrypt *model.AcmeUser
}

// setupAdvisoryCLI opens a test database in place of the one of app.ini and
// points the Nginx configuration at an empty directory. The renewal threshold
// of 20 days is at most half of every Let's Encrypt lifetime stage, so the
// node level rule never reports, whatever the date.
func setupAdvisoryCLI(t *testing.T) *advisoryCLIEnv {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&model.Cert{}, &model.AcmeUser{}, &model.DnsCredential{},
		&model.CertAdvisoryIgnore{}, &model.CertAdvisoryNotice{},
		&model.Site{}, &model.Stream{}, &model.Namespace{},
	))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() { model.Use(nil) })

	confDir := t.TempDir()
	for _, dir := range []string{"sites-available", "sites-enabled", "streams-available", "streams-enabled"} {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, dir), 0o755))
	}
	previousNginx, previousCert := *settings.NginxSettings, *settings.CertSettings
	settings.NginxSettings.ConfigDir = confDir
	settings.CertSettings.CADir = ""
	settings.CertSettings.RenewalInterval = 20
	t.Cleanup(func() {
		*settings.NginxSettings, *settings.CertSettings = previousNginx, previousCert
	})

	previousOpen := openCertDatabase
	openCertDatabase = func(*cli.Command) error { return nil }
	t.Cleanup(func() { openCertDatabase = previousOpen })

	user := &model.AcmeUser{Name: "letsencrypt", Email: "le@example.com", CADir: testLetsEncryptDir}
	require.NoError(t, db.Create(user).Error)
	return &advisoryCLIEnv{db: db, letsEncrypt: user}
}

// createCert stores a Let's Encrypt HTTP-01 certificate issued by Nginx UI
// with automatic renewal on, after edit.
func (env *advisoryCLIEnv) createCert(t *testing.T, name string, edit func(*model.Cert)) *model.Cert {
	t.Helper()
	c := &model.Cert{
		Name:            name,
		Domains:         []string{name},
		ChallengeMethod: model.CertChallengeMethodHTTP01,
		AutoCert:        model.AutoCertEnabled,
		ACMEUserID:      env.letsEncrypt.ID,
	}
	if edit != nil {
		edit(c)
	}
	require.NoError(t, env.db.Create(c).Error)
	return c
}

func mustStaple(c *model.Cert) { c.MustStaple = true }

// runCertCLI runs "nginx-ui cert ARGS" on a fresh command tree.
func runCertCLI(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cert := &cli.Command{Name: "cert", Commands: []*cli.Command{
		certAuditCommand(), certIgnoreCommand(), certUnignoreCommand(), certFixCommand(),
	}}
	return runTestCLI(cert, args...)
}

func runTestCLI(command *cli.Command, args ...string) (string, string, error) {
	var stdout, stderr bytes.Buffer
	root := &cli.Command{
		Name:      "nginx-ui",
		Writer:    &stdout,
		ErrWriter: &stderr,
		Commands:  []*cli.Command{command},
		// Keep the exit status as the error instead of exiting the test.
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
	}
	err := root.Run(context.Background(), append([]string{"nginx-ui", command.Name}, args...))
	return stdout.String(), stderr.String(), err
}

func exitCode(err error) int {
	var exitCoder cli.ExitCoder
	if errors.As(err, &exitCoder) {
		return exitCoder.ExitCode()
	}
	if err != nil {
		return 1
	}
	return 0
}

func TestParseAdvisorySelector(t *testing.T) {
	tests := []struct {
		name     string
		cert     string
		allCerts bool
		rule     string
		want     advisorySelector
		wantErr  string
	}{
		{name: "one rule of one certificate", cert: " 7 ", rule: " must_staple_unsupported ",
			want: advisorySelector{Cert: "7", RuleID: "must_staple_unsupported"}},
		{name: "every rule of one certificate", cert: "example.com", rule: "*",
			want: advisorySelector{Cert: "example.com", RuleID: "*"}},
		{name: "one rule for every certificate", allCerts: true, rule: "auto_renewal_disabled",
			want: advisorySelector{RuleID: "auto_renewal_disabled"}},
		{name: "rule missing", cert: "7", wantErr: "--rule is required"},
		{name: "both selectors", cert: "7", allCerts: true, rule: "ca_discontinued", wantErr: "only one of"},
		{name: "no selector", rule: "ca_discontinued", wantErr: "--all-certs for every certificate"},
		{name: "every rule of every certificate", allCerts: true, rule: "*", wantErr: "needs --cert"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseAdvisorySelector(tt.cert, tt.allCerts, tt.rule)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestCertAdvisoryCommandsAreRegistered(t *testing.T) {
	for name, flags := range map[string][]string{
		"audit":    {"json", "rule", "include-ignored"},
		"ignore":   {"cert", "all-certs", "rule", "reason"},
		"unignore": {"cert", "all-certs", "rule", "id"},
		"fix":      {"cert", "rule"},
	} {
		command := findCertTestCommand(t, name)
		var names []string
		for _, flag := range command.Flags {
			names = append(names, flag.Names()...)
		}
		assert.ElementsMatch(t, flags, names, name)
	}
}

func TestCertAuditExitStatus(t *testing.T) {
	env := setupAdvisoryCLI(t)

	// An uploaded certificate is never checked.
	require.NoError(t, env.db.Create(&model.Cert{Name: "uploaded", MustStaple: true}).Error)
	stdout, _, err := runCertCLI(t, "audit")
	require.NoError(t, err)
	assert.Equal(t, "No certificate advisory needs action.\n", stdout)

	stapled := env.createCert(t, "staple.example.com", mustStaple)
	stdout, _, err = runCertCLI(t, "audit")
	assert.Equal(t, ExitCodeAdvisoryFindings, exitCode(err))
	assert.Empty(t, err.Error(), "the findings are the output, the exit status needs no message")
	assert.Contains(t, stdout, fmt.Sprintf("staple.example.com (#%d)", stapled.ID))
	assert.Contains(t, stdout, certadvisory.RuleMustStapleUnsupported)
	assert.Contains(t, stdout, "since 2025-05-07")
	assert.Contains(t, stdout, certadvisory.DocsURL(certadvisory.RuleMustStapleUnsupported))
	assert.Contains(t, stdout, "1 need action, 0 ignored.")

	// Rule filter: another rule has nothing to report.
	_, _, err = runCertCLI(t, "audit", "--rule", certadvisory.RuleCADiscontinued)
	require.NoError(t, err)

	// A real error keeps its own exit status.
	_, _, err = runCertCLI(t, "audit", "--rule", "no_such_rule")
	require.ErrorContains(t, err, `unknown rule "no_such_rule"`)
	assert.Equal(t, 1, exitCode(err))
}

func TestCertAuditJSON(t *testing.T) {
	env := setupAdvisoryCLI(t)
	stapled := env.createCert(t, "staple.example.com", func(c *model.Cert) {
		c.MustStaple, c.AutoCert = true, model.AutoCertDisabled
	})
	_, _, err := runCertCLI(t, "ignore", "--cert", "staple.example.com", "--rule", certadvisory.RuleAutoRenewalDisabled, "--reason", "manual")
	require.NoError(t, err)

	stdout, _, err := runCertCLI(t, "audit", "--json")
	assert.Equal(t, ExitCodeAdvisoryFindings, exitCode(err))

	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(stdout), &raw))
	assert.ElementsMatch(t, []string{"rules", "findings", "ignores", "counts"}, mapKeys(raw))

	var report certAdvisoryReport
	require.NoError(t, json.Unmarshal([]byte(stdout), &report))
	assert.Len(t, report.Rules, len(certadvisory.Rules()))
	assert.Equal(t, certadvisory.Counts{NeedsAction: 1, Ignored: 1}, report.Counts)
	require.Len(t, report.Findings, 1, "ignored findings are left out")
	assert.Equal(t, certadvisory.RuleMustStapleUnsupported, report.Findings[0].RuleID)
	assert.Equal(t, stapled.ID, report.Findings[0].CertID)
	require.Len(t, report.Ignores, 1)
	assert.Equal(t, "manual", report.Ignores[0].Reason)

	stdout, _, err = runCertCLI(t, "audit", "--json", "--include-ignored", "--rule", certadvisory.RuleAutoRenewalDisabled)
	require.NoError(t, err, "the only finding of the rule is ignored")
	require.NoError(t, json.Unmarshal([]byte(stdout), &report))
	assert.Equal(t, certadvisory.Counts{Ignored: 1}, report.Counts)
	require.Len(t, report.Findings, 1)
	assert.True(t, report.Findings[0].Ignored)
}

// certAuditDebugChildEnv holds the app.ini of the child process that runs the
// real "cert audit --json": opening the database goes through the settings
// and the migrations, which are process-wide, and only a process has a
// standard output to check.
const certAuditDebugChildEnv = "NGINX_UI_TEST_CERT_AUDIT_DEBUG_CHILD"

// runCertAuditChild runs "cert audit --json" with the app.ini at confPath in
// a child process and returns what it wrote and its exit status.
func runCertAuditChild(t *testing.T, confPath string) (stdout, stderr string, status int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCertAuditJSONIsValidWhenRunModeIsDebug$")
	// Settings from the environment of the developer must not reach the child.
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, settings.EnvPrefix) {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, certAuditDebugChildEnv+"="+confPath)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		require.NoError(t, err)
	}
	return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
}

// With RunMode = debug, the default of app.example.ini, GORM logs every
// statement and the application logger its debug lines, both to standard
// output. The report there must stay parseable.
func TestCertAuditJSONIsValidWhenRunModeIsDebug(t *testing.T) {
	if confPath := os.Getenv(certAuditDebugChildEnv); confPath != "" {
		root := &cli.Command{
			Name:     "nginx-ui",
			Flags:    []cli.Flag{&cli.StringFlag{Name: "config"}},
			Commands: []*cli.Command{CertCommand},
			// Keep the exit status as the error, to exit below.
			ExitErrHandler: func(context.Context, *cli.Command, error) {},
		}
		err := root.Run(context.Background(), []string{"nginx-ui", "--config", confPath, "cert", "audit", "--json"})
		if code := exitCode(err); code != 0 && code != ExitCodeAdvisoryFindings {
			fmt.Fprintln(os.Stderr, "cert audit failed:", err)
		}
		// Exit before the test binary prints its own summary to standard output.
		os.Exit(exitCode(err))
	}

	dir := t.TempDir()
	// The Nginx configuration directory has no sites-available, which the
	// scan of the certificate usage reports in a debug line.
	confDir := filepath.Join(dir, "nginx")
	require.NoError(t, os.MkdirAll(confDir, 0o755))
	confPath := filepath.Join(dir, "app.ini")
	require.NoError(t, os.WriteFile(confPath, []byte(
		"[app]\nPageSize = 20\n[server]\nPort = 9000\nRunMode = debug\n"+
			// As in setupAdvisoryCLI: the node level rule never reports, whatever the date.
			"[cert]\nRenewalInterval = 20\n[nginx]\nConfigDir = "+confDir+"\n"), 0o600))

	requireReport := func(stdout string) certAdvisoryReport {
		t.Helper()
		var raw map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(stdout), &raw), "standard output must hold the report only:\n%s", stdout)
		assert.ElementsMatch(t, []string{"rules", "findings", "ignores", "counts"}, mapKeys(raw))
		var report certAdvisoryReport
		require.NoError(t, json.Unmarshal([]byte(stdout), &report))
		return report
	}

	// A new database: every migration statement is logged.
	stdout, stderr, status := runCertAuditChild(t, confPath)
	require.Equal(t, 0, status, "stdout:\n%s\nstderr:\n%s", stdout, stderr)
	assert.Empty(t, requireReport(stdout).Findings)
	assert.Contains(t, stderr, "cert_advisory_ignores", "the statements are logged, so the run was in debug mode")

	// A managed certificate with a finding: evaluating it scans the
	// configurations, which logs through the application logger.
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "database.db")), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.Cert{
		Name:               "staple.example.com",
		Filename:           "staple.example.com",
		Domains:            []string{"staple.example.com"},
		ChallengeMethod:    model.CertChallengeMethodHTTP01,
		AutoCert:           model.AutoCertEnabled,
		MustStaple:         true,
		SSLCertificatePath: filepath.Join(confDir, "ssl", "staple.example.com", "fullchain.cer"),
	}).Error)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	stdout, stderr, status = runCertAuditChild(t, confPath)
	require.Equal(t, ExitCodeAdvisoryFindings, status, "stdout:\n%s\nstderr:\n%s", stdout, stderr)
	// Only the findings of the certificate: a node level rule depends on the date.
	var ruleIDs []string
	for _, finding := range requireReport(stdout).Findings {
		if finding.CertID != 0 {
			ruleIDs = append(ruleIDs, finding.RuleID)
		}
	}
	assert.Equal(t, []string{certadvisory.RuleMustStapleUnsupported}, ruleIDs)
	assert.Contains(t, stderr, "Skipping certificate usage scan", "the debug line is logged, on standard error")
}

func mapKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	return keys
}

func TestCertAuditSkipsTheDNSProviderCheckOffline(t *testing.T) {
	env := setupAdvisoryCLI(t)
	credential := &model.DnsCredential{Name: "plugin", ProviderCode: "provider-from-a-plugin"}
	require.NoError(t, env.db.Create(credential).Error)
	env.createCert(t, "plugin.example.com", func(c *model.Cert) {
		c.ChallengeMethod, c.DnsCredentialID = model.CertChallengeMethodDNS01, credential.ID
	})

	stdout, stderr, err := runCertCLI(t, "audit")
	require.NoError(t, err, "a provider this process cannot see is not reported")
	assert.Equal(t, "No certificate advisory needs action.\n", stdout)
	assert.Contains(t, stderr, "of 1 DNS-01 certificate(s)")
	assert.Contains(t, stderr, "nginx-ui ctl certificates audit")

	// A missing credential is in the database, so it is still reported.
	env.createCert(t, "gone.example.com", func(c *model.Cert) {
		c.ChallengeMethod, c.DnsCredentialID = model.CertChallengeMethodDNS01, 999
	})
	stdout, _, err = runCertCLI(t, "audit", "--json")
	assert.Equal(t, ExitCodeAdvisoryFindings, exitCode(err))
	var report certAdvisoryReport
	require.NoError(t, json.Unmarshal([]byte(stdout), &report))
	require.Len(t, report.Findings, 1)
	assert.Equal(t, "gone.example.com", report.Findings[0].CertName)
	assert.Equal(t, certadvisory.ReasonDNSCredentialMissing, report.Findings[0].Details["reason"])
}

func TestCertIgnoreUnignoreRoundTrip(t *testing.T) {
	env := setupAdvisoryCLI(t)
	stapled := env.createCert(t, "staple.example.com", mustStaple)

	stdout, _, err := runCertCLI(t, "ignore", "--cert", "staple.example.com", "--rule", certadvisory.RuleMustStapleUnsupported)
	require.NoError(t, err)
	assert.Equal(t, `Ignored must_staple_unsupported of certificate "staple.example.com" (#1) (ignore #1). `+
		`It stays ignored until "nginx-ui cert unignore --id 1".`+"\n", stdout)

	stdout, _, err = runCertCLI(t, "ignore", "--cert", "1", "--rule", certadvisory.RuleMustStapleUnsupported)
	require.NoError(t, err)
	assert.Contains(t, stdout, "Already ignored")

	stdout, _, err = runCertCLI(t, "audit")
	require.NoError(t, err, "an ignored finding does not fail the audit")
	assert.Equal(t, "No certificate advisory needs action. 1 ignored, list them with --include-ignored.\n", stdout)
	stdout, _, err = runCertCLI(t, "audit", "--include-ignored")
	require.NoError(t, err)
	assert.Contains(t, stdout, "since 2025-05-07, ignored (#1)")

	stdout, _, err = runCertCLI(t, "unignore", "--cert", "staple.example.com", "--rule", certadvisory.RuleMustStapleUnsupported)
	require.NoError(t, err)
	assert.Equal(t, `Restored must_staple_unsupported of certificate "staple.example.com" (#1) (removed ignore #1).`+"\n", stdout)
	_, _, err = runCertCLI(t, "audit")
	assert.Equal(t, ExitCodeAdvisoryFindings, exitCode(err))

	_, _, err = runCertCLI(t, "unignore", "--cert", "staple.example.com", "--rule", certadvisory.RuleMustStapleUnsupported)
	require.ErrorContains(t, err, "is not ignored")

	// Every rule of the certificate, then by id.
	stdout, _, err = runCertCLI(t, "ignore", "--cert", "staple.example.com", "--rule", "*")
	require.NoError(t, err)
	assert.Contains(t, stdout, `every advisory of certificate "staple.example.com"`)
	_, _, err = runCertCLI(t, "audit")
	require.NoError(t, err)
	ignore, err := findIgnore(stapled.ID, model.CertAdvisoryRuleAll)
	require.NoError(t, err)
	require.NotNil(t, ignore)
	stdout, _, err = runCertCLI(t, "unignore", "--id", fmt.Sprint(ignore.ID))
	require.NoError(t, err)
	assert.Contains(t, stdout, "Restored every advisory of certificate")
	ignore, err = findIgnore(stapled.ID, model.CertAdvisoryRuleAll)
	require.NoError(t, err)
	assert.Nil(t, ignore)
	_, _, err = runCertCLI(t, "unignore", "--id", "999")
	require.ErrorContains(t, err, "no ignore has the id 999")

	// The rule for every certificate.
	stdout, _, err = runCertCLI(t, "ignore", "--all-certs", "--rule", certadvisory.RuleMustStapleUnsupported)
	require.NoError(t, err)
	assert.Contains(t, stdout, "must_staple_unsupported for every certificate")
	_, _, err = runCertCLI(t, "audit")
	require.NoError(t, err)
	stdout, _, err = runCertCLI(t, "unignore", "--all-certs", "--rule", certadvisory.RuleMustStapleUnsupported)
	require.NoError(t, err)
	assert.Contains(t, stdout, "Restored must_staple_unsupported for every certificate")

	// The node level rule takes --all-certs, never a certificate.
	stdout, _, err = runCertCLI(t, "ignore", "--all-certs", "--rule", certadvisory.RuleRenewalIntervalTooLong)
	require.NoError(t, err)
	assert.Contains(t, stdout, "renewal_interval_too_long (node level)")
	_, _, err = runCertCLI(t, "ignore", "--cert", "1", "--rule", certadvisory.RuleRenewalIntervalTooLong)
	require.ErrorContains(t, err, "applies to the node")

	_, _, err = runCertCLI(t, "ignore", "--cert", "1", "--rule", "no_such_rule")
	require.ErrorContains(t, err, "unknown certificate advisory: no_such_rule")
	_, _, err = runCertCLI(t, "ignore", "--cert", "missing.example.com", "--rule", certadvisory.RuleMustStapleUnsupported)
	require.ErrorContains(t, err, `no certificate has the id or name "missing.example.com"`)
	_, _, err = runCertCLI(t, "unignore", "--id", "1", "--rule", certadvisory.RuleMustStapleUnsupported)
	require.ErrorContains(t, err, "use either --id")
}

func TestFindCertificate(t *testing.T) {
	env := setupAdvisoryCLI(t)
	named := env.createCert(t, "shared", nil)
	env.createCert(t, "shared", nil)
	unnamed := env.createCert(t, "", func(c *model.Cert) { c.Domains = []string{"unnamed.example.com"} })
	numeric := env.createCert(t, "404", nil)

	got, err := findCertificate(" 1 ")
	require.NoError(t, err)
	assert.Equal(t, named.ID, got.ID)

	_, err = findCertificate("shared")
	require.ErrorContains(t, err, `2 certificates are named "shared" (#1, #2); use the id`)

	got, err = findCertificate("unnamed.example.com")
	require.NoError(t, err)
	assert.Equal(t, unnamed.ID, got.ID)

	// A number that is no id is tried as a name.
	got, err = findCertificate("404")
	require.NoError(t, err)
	assert.Equal(t, numeric.ID, got.ID)
}

func TestCertFix(t *testing.T) {
	env := setupAdvisoryCLI(t)
	c := env.createCert(t, "fix.example.com", func(c *model.Cert) {
		c.MustStaple, c.AutoCert = true, model.AutoCertDisabled
	})

	stdout, _, err := runCertCLI(t, "fix", "--cert", "fix.example.com", "--rule", certadvisory.RuleMustStapleUnsupported)
	require.NoError(t, err)
	assert.Contains(t, stdout, `Fixed must_staple_unsupported of certificate "fix.example.com" (#1): turned OCSP Must-Staple off.`)
	assert.Contains(t, stdout, "A reissue is still required")

	stdout, _, err = runCertCLI(t, "fix", "--cert", "1", "--rule", certadvisory.RuleAutoRenewalDisabled)
	require.NoError(t, err)
	assert.Equal(t, `Fixed auto_renewal_disabled of certificate "fix.example.com" (#1): turned automatic renewal on.`+"\n", stdout)

	stored, err := query.Cert.FirstByID(c.ID)
	require.NoError(t, err)
	assert.False(t, stored.MustStaple)
	assert.Equal(t, model.AutoCertEnabled, stored.AutoCert)

	_, _, err = runCertCLI(t, "audit")
	require.NoError(t, err)

	_, _, err = runCertCLI(t, "fix", "--cert", "1", "--rule", certadvisory.RuleMustStapleUnsupported)
	require.ErrorContains(t, err, "has no must_staple_unsupported advisory")
	_, _, err = runCertCLI(t, "fix", "--cert", "1", "--rule", certadvisory.RuleCADiscontinued)
	require.ErrorContains(t, err, "has no automatic fix")
}
