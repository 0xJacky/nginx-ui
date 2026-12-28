package certadvisory

import (
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRegistryIDsAreStable(t *testing.T) {
	want := []string{
		"must_staple_unsupported", "ca_discontinued", "auto_renewal_disabled",
		"client_auth_eku_removed", "validation_unavailable", "renewal_interval_too_long",
		"renew_after_issuance_too_short",
	}
	var got []string
	for _, rule := range Rules() {
		got = append(got, rule.ID)
		assert.NotNil(t, rule.Stages, "%s: stages are always a list", rule.ID)
		if rule.Scope == ScopeNode {
			assert.NotNil(t, rule.detectNode, rule.ID)
		} else {
			assert.NotNil(t, rule.detect, rule.ID)
		}
	}
	assert.Equal(t, want, got)

	mustStaple, ok := RuleByID(RuleMustStapleUnsupported)
	require.True(t, ok)
	assert.Equal(t, SeverityError, mustStaple.Severity)
	assert.Equal(t, FixAuto, mustStaple.Fix)
	assert.Equal(t, date(2025, time.May, 7), *mustStaple.EffectiveFrom)

	interval, _ := RuleByID(RuleRenewalIntervalTooLong)
	assert.Equal(t, []Stage{
		{ValidityDays: 64, EffectiveFrom: date(2027, time.February, 10)},
		{ValidityDays: 45, EffectiveFrom: date(2028, time.February, 16)},
	}, interval.Stages)

	_, ok = RuleByID("*")
	assert.False(t, ok)
}

func TestIdentifyCA(t *testing.T) {
	tests := []struct {
		dir  string
		want CA
	}{
		{letsEncryptDir, CALetsEncrypt},
		{letsEncryptStagingDir, CALetsEncrypt},
		{"HTTPS://ACME-V02.API.LETSENCRYPT.ORG/directory", CALetsEncrypt},
		{zeroSSLDir, CAZeroSSL},
		{googleDir, CAGoogleTrustServices},
		{"https://dv.acme-v02.test-api.pki.goog/directory", CAGoogleTrustServices},
		{buypassDir, CABuypass},
		{buypassTestDir, CABuypass},
		{customDir, CAOther},
		// Matching is by host, not by a substring of the URL.
		{"https://acme.example.net/letsencrypt.org/directory", CAOther},
		{"https://api.buypass.com.example.net/acme/directory", CAOther},
		{"", CAOther},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, identifyCA(tt.dir), tt.dir)
	}
}

func TestCertificateRules(t *testing.T) {
	tests := []struct {
		name     string
		cert     func(env *testEnv) *model.Cert
		defaults string
		want     []string
		check    func(t *testing.T, findings []Finding)
	}{
		{
			name: "must-staple with the default Let's Encrypt directory",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("staple.example.com")
				c.MustStaple = true
				return c
			},
			want: []string{RuleMustStapleUnsupported},
			check: func(t *testing.T, findings []Finding) {
				assert.Equal(t, SeverityError, findings[0].Severity)
				assert.Equal(t, StateActive, findings[0].State)
				assert.Equal(t, FixAuto, findings[0].Fix)
				assert.Equal(t, letsEncryptDir, findings[0].Details["ca_dir"])
			},
		},
		{
			name: "must-staple with the Let's Encrypt staging account",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("staple.example.com")
				c.MustStaple, c.ACMEUserID = true, env.user("staging")
				return c
			},
			want: []string{RuleMustStapleUnsupported},
		},
		{
			name: "must-staple with another CA",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("staple.example.com")
				c.MustStaple, c.ACMEUserID = true, env.user("zerossl")
				return c
			},
		},
		{
			name: "must-staple with a delegated certificate",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("staple.example.com")
				c.MustStaple, c.ChallengeMethod, c.DelegatedNodeID = true, model.CertChallengeMethodDNS01, 7
				return c
			},
			want: []string{RuleMustStapleUnsupported, RuleValidationUnavailable},
		},
		{
			name: "Buypass production account",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("buypass.example.com")
				c.ACMEUserID = env.user("buypass")
				return c
			},
			want: []string{RuleCADiscontinued},
			check: func(t *testing.T, findings []Finding) {
				assert.Equal(t, FixGuided, findings[0].Fix)
				assert.Equal(t, CABuypass, findings[0].Details["ca"])
			},
		},
		{
			name: "Buypass test account",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("buypass.example.com")
				c.ACMEUserID = env.user("buypass_test")
				return c
			},
			want: []string{RuleCADiscontinued},
		},
		{
			name:     "Buypass as the default directory",
			cert:     func(env *testEnv) *model.Cert { return managedCert("buypass.example.com") },
			defaults: buypassDir,
			want:     []string{RuleCADiscontinued},
		},
		{
			name: "a deleted ACME account falls back to the default directory",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("gone.example.com")
				c.ACMEUserID = 9999
				return c
			},
			defaults: buypassDir,
			want:     []string{RuleCADiscontinued},
		},
		{
			name: "renewal switched off",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("manual.example.com")
				c.AutoCert = model.AutoCertDisabled
				return c
			},
			want: []string{RuleAutoRenewalDisabled},
		},
		{
			name: "renewal paused with its configuration",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("paused.example.com")
				c.AutoCert = model.AutoCertPaused
				return c
			},
		},
		{
			name: "DNS-01 without a credential",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("dns.example.com")
				c.ChallengeMethod = model.CertChallengeMethodDNS01
				return c
			},
			want: []string{RuleValidationUnavailable},
			check: func(t *testing.T, findings []Finding) {
				assert.Equal(t, ReasonDNSCredentialMissing, findings[0].Details["reason"])
			},
		},
		{
			name: "DNS-01 with a deleted credential",
			cert: func(env *testEnv) *model.Cert {
				credential := &model.DnsCredential{Name: "old", ProviderCode: "cloudflare"}
				require.NoError(t, env.db.Create(credential).Error)
				require.NoError(t, env.db.Delete(credential).Error)
				c := managedCert("dns.example.com")
				c.ChallengeMethod, c.DnsCredentialID = model.CertChallengeMethodDNS01, credential.ID
				return c
			},
			want: []string{RuleValidationUnavailable},
			check: func(t *testing.T, findings []Finding) {
				assert.Equal(t, ReasonDNSCredentialMissing, findings[0].Details["reason"])
			},
		},
		{
			name: "DNS-01 with a provider no plugin offers",
			cert: func(env *testEnv) *model.Cert {
				credential := &model.DnsCredential{Name: "ali", ProviderCode: "alidns"}
				require.NoError(t, env.db.Create(credential).Error)
				c := managedCert("dns.example.com")
				c.ChallengeMethod, c.DnsCredentialID = model.CertChallengeMethodDNS01, credential.ID
				return c
			},
			want: []string{RuleValidationUnavailable},
			check: func(t *testing.T, findings []Finding) {
				assert.Equal(t, ReasonDNSProviderUnavailable, findings[0].Details["reason"])
				assert.Equal(t, "alidns", findings[0].Details["provider_code"])
			},
		},
		{
			name: "DNS-01 with an offered provider",
			cert: func(env *testEnv) *model.Cert {
				credential := &model.DnsCredential{Name: "cf", ProviderCode: "cloudflare"}
				require.NoError(t, env.db.Create(credential).Error)
				c := managedCert("dns.example.com")
				c.ChallengeMethod, c.DnsCredentialID = model.CertChallengeMethodDNS01, credential.ID
				return c
			},
		},
		{
			name: "HTTP-01 is not checked",
			cert: func(env *testEnv) *model.Cert { return managedCert("http.example.com") },
		},
		{
			name: "uploaded certificate",
			cert: func(env *testEnv) *model.Cert {
				return &model.Cert{Name: "upload", Domains: []string{"upload.example.com"}, MustStaple: true,
					ACMEUserID: env.user("buypass")}
			},
		},
		{
			name: "self-signed certificate",
			cert: func(env *testEnv) *model.Cert {
				return &model.Cert{Name: "self", Domains: []string{"self.example.com"}, AutoCert: model.AutoCertSelfSigned,
					MustStaple: true}
			},
		},
		{
			name: "synced certificate",
			cert: func(env *testEnv) *model.Cert {
				return &model.Cert{Name: "synced", Domains: []string{"synced.example.com"}, AutoCert: model.AutoCertSync,
					ChallengeMethod: model.CertChallengeMethodDNS01, MustStaple: true}
			},
		},
		{
			name: "certificate without domains",
			cert: func(env *testEnv) *model.Cert {
				c := managedCert("empty")
				c.Domains, c.MustStaple, c.AutoCert = nil, true, model.AutoCertDisabled
				return c
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := setupTest(t)
			if tt.defaults != "" {
				// The default ACME user follows the directory in the settings.
				settingsCADir(t, tt.defaults)
			}
			c := env.create(t, tt.cert(env))

			findings := findingsOf(evaluateAll(t), c.ID)
			want := tt.want
			if want == nil {
				want = []string{}
			}
			assert.Equal(t, want, append([]string{}, ruleIDs(findings)...))
			for _, finding := range findings {
				assert.Equal(t, c.Name, finding.CertName)
				assert.False(t, finding.Ignored)
				assert.NotNil(t, finding.Details)
			}
			if tt.check != nil && len(findings) > 0 {
				tt.check(t, findings)
			}
		})
	}
}

func TestEvaluateSelectedCertificatesSkipsNodeRules(t *testing.T) {
	env := setupTest(t)
	settingsRenewalInterval(t, 40)
	c := managedCert("staple.example.com")
	c.MustStaple = true
	env.create(t, c)

	result, err := Evaluate(Options{Now: testNow, Certs: []*model.Cert{c}})
	require.NoError(t, err)
	assert.Equal(t, []string{RuleMustStapleUnsupported}, ruleIDs(result.Findings))

	whole := evaluateAll(t)
	assert.Equal(t, []string{RuleMustStapleUnsupported, RuleRenewalIntervalTooLong}, ruleIDs(whole.Findings))

	// Out of scope certificates cost no query at all.
	result, err = Evaluate(Options{Now: testNow, Certs: []*model.Cert{{Name: "upload"}}})
	require.NoError(t, err)
	assert.Empty(t, result.Findings)
}

func TestClientAuthEKURule(t *testing.T) {
	env := setupTest(t)

	// Let's Encrypt leaf that still carries clientAuth, presented to an
	// upstream through a snippet.
	lePath := env.writeLeaf(t, "le.example.com", true)
	le := managedCert("le.example.com")
	le.SSLCertificatePath = lePath
	env.create(t, le)
	env.writeConfig(t, "snippets", "upstream_mtls.conf", "proxy_ssl_certificate "+lePath+";\n")
	env.writeConfig(t, "sites-available", "app.conf",
		"server { listen 443 ssl; location / { include "+env.confDir+"/snippets/upstream_mtls.conf; proxy_pass https://backend; } }\n")

	// ZeroSSL leaf without clientAuth used by a gRPC upstream in a stream
	// and a uwsgi upstream in a site, through a relative path.
	zsPath := env.writeLeaf(t, "zs.example.com", false)
	zs := managedCert("zs.example.com")
	zs.SSLCertificatePath, zs.ACMEUserID = zsPath, env.user("zerossl")
	env.create(t, zs)
	env.writeConfig(t, "streams-available", "grpc.conf", "server { listen 9000; grpc_ssl_certificate "+zsPath+"; }\n")
	env.writeConfig(t, "sites-available", "uwsgi.conf", "server { location / { uwsgi_ssl_certificate ssl/zs.example.com/fullchain.cer; } }\n")

	// Google Trust Services leaf served as a server certificate only.
	gtsPath := env.writeLeaf(t, "gts.example.com", true)
	gts := managedCert("gts.example.com")
	gts.SSLCertificatePath, gts.ACMEUserID = gtsPath, env.user("google")
	env.create(t, gts)
	env.writeConfig(t, "sites-available", "gts.conf", "server { listen 443 ssl; ssl_certificate "+gtsPath+"; }\n")

	// Another CA presented to an upstream.
	otherPath := env.writeLeaf(t, "other.example.com", false)
	other := managedCert("other.example.com")
	other.SSLCertificatePath, other.ACMEUserID = otherPath, env.user("custom")
	env.create(t, other)
	env.writeConfig(t, "sites-available", "other.conf", "server { location / { proxy_ssl_certificate "+otherPath+"; } }\n")

	// An uploaded certificate presented to an upstream is out of scope.
	uploadPath := env.writeLeaf(t, "upload.example.com", false)
	env.create(t, &model.Cert{Name: "upload", Domains: []string{"upload.example.com"}, SSLCertificatePath: uploadPath})
	env.writeConfig(t, "sites-available", "upload.conf", "server { location / { proxy_ssl_certificate "+uploadPath+"; } }\n")

	result := evaluateAll(t)

	leFindings := findingsOf(result, le.ID)
	require.Equal(t, []string{RuleClientAuthEKURemoved}, ruleIDs(leFindings))
	assert.Equal(t, FixManual, leFindings[0].Fix)
	assert.Equal(t, date(2026, time.February, 11), *leFindings[0].EffectiveFrom)
	assert.Equal(t, StateActive, leFindings[0].State)
	assert.Equal(t, true, leFindings[0].Details["leaf_has_client_auth"])
	usedBy := leFindings[0].Details["used_by"]
	require.Len(t, usedBy, 1)
	assert.Contains(t, []string{"app.conf"}, nameOf(t, usedBy, 0))

	zsFindings := findingsOf(result, zs.ID)
	require.Equal(t, []string{RuleClientAuthEKURemoved}, ruleIDs(zsFindings))
	assert.Equal(t, date(2025, time.October, 14), *zsFindings[0].EffectiveFrom)
	assert.Equal(t, false, zsFindings[0].Details["leaf_has_client_auth"])
	require.Len(t, zsFindings[0].Details["used_by"], 2)

	assert.Empty(t, findingsOf(result, gts.ID), "a served certificate keeps working without clientAuth")
	assert.Empty(t, findingsOf(result, other.ID), "only CAs that dropped clientAuth are reported")

	// Before the Let's Encrypt date the finding is upcoming.
	early, err := Evaluate(Options{Now: date(2026, time.January, 1)})
	require.NoError(t, err)
	assert.Equal(t, StateUpcoming, findingsOf(early, le.ID)[0].State)
	assert.Equal(t, StateActive, findingsOf(early, zs.ID)[0].State)
}

func nameOf(t *testing.T, usedBy any, index int) string {
	t.Helper()
	usages, ok := usedBy.([]siteUsage)
	require.True(t, ok, "used_by is %T", usedBy)
	return usages[index].Name
}

func TestRenewalIntervalRule(t *testing.T) {
	tests := []struct {
		name         string
		interval     int
		now          time.Time
		profile      string
		user         string
		wantValidity int
		wantState    State
	}{
		{name: "default interval before the 45 day window", interval: 30, now: testNow},
		{name: "default interval when the 45 day window opens", interval: 30, now: date(2027, time.November, 18),
			wantValidity: 45, wantState: StateUpcoming},
		{name: "default interval day before the 45 day window", interval: 30, now: date(2027, time.November, 17)},
		{name: "default interval after 45 days", interval: 30, now: date(2028, time.February, 16), wantValidity: 45, wantState: StateActive},
		{name: "long interval before the 64 day window", interval: 40, now: date(2026, time.November, 11)},
		{name: "long interval inside the 64 day window", interval: 40, now: date(2026, time.November, 12),
			wantValidity: 64, wantState: StateUpcoming},
		{name: "long interval after 64 days", interval: 40, now: date(2027, time.March, 1), wantValidity: 64, wantState: StateActive},
		{name: "long interval inside the 45 day window keeps the active stage", interval: 40, now: date(2027, time.December, 1),
			wantValidity: 64, wantState: StateActive},
		{name: "long interval after 45 days", interval: 40, now: date(2028, time.March, 1), wantValidity: 45, wantState: StateActive},
		{name: "short interval", interval: 22, now: date(2029, time.January, 1)},
		{name: "explicit classic profile", interval: 40, now: testNow, profile: "classic", wantValidity: 64, wantState: StateUpcoming},
		{name: "other profile", interval: 40, now: testNow, profile: "shortlived"},
		{name: "other CA", interval: 40, now: testNow, user: "zerossl"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := setupTest(t)
			settingsRenewalInterval(t, tt.interval)
			c := managedCert("le.example.com")
			c.Profile = tt.profile
			if tt.user != "" {
				c.ACMEUserID = env.user(tt.user)
			}
			env.create(t, c)
			// Out of scope certificates never count.
			env.create(t, &model.Cert{Name: "upload", Domains: []string{"upload.example.com"}})

			result, err := Evaluate(Options{Now: tt.now})
			require.NoError(t, err)
			node := findingsOf(result, 0)
			if tt.wantValidity == 0 {
				assert.Empty(t, node)
				return
			}
			require.Len(t, node, 1)
			finding := node[0]
			assert.Equal(t, RuleRenewalIntervalTooLong, finding.RuleID)
			assert.Equal(t, tt.wantState, finding.State)
			assert.Equal(t, tt.wantValidity, finding.Details["validity_days"])
			assert.Equal(t, tt.interval, finding.Details["threshold_days"])
			assert.Equal(t, finding.EffectiveFrom.Format(time.DateOnly), finding.Details["stage_date"])
			assert.Equal(t, []uint64{c.ID}, finding.Details["cert_ids"])
		})
	}

	t.Run("no managed certificate", func(t *testing.T) {
		setupTest(t)
		settingsRenewalInterval(t, 60)
		assert.Empty(t, evaluateAll(t).Findings)
	})
}

func TestRenewAfterIssuanceRule(t *testing.T) {
	tests := []struct {
		name     string
		days     int
		profile  string
		user     string
		autoCert int
		want     int
	}{
		{name: "off", days: 0},
		{name: "every day", days: 1, want: 1},
		{name: "just below a week", days: 6, want: 6},
		{name: "a week", days: 7},
		{name: "15 days", days: 15},
		{name: "out of range counts as off", days: -1},
		{name: "45-day profile", days: 3, profile: "tlsserver", want: 3},
		{name: "short-lived profile", days: 3, profile: "shortlived"},
		{name: "other CA", days: 3, user: "zerossl"},
		{name: "paused renewal", days: 3, autoCert: model.AutoCertPaused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := setupTest(t)
			settings.CertSettings.RenewAfterIssuanceDays = tt.days
			c := managedCert("le.example.com")
			c.AutoCert = model.AutoCertEnabled
			c.Profile = tt.profile
			if tt.autoCert != 0 {
				c.AutoCert = tt.autoCert
			}
			if tt.user != "" {
				c.ACMEUserID = env.user(tt.user)
			}
			env.create(t, c)

			node := findingsOf(evaluateAll(t), 0)
			if tt.want == 0 {
				assert.Empty(t, node)
				return
			}
			require.Len(t, node, 1)
			finding := node[0]
			assert.Equal(t, RuleRenewAfterIssuanceTooShort, finding.RuleID)
			assert.Equal(t, SeverityWarning, finding.Severity)
			assert.Equal(t, StateActive, finding.State)
			assert.Nil(t, finding.EffectiveFrom)
			assert.Equal(t, map[string]any{
				"renew_after_days": tt.want, "min_renew_after_days": 7, "cert_ids": []uint64{c.ID},
			}, finding.Details)
			assert.Equal(t, tt.want, notificationFor(finding).Details.(map[string]any)["days"])
		})
	}
}

func TestEvaluateWithoutDatabase(t *testing.T) {
	model.Use(nil)
	_, err := Evaluate(Options{})
	assert.ErrorIs(t, err, ErrDatabaseNotInitialized)
}

func TestDeletedCertificateIgnoresAreLeftOut(t *testing.T) {
	env := setupTest(t)
	c := env.create(t, managedCert("gone.example.com"))
	_, err := AddIgnore(IgnoreRequest{CertID: c.ID, RuleID: model.CertAdvisoryRuleAll}, 1)
	require.NoError(t, err)
	// A deletion path that does not clean up after itself.
	require.NoError(t, env.db.Session(&gorm.Session{}).Delete(&model.Cert{}, c.ID).Error)

	assert.Empty(t, evaluateAll(t).Ignores)
	require.NoError(t, purgeDeletedCertificateRecords(env.db))
	var count int64
	require.NoError(t, env.db.Model(&model.CertAdvisoryIgnore{}).Count(&count).Error)
	assert.Zero(t, count)
}
