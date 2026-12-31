package storedmessages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cert/dns"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const (
	currentSecret  = "inv3nted-current-secret"
	replacedSecret = "inv3nted-replaced-secret"
)

func setupDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/test.db"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(model.GenerateAllModel()...))

	previousDB, previousSecret := model.UseDB(), settings.CryptoSettings.Secret
	model.Use(db)
	settings.CryptoSettings.Secret = "stored-messages-test"
	t.Cleanup(func() {
		model.Use(previousDB)
		settings.CryptoSettings.Secret = previousSecret
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func clean() {
	CleanMessages(context.Background())
	CleanHistory(context.Background())
}

func column(t *testing.T, db *gorm.DB, table, name string, id uint64) string {
	t.Helper()
	var value string
	require.NoError(t, db.Table(table).Where("id = ?", id).Select(name).Scan(&value).Error)
	return value
}

// messageCases are the messages every place with a plain text can hold.
var messageCases = []struct{ name, stored, want string }{
	{"current secret", "plugin rpc error: login with " + currentSecret + " failed", "plugin rpc error: " + Removed},
	{"replaced secret", "plugin rpc error: login with\n" + replacedSecret + " failed", "plugin rpc error: " + Removed},
	{"behind a text of Nginx UI", "obtain cert error: [a.test] plugin rpc error: " + replacedSecret, "obtain cert error: [a.test] plugin rpc error: " + Removed},
	{"plugin without a secret", "plugin rpc error: bucket not found", "plugin rpc error: " + Removed},
	{"not from a plugin", "dial tcp 192.0.2.1:443: connect: connection refused", "dial tcp 192.0.2.1:443: connect: connection refused"},
	{"unclear, with a current secret", "refused " + currentSecret, "refused " + settings.RedactedSensitiveValue},
	{"private key", "bad key -----BEGIN PRIVATE KEY-----\nAAAA", "bad key " + settings.RedactedSensitiveValue},
	{"empty", "", ""},
}

func TestPlainMessages(t *testing.T) {
	config := map[string]string{"token": currentSecret, "bucket": "backups"}
	for place, create := range map[string]func(message string) any{
		"auto_backups.last_backup_error": func(message string) any {
			return &model.AutoBackup{Name: "a", StorageType: "plugin:x", StorageConfig: config, LastBackupStatus: model.BackupStatusFailed, LastBackupError: message}
		},
		"blocklist_sources.last_message": func(message string) any {
			return &model.BlocklistSource{Name: "a", Kind: "plugin:x", Config: config, LastStatus: model.RefreshStatusFailed, LastMessage: message}
		},
		"upstream_discoveries.last_message": func(message string) any {
			return &model.UpstreamDiscovery{UpstreamName: "a", Kind: "plugin:x", Service: "s", Config: config, LastStatus: model.RefreshStatusFailed, LastMessage: message}
		},
		"certs.last_error": func(message string) any {
			return &model.Cert{Name: "a", Status: model.CertStatusFailure, LastError: message}
		},
		"certs.last_auto_renew_error": func(message string) any {
			return &model.Cert{Name: "a", LastAutoRenewError: message}
		},
		"plugins.last_error": func(message string) any {
			return &model.Plugin{PluginID: "com.example.gone", Settings: map[string]any{"token": currentSecret, "level": 3}, LastError: message}
		},
		"cert_deployments.message": func(message string) any {
			return &model.CertDeployment{TargetID: 1, CertID: 1, Status: model.CertDeploymentFailed, Message: message, Attempts: 4}
		},
	} {
		table, name, _ := strings.Cut(place, ".")
		for _, tt := range messageCases {
			t.Run(place+"/"+tt.name, func(t *testing.T) {
				db := setupDatabase(t)
				// Every place shares the secrets of all configurations.
				require.NoError(t, db.Create(&model.CertDeployTarget{Name: "t", Kind: "plugin:x", Config: config}).Error)
				require.NoError(t, db.Create(create(tt.stored)).Error)
				before := map[string]any{}
				require.NoError(t, db.Table(table).Where("id = 1").Take(&before).Error)

				clean()

				after := map[string]any{}
				require.NoError(t, db.Table(table).Where("id = 1").Take(&after).Error)
				assert.Equal(t, tt.want, column(t, db, table, name, 1))
				// The status, the time and everything else stay.
				delete(before, name)
				delete(after, name)
				assert.Equal(t, before, after)
			})
		}
	}
}

func TestDeletedRows(t *testing.T) {
	db := setupDatabase(t)
	row := &model.BlocklistSource{Name: "a", Kind: "plugin:x", LastMessage: "plugin rpc error: " + replacedSecret}
	require.NoError(t, db.Create(row).Error)
	require.NoError(t, db.Delete(row).Error)
	clean()
	assert.NotContains(t, column(t, db, "blocklist_sources", "last_message", row.ID), replacedSecret)
}

func TestSuccessfulDeployment(t *testing.T) {
	db := setupDatabase(t)
	require.NoError(t, db.Create(&[]model.CertDeployment{
		{TargetID: 1, CertID: 1, Status: model.CertDeploymentOK, Message: "uploaded with " + replacedSecret, Attempts: 1},
		{TargetID: 1, CertID: 1, Status: model.CertDeploymentOK, Attempts: 1},
	}).Error)
	clean()
	assert.Equal(t, Removed, column(t, db, "cert_deployments", "message", 1))
	assert.Empty(t, column(t, db, "cert_deployments", "message", 2))
}

func TestWordings(t *testing.T) {
	c := cleaner{}
	for stored, want := range map[string]string{
		"storage config field token is invalid: " + replacedSecret:                                 "storage config field " + Removed,
		"deploy target config field token is invalid: " + replacedSecret:                           "deploy target config field " + Removed,
		"blocklist source config field token is invalid: " + replacedSecret:                        "blocklist source config field " + Removed,
		"discovery provider config field token is invalid: " + replacedSecret:                      "discovery provider config field " + Removed,
		"probe field token is invalid: " + replacedSecret:                                          "probe field " + Removed,
		"probe plugin:redis failed: " + replacedSecret:                                             "probe plugin:redis failed: " + Removed,
		"plugin handshake failed: " + replacedSecret:                                               "plugin handshake failed: " + Removed,
		"grpcbridge: transport unavailable: " + replacedSecret:                                     "grpcbridge: transport unavailable: " + Removed,
		"plugin handshake failed: context deadline exceeded":                                       "plugin handshake failed: context deadline exceeded",
		"grpcbridge: transport unavailable: the gRPC channel of the plugin is down":                "grpcbridge: transport unavailable: the gRPC channel of the plugin is down",
		"storage config field url is invalid: it is required":                                      "storage config field url is invalid: it is required",
		"plugin handshake failed: jsonrpc: connection closed":                                      "plugin handshake failed: jsonrpc: connection closed",
		"grpcbridge: transport unavailable: connecting to 127.0.0.1:9 failed (SHUTDOWN)":           "grpcbridge: transport unavailable: connecting to 127.0.0.1:9 failed (SHUTDOWN)",
		"plugin rpc error: connecting to redis://:" + replacedSecret + "@db failed (ECONNREFUSED)": "plugin rpc error: " + Removed,
		"plugin api version is incompatible: plugin speaks api version 2, host speaks 1":           "plugin api version is incompatible: plugin speaks api version 2, host speaks 1",
		"plugin stopped answering pings":                                                           "plugin stopped answering pings",
		"12 entries written, nginx reloaded":                                                       "12 entries written, nginx reloaded",
		"429: too many certificates already issued for a.test":                                     "429: too many certificates already issued for a.test",
	} {
		assert.Equal(t, want, c.text(stored))
		assert.Equal(t, want, c.text(want), "a second run")
	}
}

// The renewal compares this error with the stored one.
func TestInterruptedIssuanceStaysRecognizable(t *testing.T) {
	const interrupted = "the certificate was issued and saved, but an internal error stopped the steps after that, see the log of Nginx UI"
	c := cleaner{}
	assert.Equal(t, interrupted, c.text(interrupted))
	assert.True(t, strings.HasPrefix(c.text(interrupted+" (plugin rpc error: x)"), interrupted))
}

func TestCertificateLog(t *testing.T) {
	line := func(message string, args map[string]any) string {
		encoded, err := json.Marshal(map[string]any{"message": message, "args": args})
		require.NoError(t, err)
		return string(encoded)
	}
	start := `{"message":"[Nginx UI] Preparing lego configurations"}`
	end := `{"message":"[Nginx UI] Finished"}`
	log := strings.Join([]string{
		start,
		line(`time=2026-01-01T00:00:00Z level=WARN msg="dns01: the plugin did not report its propagation timings" plugin=a provider=b error="bad `+replacedSecret+"\"\n", nil),
		line(`time=2026-01-01T00:00:00Z level=INFO msg="dns01: the record has not propagated yet" detail="asked with `+replacedSecret+"\"\n", nil),
		line("[Nginx UI] failed: %{error}", map[string]any{"error": "plugin rpc error: " + replacedSecret}),
		"2026-01-01 00:00:00 [Error] obtain cert error: one or more domains had a problem:",
		"[a.test] plugin rpc error: the service said",
		`{"message":"key ` + replacedSecret + ` is unknown"}`,
		replacedSecret,
		"2026-01-01 00:00:01 [Error] acme: rate limited",
		end,
	}, "\n")

	db := setupDatabase(t)
	require.NoError(t, db.Create(&model.Cert{Name: "a", Log: log}).Error)
	require.NoError(t, db.Create(&model.Cert{Name: "b", Log: start + "\n" + end}).Error)
	clean()

	got := column(t, db, "certs", "log", 1)
	assert.NotContains(t, got, replacedSecret)
	assert.Equal(t, 4, strings.Count(got, Removed))
	lines := strings.Split(got, "\n")
	assert.Equal(t, start, lines[0])
	assert.Equal(t, []string{
		"2026-01-01 00:00:00 [Error] obtain cert error: one or more domains had a problem:",
		"[a.test] plugin rpc error: " + Removed,
		"2026-01-01 00:00:01 [Error] acme: rate limited",
		end,
	}, lines[4:])
	assert.Equal(t, start+"\n"+end, column(t, db, "certs", "log", 2))
}

func TestDDNS(t *testing.T) {
	db := setupDatabase(t)
	now := time.Now().UTC()
	add := func(name, message string) *model.DnsDomain {
		domain := &model.DnsDomain{Domain: name, DnsCredentialID: 1, DDNSConfig: &model.DDNSConfig{
			Enabled: true, LastRunAt: &now, LastError: message,
			Targets: []model.DDNSRecordTarget{{ID: currentSecret, Name: "www", Type: "A"}},
		}}
		require.NoError(t, db.Create(domain).Error)
		return domain
	}
	require.NoError(t, db.Create(&model.DnsCredential{Config: &dns.Config{Configuration: &dns.Configuration{
		Credentials: map[string]string{"API_TOKEN": currentSecret},
	}}}).Error)
	fromPlugin := add("a.test", "record 1 missing; 2: plugin rpc error: "+replacedSecret)
	unclear := add("b.test", "2: refused "+currentSecret)
	other := add("c.test", "record 1 missing")
	require.NoError(t, db.Create(&model.DnsDomain{Domain: "d.test", DnsCredentialID: 1}).Error)
	unchanged := column(t, db, "dns_domains", "ddns_config", other.ID)
	clean()

	for _, tt := range []struct {
		domain *model.DnsDomain
		want   string
	}{
		{fromPlugin, "record 1 missing; 2: plugin rpc error: " + Removed},
		{unclear, "2: refused " + settings.RedactedSensitiveValue},
	} {
		want := *tt.domain.DDNSConfig
		want.LastError = tt.want
		var got model.DnsDomain
		require.NoError(t, db.First(&got, tt.domain.ID).Error)
		// Only the message changes, a record id is none.
		assert.Equal(t, &want, got.DDNSConfig)
	}
	assert.Equal(t, unchanged, column(t, db, "dns_domains", "ddns_config", other.ID))
}

func TestIngressStatus(t *testing.T) {
	db := setupDatabase(t)
	ingress := &model.Ingress{Name: "a", Status: model.IngressStatus{Phase: "failed", CertID: 1<<60 + 1, Conditions: []model.IngressCondition{
		{Type: "CertReady", Reason: "IssueFailed", Message: "plugin rpc error: " + replacedSecret},
		{Type: "Applied", Status: true, Message: "ok"},
	}}}
	require.NoError(t, db.Create(ingress).Error)
	clean()
	var got model.Ingress
	require.NoError(t, db.First(&got, ingress.ID).Error)
	want := ingress.Status
	want.Conditions = []model.IngressCondition{want.Conditions[0], want.Conditions[1]}
	want.Conditions[0].Message = "plugin rpc error: " + Removed
	assert.Equal(t, want, got.Status)
}

func TestNotifications(t *testing.T) {
	db := setupDatabase(t)
	require.NoError(t, db.Create(&model.Plugin{PluginID: "com.example.gone", Settings: map[string]any{"token": currentSecret}}).Error)
	require.NoError(t, db.Create(&model.SiteConfig{SiteName: "probed.test", ProbeKind: "plugin:redis", ProbeConfig: map[string]string{"password": currentSecret}}).Error)
	require.NoError(t, db.Create(&model.SiteConfig{SiteName: "http.test"}).Error)

	const large = json.Number("1234567890123456789")
	add := func(title, content string, details any) uint64 {
		row := &model.Notification{Type: model.NotificationError, Title: title, Content: content, Details: details}
		require.NoError(t, db.Create(row).Error)
		return row.ID
	}
	failed := add("Auto Backup Storage Failed", "Backup task %{backup_name} failed", map[string]any{
		"backup_id": large, "backup_name": "nightly", "error": "plugin rpc error: " + replacedSecret,
	})
	response := map[string]any{"scope": "plugin", "code": 55017, "message": "plugin rpc error: {0}", "params": []string{replacedSecret}}
	encoded, err := json.Marshal(response)
	require.NoError(t, err)
	renewal := add("Renew Certificate Error", "failed", map[string]any{
		"response": response, "nested": string(encoded), "list": "[" + string(encoded) + "]",
		"outer": map[string]any{"message": "obtain cert error: {0}", "params": []string{"plugin rpc error: " + replacedSecret}},
	})
	content := add("Sync Certificate Error", "plugin rpc error: "+replacedSecret, nil)
	probe := add(siteAlerts[0], "Site %{site}", map[string]any{"site": "probed.test", "error": "NOAUTH " + replacedSecret, "target": "redis://probed.test"})
	recovered := add(siteAlerts[1], "Site %{site}", map[string]any{"site": "probed.test", "error": "slow with " + replacedSecret})
	silent := add(siteAlerts[0], "Site %{site}", map[string]any{"site": "probed.test", "error": "the probe reported the target as down"})
	http := add(siteAlerts[0], "Site %{site}", map[string]any{"site": "http.test", "error": "connection refused"})
	own := add("com.example.gone", "using "+currentSecret, map[string]any{"a": []any{currentSecret, true, nil}})
	other := add("Rename Remote Site Error", "Rename site <a> failed", map[string]any{"name": "backups", "id": large})
	read := func(name string, id uint64) string { return column(t, db, "notifications", name, id) }
	unchanged := map[uint64]string{silent: read("details", silent), http: read("details", http), other: read("details", other)}

	clean()

	assert.JSONEq(t, `{"backup_id":1234567890123456789,"backup_name":"nightly","error":"plugin rpc error: `+Removed+`"}`, read("details", failed))
	assert.Contains(t, read("details", failed), string(large))
	assert.NotContains(t, read("details", renewal), replacedSecret)
	var details struct {
		Response, Outer struct {
			Message string
			Params  []string
		}
		List string
	}
	require.NoError(t, json.Unmarshal([]byte(read("details", renewal)), &details))
	assert.Equal(t, "plugin rpc error: {0}", details.Response.Message)
	assert.Equal(t, []string{Removed}, details.Response.Params)
	assert.JSONEq(t, `[{"scope":"plugin","code":55017,"message":"plugin rpc error: {0}","params":["`+Removed+`"]}]`, details.List)
	assert.Equal(t, []string{"plugin rpc error: " + Removed}, details.Outer.Params)
	assert.Equal(t, "plugin rpc error: "+Removed, read("content", content))
	assert.JSONEq(t, `{"site":"probed.test","error":"`+Removed+`","target":"redis://probed.test"}`, read("details", probe))
	assert.JSONEq(t, `{"site":"probed.test","error":"`+Removed+`"}`, read("details", recovered))
	assert.Equal(t, "using "+settings.RedactedSensitiveValue, read("content", own))
	assert.JSONEq(t, `{"a":["`+settings.RedactedSensitiveValue+`",true,null]}`, read("details", own))
	for id, want := range unchanged {
		assert.Equal(t, want, read("details", id))
	}
	assert.Equal(t, "Rename site <a> failed", read("content", other))
}

func TestManyNotifications(t *testing.T) {
	db := setupDatabase(t)
	rows := make([]model.Notification, 2*batchSize+1)
	for i := range rows {
		rows[i] = model.Notification{Title: "t", Details: map[string]any{"error": fmt.Sprintf("plugin rpc error: %d %s", i, replacedSecret)}}
	}
	require.NoError(t, db.CreateInBatches(rows, 100).Error)
	clean()
	var left int64
	require.NoError(t, db.Table("notifications").Where("details LIKE ?", "%"+replacedSecret+"%").Count(&left).Error)
	assert.Zero(t, left)
}

// One configuration that cannot be decrypted, for example after the crypto
// secret changed, must not keep the others from being used or stop the job.
func TestConfigurationThatCannotBeDecrypted(t *testing.T) {
	db := setupDatabase(t)
	require.NoError(t, db.Create(&[]model.BlocklistSource{
		{Name: "broken", Kind: "plugin:x", Config: map[string]string{"token": "s"}, LastMessage: "plugin rpc error: " + replacedSecret},
		{Name: "good", Kind: "plugin:x", Config: map[string]string{"token": currentSecret}, LastMessage: "refused " + currentSecret},
	}).Error)
	require.NoError(t, db.Exec("UPDATE blocklist_sources SET config = 'not encrypted' WHERE id = 1").Error)
	require.Error(t, db.First(&model.BlocklistSource{}, 1).Error)
	clean()
	assert.Equal(t, "plugin rpc error: "+Removed, column(t, db, "blocklist_sources", "last_message", 1))
	assert.Equal(t, "refused "+settings.RedactedSensitiveValue, column(t, db, "blocklist_sources", "last_message", 2))
}

func TestUnrelatedTextsStay(t *testing.T) {
	db := setupDatabase(t)
	require.NoError(t, db.Create(&model.CertDeployTarget{Name: "t", Kind: "plugin:x", Config: map[string]string{
		"token": "short", "password": "zone1.example.com", "secret_url": "https://zone1.example.com/hooks, nas-server01 db-node-01 backup2024 nginxui2024", "zone": "zone1.example.com",
		"auth_header": "Authorization", "auth_method": "password", "bucket": "backups-2024",
		"url": "http://NAS-Server01:5000/backup2024", "dsn": "postgres://app:pw@db-node-01:5432/nginxui2024",
	}}).Error)
	const message = "Password file: invalid authorization for zone1.example.com, short, backups-2024, see https://zone1.example.com/hooks, nas-server01 db-node-01 backup2024 nginxui2024"
	require.NoError(t, db.Create(&model.Notification{Title: "t", Content: message}).Error)
	clean()
	assert.Equal(t, message, column(t, db, "notifications", "content", 1))
}

func TestSecretsAreFoundByTheirField(t *testing.T) {
	db := setupDatabase(t)
	require.NoError(t, db.Create(&model.CertDeployTarget{
		Name: "t", Kind: "plugin:x", ConfigSecretKeys: `["account"]`,
		Config: map[string]string{
			"account": "4ccount-value", "encryption_key": "3ncryption-value", "dsn": "redis://app:p4ssw0rd-value@db-node-01/0", "webhook_url": "https://hooks.example.com/t0ken-in-path-of-hook",
		},
	}).Error)
	require.NoError(t, db.Create(&model.Cert{Name: "a", LastError: "a 4ccount-value b 3ncryption-value c https://hooks.example.com/t0ken-in-path-of-hook d p4ssw0rd-value@db-node-01"}).Error)
	clean()
	hidden := settings.RedactedSensitiveValue
	assert.Equal(t, "a "+hidden+" b "+hidden+" c https://hooks.example.com/"+hidden+" d "+hidden+"@db-node-01", column(t, db, "certs", "last_error", 1))
}

// Every configuration a plugin gets counts, wherever it is stored.
func TestSecretsOfEveryConfiguration(t *testing.T) {
	config := map[string]string{"token": currentSecret}
	for name, row := range map[string]any{
		"backup":            &model.AutoBackup{Name: "a", StorageType: "plugin:x", StorageConfig: config},
		"deploy target":     &model.CertDeployTarget{Name: "a", Kind: "plugin:x", Config: config},
		"blocklist":         &model.BlocklistSource{Name: "a", Kind: "plugin:x", Config: config},
		"service discovery": &model.UpstreamDiscovery{UpstreamName: "a", Kind: "plugin:x", Service: "s", Config: config},
		"notifier":          &model.ExternalNotify{Type: "plugin:x", Language: "en", Config: config},
		"site probe":        &model.SiteConfig{SiteName: "a", ProbeKind: "plugin:x", ProbeConfig: config},
		"upstream probe":    &model.UpstreamConfig{Socket: "192.0.2.1:6379", ProbeKind: "plugin:x", ProbeConfig: config},
		"challenge options": &model.Cert{Name: "a", ChallengeConfig: map[string]any{"token": currentSecret}},
		"dns credential": &model.DnsCredential{Config: &dns.Config{Configuration: &dns.Configuration{
			Credentials: config,
		}}},
		"plugin":        &model.Plugin{PluginID: "a", Settings: map[string]any{"token": currentSecret}},
		"nested plugin": &model.Plugin{PluginID: "a", Settings: map[string]any{"tokens": []any{map[string]any{"value": currentSecret}}}},
	} {
		t.Run(name, func(t *testing.T) {
			db := setupDatabase(t)
			require.NoError(t, db.Create(row).Error)
			require.NoError(t, db.Create(&model.Notification{Title: "t", Content: "refused " + currentSecret}).Error)
			clean()
			assert.Equal(t, "refused "+settings.RedactedSensitiveValue, column(t, db, "notifications", "content", 1))
		})
	}
}

func TestRunsOnce(t *testing.T) {
	db := setupDatabase(t)
	clean()
	recorded := func() (ids []string) {
		require.NoError(t, db.Table("migrations").Order("id").Pluck("id", &ids).Error)
		return ids
	}
	assert.Equal(t, []string{messagesID, historyID}, recorded())

	// What a plugin says from now on is redacted before it is stored.
	const message = "plugin rpc error: bucket not found"
	require.NoError(t, db.Create(&model.Cert{Name: "a", LastError: message}).Error)
	require.NoError(t, db.Create(&model.Notification{Title: "t", Content: message}).Error)
	clean()
	assert.Equal(t, message, column(t, db, "certs", "last_error", 1))
	assert.Equal(t, message, column(t, db, "notifications", "content", 1))

	// A backup from before the update has no record of the jobs.
	require.NoError(t, db.Exec("DELETE FROM migrations").Error)
	clean()
	assert.Equal(t, "plugin rpc error: "+Removed, column(t, db, "certs", "last_error", 1))
	assert.Equal(t, "plugin rpc error: "+Removed, column(t, db, "notifications", "content", 1))
}

func TestFailureDoesNotStopTheStart(t *testing.T) {
	db := setupDatabase(t)
	require.NoError(t, db.Create(&model.Cert{Name: "a", LastError: "plugin rpc error: " + replacedSecret}).Error)
	require.NoError(t, db.Migrator().DropTable("auto_backups", "notifications"))
	assert.NotPanics(t, clean)
	// The other places are clean, and the next start tries again.
	assert.Equal(t, "plugin rpc error: "+Removed, column(t, db, "certs", "last_error", 1))
	var recorded int64
	require.NoError(t, db.Table("migrations").Count(&recorded).Error)
	assert.Zero(t, recorded)

	assert.NotPanics(t, func() {
		runOnce(context.Background(), "panic", func(*gorm.DB) error { panic(errors.New("x")) })
	})
	model.Use(nil)
	assert.NotPanics(t, clean)
}
