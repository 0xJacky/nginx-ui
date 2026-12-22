//go:build unembed

package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/cache"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type sortableColumnsRecord struct {
	model.Model
	Name   string `json:"name"`
	Secret string `json:"secret"`
}

// listIDs requests a list and returns the ids of its rows in order.
func listIDs(t *testing.T, handler http.Handler, path string) []uint64 {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var body struct {
		Data []struct {
			ID uint64 `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body), recorder.Body.String())
	ids := []uint64{}
	for _, row := range body.Data {
		ids = append(ids, row.ID)
	}
	return ids
}

func TestSortableColumns(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cosyModel.ClearCollection()
	cosy.RegisterModels(sortableColumnsRecord{})
	db := cosy.InitDB(sqlite.Open(testdb.DSN(t)))
	t.Cleanup(cosyModel.ClearCollection)

	// ids 1..3. Both columns sort in an order that is neither id order.
	for _, value := range []string{"b", "c", "a"} {
		require.NoError(t, db.Create(&sortableColumnsRecord{Name: value, Secret: value}).Error)
	}

	engine := gin.New()
	engine.GET("/records", func(c *gin.Context) {
		api.SortableColumns(cosy.Core[sortableColumnsRecord](c), "name").PagingList()
	})
	// A list that orders by a column of its own first, as the namespace list does.
	engine.GET("/records_by_name", func(c *gin.Context) {
		core := cosy.Core[sortableColumnsRecord](c).GormScope(func(tx *gorm.DB) *gorm.DB {
			return tx.Order("name ASC")
		})
		api.SortableColumns(core, "created_at").PagingList()
	})

	newestFirst := []uint64{3, 2, 1}
	for rawQuery, want := range map[string][]uint64{
		"":                         newestFirst,
		"sort_by=name&order=asc":   {3, 1, 2},
		"sort_by=name&order=desc":  {2, 1, 3},
		"sort_by=id&order=asc":     {1, 2, 3},
		"sort_by=&order=asc":       {1, 2, 3},
		"sort_by=secret&order=asc": newestFirst,
		"sort_by=secret":           newestFirst,
		"sort_by=Secret&order=asc": newestFirst,
		"sort_by=NAME&order=asc":   newestFirst,
		"sort_by=sortable_columns_records.secret&order=asc": newestFirst,
		"sort_by=name&sort_by=secret&order=asc":             {3, 1, 2},
		"sort_by=secret&sort_by=name&order=asc":             newestFirst,
	} {
		assert.Equal(t, want, listIDs(t, engine, "/records?"+rawQuery), rawQuery)
	}

	// The default order comes after the list's own.
	assert.Equal(t, []uint64{3, 1, 2}, listIDs(t, engine, "/records_by_name?sort_by=secret&order=desc"))
}

// sortSeed holds the values of one of the three rows a list sort test stores.
// Rank 1, 2 and 0 go to the rows with id 1, 2 and 3, so sorting by a column
// gives an order that is neither id order: ascending 3, 1, 2.
type sortSeed struct {
	rank int
	text string
	at   time.Time
	// on is false for row 1 only, so ascending puts row 1 first.
	on bool
}

func newSortSeed(rank int) sortSeed {
	return sortSeed{
		rank: rank,
		text: string(rune('a' + rank)),
		at:   time.Date(2026, 1, 1, rank, 0, 0, 0, time.UTC),
		on:   rank != 1,
	}
}

func (s sortSeed) model() model.Model {
	return model.Model{CreatedAt: s.at, UpdatedAt: s.at}
}

// TestListsSortOnlyByTheColumnsTheyOffer walks every list that cosy serves.
// A list sorts by the columns its table in the frontend offers, by its id and
// by when a row was created or updated. Any other column leaves the list in its
// default order, newest first.
func TestListsSortOnlyByTheColumnsTheyOffer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cache.InitInMemoryCache()
	t.Cleanup(cache.Shutdown)

	configDir, cryptoSecret := settings.NginxSettings.ConfigDir, settings.CryptoSettings.Secret
	settings.NginxSettings.ConfigDir = t.TempDir()
	settings.CryptoSettings.Secret = "list-sort-test"
	t.Cleanup(func() {
		settings.NginxSettings.ConfigDir, settings.CryptoSettings.Secret = configDir, cryptoSecret
	})

	cosyModel.ClearCollection()
	cosy.RegisterModels(model.GenerateAllModel()...)
	db := cosy.InitDB(sqlite.Open(testdb.DSN(t)))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		model.Use(nil)
		cosyModel.ClearCollection()
	})

	// The administrator is not stored, so the user list holds the test rows only.
	admin := &model.User{Model: model.Model{ID: 1000}, Name: "admin", Status: true}
	engine := gin.New()
	group := engine.Group("/api", func(c *gin.Context) { c.Set("user", admin) })
	for _, register := range ProxiedRouters {
		register(group)
	}

	for _, list := range []struct {
		path string
		row  func(s sortSeed) any
		// sortable are the columns the list sorts by; the ones in toggles hold
		// a bool.
		sortable []string
		toggles  []string
		// unsortable are columns the list keeps its default order for.
		unsortable []string
	}{
		{
			path: "acme_users",
			row: func(s sortSeed) any {
				return &model.AcmeUser{
					Model: s.model(), Name: s.text, Email: s.text + "@example.com", CADir: "https://" + s.text + ".example/dir",
					Proxy: "http://" + s.text + ".example", EABKeyID: s.text, EABHMACKey: s.text,
				}
			},
			sortable:   []string{"name", "email", "ca_dir", "created_at", "updated_at"},
			unsortable: []string{"eab_key_id", "eab_hmac_key", "eabhmac_key", "proxy", "key"},
		},
		{
			path: "auto_backup",
			row: func(s sortSeed) any {
				return &model.AutoBackup{
					Model: s.model(), Name: s.text, BackupType: model.BackupType(s.text), StorageType: model.StorageType(s.text),
					CronExpression: s.text, Enabled: s.on, LastBackupTime: &s.at, LastBackupStatus: model.BackupStatus(s.text),
					StoragePath: s.text, S3Bucket: s.text, S3AccessKeyID: s.text, S3SecretAccessKey: s.text,
					StorageConfig: map[string]string{"key": s.text},
				}
			},
			sortable: []string{
				"name", "backup_type", "storage_type", "cron_expression", "last_backup_time", "last_backup_status",
				"created_at", "updated_at",
			},
			toggles:    []string{"enabled"},
			unsortable: []string{"s3_access_key_id", "s3_secret_access_key", "storage_config", "s3_bucket", "storage_path"},
		},
		{
			path: "blocklist_sources",
			row: func(s sortSeed) any {
				return &model.BlocklistSource{
					Model: s.model(), Name: s.text, Kind: "plugin:" + s.text, Enabled: s.on, LastMessage: s.text,
					Config: map[string]string{"key": s.text},
				}
			},
			sortable:   []string{"name", "created_at", "updated_at"},
			toggles:    []string{"enabled"},
			unsortable: []string{"config", "kind", "last_message"},
		},
		{
			path: "cert_deploy_targets",
			row: func(s sortSeed) any {
				return &model.CertDeployTarget{
					Model: s.model(), Name: s.text, Kind: "plugin:" + s.text, Enabled: s.on, CertID: uint64(s.rank),
					Config: map[string]string{"key": s.text}, ConfigSecretKeys: s.text,
				}
			},
			sortable:   []string{"name", "created_at", "updated_at"},
			toggles:    []string{"enabled"},
			unsortable: []string{"config", "config_secret_keys", "kind", "cert_id"},
		},
		{
			path: "certs",
			row: func(s sortSeed) any {
				return &model.Cert{
					Model: s.model(), Name: s.text, AutoCert: s.rank, KeyType: certcrypto.KeyType(s.text),
					Filename: s.text, SSLCertificateKeyPath: "/" + s.text, LastError: s.text,
				}
			},
			sortable:   []string{"name", "auto_cert", "key_type", "created_at", "updated_at"},
			unsortable: []string{"ssl_certificate_key_path", "filename", "last_error", "resource"},
		},
		{
			path: "config_histories",
			row: func(s sortSeed) any {
				return &model.ConfigBackup{Model: s.model(), Name: s.text, FilePath: "/etc/nginx/" + s.text, Content: s.text}
			},
			sortable:   []string{"created_at", "updated_at"},
			unsortable: []string{"content", "name", "filepath"},
		},
		{
			path: "dns/domains",
			row: func(s sortSeed) any {
				return &model.DnsDomain{Model: s.model(), Domain: s.text + ".example.com", Description: s.text}
			},
			sortable:   []string{"domain", "created_at", "updated_at"},
			unsortable: []string{"description"},
		},
		{
			path: "dns_credentials",
			row: func(s sortSeed) any {
				return &model.DnsCredential{Model: s.model(), Name: s.text, Provider: s.text, ProviderCode: s.text}
			},
			sortable:   []string{"name", "provider_code", "created_at", "updated_at"},
			unsortable: []string{"config", "provider"},
		},
		{
			path: "external_notifies",
			row: func(s sortSeed) any {
				return &model.ExternalNotify{
					Model: s.model(), Type: s.text, Language: s.text, Description: s.text,
					Config: map[string]string{"key": s.text},
				}
			},
			sortable:   []string{"created_at", "updated_at"},
			unsortable: []string{"config", "description", "type"},
		},
		{
			path: "namespaces",
			row: func(s sortSeed) any {
				return &model.Namespace{Model: s.model(), Name: s.text, PostSyncAction: s.text}
			},
			sortable:   []string{"created_at", "updated_at"},
			unsortable: []string{"name", "post_sync_action", "legacy_member_names"},
		},
		{
			path: "nodes",
			row: func(s sortSeed) any {
				return &model.Node{
					Model: s.model(), Name: s.text, URL: "https://" + s.text + ".example", Enabled: s.on,
					Token: s.text, EncryptedLegacySecret: []byte(s.text), AuthUpgradeError: s.text,
				}
			},
			sortable:   []string{"name", "url", "created_at", "updated_at"},
			toggles:    []string{"enabled"},
			unsortable: []string{"token", "encrypted_legacy_secret", "auth_upgrade_error"},
		},
		{
			path: "notifications",
			row: func(s sortSeed) any {
				return &model.Notification{Model: s.model(), Type: model.NotificationType(s.rank), Title: s.text, Content: s.text}
			},
			sortable:   []string{"type", "created_at", "updated_at"},
			unsortable: []string{"content", "title"},
		},
		{
			path: "upstream_discoveries",
			row: func(s sortSeed) any {
				return &model.UpstreamDiscovery{
					Model: s.model(), UpstreamName: s.text, Kind: "plugin:" + s.text, Service: s.text, Enabled: s.on,
					Config: map[string]string{"key": s.text},
				}
			},
			sortable:   []string{"upstream_name", "created_at", "updated_at"},
			toggles:    []string{"enabled"},
			unsortable: []string{"config", "service", "kind"},
		},
		{
			path: "users",
			row: func(s sortSeed) any {
				return &model.User{
					Model: s.model(), Name: s.text, Password: s.text, Status: true, Language: s.text,
					OTPSecret: []byte(s.text),
				}
			},
			sortable:   []string{"name", "created_at", "updated_at"},
			unsortable: []string{"password", "otp_secret", "recovery_codes", "language"},
		},
	} {
		t.Run(list.path, func(t *testing.T) {
			for _, rank := range []int{1, 2, 0} {
				require.NoError(t, db.Create(list.row(newSortSeed(rank))).Error)
			}
			ids := func(t *testing.T, rawQuery string) []uint64 {
				t.Helper()
				return listIDs(t, engine, "/api/"+list.path+"?"+rawQuery)
			}

			newestFirst := []uint64{3, 2, 1}
			require.Equal(t, newestFirst, ids(t, ""))
			assert.Equal(t, []uint64{1, 2, 3}, ids(t, "sort_by=id&order=asc"), "sort_by=id")
			for _, column := range list.sortable {
				assert.Equal(t, []uint64{3, 1, 2}, ids(t, "sort_by="+column+"&order=asc"), "sort_by=%s asc", column)
				assert.Equal(t, []uint64{2, 1, 3}, ids(t, "sort_by="+column+"&order=desc"), "sort_by=%s desc", column)
			}
			for _, column := range list.toggles {
				got := ids(t, "sort_by="+column+"&order=asc")
				require.NotEmpty(t, got)
				assert.Equal(t, uint64(1), got[0], "sort_by=%s asc puts the one row that is off first", column)
			}
			for _, column := range list.unsortable {
				for _, order := range []string{"asc", "desc"} {
					assert.Equal(t, newestFirst, ids(t, "sort_by="+column+"&order="+order), "sort_by=%s %s", column, order)
				}
			}
		})
	}
}
