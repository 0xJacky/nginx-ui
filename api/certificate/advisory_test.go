package certificate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/certadvisory"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	cosySettings "github.com/uozi-tech/cosy/settings"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type advisoryTestEnv struct {
	db     *gorm.DB
	router *gin.Engine
}

// setupAdvisoryAPITest opens a database with the tables the advisories read,
// freezes the clock inside the first Let's Encrypt lifetime notice window and
// registers the routes with a logged-in user.
func setupAdvisoryAPITest(t *testing.T) *advisoryTestEnv {
	t.Helper()

	gin.SetMode(gin.TestMode)
	cosyModel.ClearCollection()
	cosy.RegisterModels(model.Cert{}, model.DnsCredential{}, model.AcmeUser{},
		model.CertAdvisoryIgnore{}, model.CertAdvisoryNotice{},
		model.Site{}, model.Stream{}, model.Namespace{}, model.Node{})
	db := cosy.InitDB(sqlite.Open(testdb.DSN(t)))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() { model.Use(nil) })

	previousNginx, previousCert := *settings.NginxSettings, *settings.CertSettings
	settings.NginxSettings.ConfigDir = t.TempDir()
	settings.CertSettings.CADir = ""
	settings.CertSettings.RenewalInterval = 40
	previousPageSize := cosySettings.AppSettings.PageSize
	cosySettings.AppSettings.PageSize = 20
	previousNow := overviewNow
	overviewNow = func() time.Time { return time.Date(2026, time.December, 6, 0, 0, 0, 0, time.UTC) }
	t.Cleanup(func() {
		*settings.NginxSettings, *settings.CertSettings = previousNginx, previousCert
		cosySettings.AppSettings.PageSize = previousPageSize
		overviewNow = previousNow
	})

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("user", &model.User{Model: model.Model{ID: 9}})
	})
	router.GET("/cert_advisories", GetCertAdvisories)
	router.POST("/cert_advisories/ignores", AddCertAdvisoryIgnore)
	router.DELETE("/cert_advisories/ignores/:id", RemoveCertAdvisoryIgnore)
	router.POST("/certs/:id/advisories/:rule_id/fix", FixCertAdvisory)
	router.GET("/certs", GetCertList)
	router.GET("/certs/:id", GetCert)

	return &advisoryTestEnv{db: db, router: router}
}

func (env *advisoryTestEnv) do(t *testing.T, method, target, body string, out any) int {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	env.router.ServeHTTP(rec, req)
	if out != nil && rec.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), out), rec.Body.String())
	}
	return rec.Code
}

func (env *advisoryTestEnv) createCerts(t *testing.T) (stapled, clean, uploaded *model.Cert) {
	t.Helper()
	stapled = &model.Cert{Name: "stapled.example.com", Domains: []string{"stapled.example.com"},
		ChallengeMethod: model.CertChallengeMethodHTTP01, AutoCert: model.AutoCertDisabled, MustStaple: true}
	clean = &model.Cert{Name: "clean.example.com", Domains: []string{"clean.example.com"},
		ChallengeMethod: model.CertChallengeMethodHTTP01, AutoCert: model.AutoCertEnabled}
	uploaded = &model.Cert{Name: "uploaded.example.com", Domains: []string{"uploaded.example.com"}, MustStaple: true}
	for _, record := range []*model.Cert{stapled, clean, uploaded} {
		require.NoError(t, env.db.Create(record).Error)
	}
	return
}

type advisoriesTestResponse struct {
	Rules    []map[string]any           `json:"rules"`
	Findings []certadvisory.Finding     `json:"findings"`
	Ignores  []model.CertAdvisoryIgnore `json:"ignores"`
	Counts   certadvisory.Counts        `json:"counts"`
}

func TestCertAdvisoriesAPI(t *testing.T) {
	env := setupAdvisoryAPITest(t)
	stapled, clean, _ := env.createCerts(t)

	var response advisoriesTestResponse
	require.Equal(t, http.StatusOK, env.do(t, http.MethodGet, "/cert_advisories", "", &response))
	require.Len(t, response.Rules, 6)
	assert.Equal(t, "must_staple_unsupported", response.Rules[0]["id"])
	assert.Equal(t, "2025-05-07T00:00:00Z", response.Rules[0]["effective_from"])
	assert.Nil(t, response.Rules[2]["effective_from"], "auto_renewal_disabled is not dated")
	assert.Len(t, response.Rules[5]["stages"], 2)
	assert.Equal(t, certadvisory.Counts{NeedsAction: 3}, response.Counts)
	assert.Empty(t, response.Ignores)
	got := map[string]certadvisory.Finding{}
	for _, finding := range response.Findings {
		got[strconv.FormatUint(finding.CertID, 10)+"/"+finding.RuleID] = finding
	}
	id := strconv.FormatUint(stapled.ID, 10)
	require.Contains(t, got, id+"/must_staple_unsupported")
	require.Contains(t, got, id+"/auto_renewal_disabled")
	require.Contains(t, got, "0/renewal_interval_too_long")
	assert.Equal(t, certadvisory.StateUpcoming, got["0/renewal_interval_too_long"].State)
	assert.Equal(t, "stapled.example.com", got[id+"/must_staple_unsupported"].CertName)

	// Ignore one rule of the stapled certificate.
	var ignore model.CertAdvisoryIgnore
	require.Equal(t, http.StatusOK, env.do(t, http.MethodPost, "/cert_advisories/ignores",
		`{"cert_id":`+id+`,"rule_id":"auto_renewal_disabled","reason":"renewed by hand"}`, &ignore))
	assert.NotZero(t, ignore.ID)
	assert.Equal(t, uint64(9), ignore.UserID)
	assert.Equal(t, "renewed by hand", ignore.Reason)

	var again model.CertAdvisoryIgnore
	require.Equal(t, http.StatusOK, env.do(t, http.MethodPost, "/cert_advisories/ignores",
		`{"cert_id":`+id+`,"rule_id":"auto_renewal_disabled"}`, &again))
	assert.Equal(t, ignore.ID, again.ID, "ignoring twice is idempotent")

	assert.Equal(t, http.StatusInternalServerError, env.do(t, http.MethodPost, "/cert_advisories/ignores",
		`{"cert_id":0,"rule_id":"*"}`, nil))
	assert.Equal(t, http.StatusInternalServerError, env.do(t, http.MethodPost, "/cert_advisories/ignores",
		`{"cert_id":`+id+`,"rule_id":"renewal_interval_too_long"}`, nil))
	assert.Equal(t, http.StatusNotFound, env.do(t, http.MethodPost, "/cert_advisories/ignores",
		`{"cert_id":9999,"rule_id":"*"}`, nil))
	assert.Equal(t, http.StatusNotAcceptable, env.do(t, http.MethodPost, "/cert_advisories/ignores", `{"cert_id":1}`, nil))

	response = advisoriesTestResponse{}
	require.Equal(t, http.StatusOK, env.do(t, http.MethodGet, "/cert_advisories", "", &response))
	assert.Len(t, response.Findings, 2)
	assert.Equal(t, certadvisory.Counts{NeedsAction: 2, Ignored: 1}, response.Counts)
	require.Len(t, response.Ignores, 1)

	response = advisoriesTestResponse{}
	require.Equal(t, http.StatusOK, env.do(t, http.MethodGet, "/cert_advisories?include_ignored=true", "", &response))
	require.Len(t, response.Findings, 3)
	for _, finding := range response.Findings {
		if finding.RuleID == "auto_renewal_disabled" {
			assert.True(t, finding.Ignored)
			assert.Equal(t, ignore.ID, finding.IgnoreID)
		}
	}

	// Removing the ignore counts the finding again.
	ignorePath := "/cert_advisories/ignores/" + strconv.FormatUint(ignore.ID, 10)
	require.Equal(t, http.StatusOK, env.do(t, http.MethodDelete, ignorePath, "", nil))
	assert.Equal(t, http.StatusNotFound, env.do(t, http.MethodDelete, ignorePath, "", nil))
	response = advisoriesTestResponse{}
	require.Equal(t, http.StatusOK, env.do(t, http.MethodGet, "/cert_advisories", "", &response))
	assert.Equal(t, certadvisory.Counts{NeedsAction: 3}, response.Counts)

	// Automatic fixes.
	var fix certadvisory.FixResult
	require.Equal(t, http.StatusOK, env.do(t, http.MethodPost, "/certs/"+id+"/advisories/must_staple_unsupported/fix", "", &fix))
	assert.True(t, fix.ReissueRequired)
	fix = certadvisory.FixResult{ReissueRequired: true}
	require.Equal(t, http.StatusOK, env.do(t, http.MethodPost, "/certs/"+id+"/advisories/auto_renewal_disabled/fix", "", &fix))
	assert.False(t, fix.ReissueRequired)
	var stored model.Cert
	require.NoError(t, env.db.First(&stored, stapled.ID).Error)
	assert.False(t, stored.MustStaple)
	assert.Equal(t, model.AutoCertEnabled, stored.AutoCert)

	cleanID := strconv.FormatUint(clean.ID, 10)
	assert.Equal(t, http.StatusInternalServerError,
		env.do(t, http.MethodPost, "/certs/"+cleanID+"/advisories/auto_renewal_disabled/fix", "", nil),
		"no finding, no fix")
	assert.Equal(t, http.StatusInternalServerError,
		env.do(t, http.MethodPost, "/certs/"+cleanID+"/advisories/ca_discontinued/fix", "", nil),
		"guided rules have no automatic fix")
	assert.Equal(t, http.StatusNotFound,
		env.do(t, http.MethodPost, "/certs/9999/advisories/auto_renewal_disabled/fix", "", nil))
}

type advisoryListRow struct {
	ID         uint64                 `json:"id"`
	Name       string                 `json:"name"`
	Advisories []certadvisory.Finding `json:"advisories"`
}

type advisoryListResponse struct {
	Data   []advisoryListRow `json:"data"`
	Counts *CertListCounts   `json:"counts"`
}

func TestCertListAdvisories(t *testing.T) {
	env := setupAdvisoryAPITest(t)
	stapled, clean, uploaded := env.createCerts(t)

	// A second certificate whose only finding is ignored.
	ignoredCert := &model.Cert{Name: "ignored.example.com", Domains: []string{"ignored.example.com"},
		ChallengeMethod: model.CertChallengeMethodHTTP01, AutoCert: model.AutoCertDisabled}
	require.NoError(t, env.db.Create(ignoredCert).Error)
	_, err := certadvisory.AddIgnore(certadvisory.IgnoreRequest{CertID: ignoredCert.ID, RuleID: model.CertAdvisoryRuleAll}, 0)
	require.NoError(t, err)

	var list advisoryListResponse
	require.Equal(t, http.StatusOK, env.do(t, http.MethodGet, "/certs?with_counts=true", "", &list))
	require.NotNil(t, list.Counts)
	assert.Equal(t, 1, list.Counts.NeedsAction, "certificates are counted, not findings")
	assert.Equal(t, 4, list.Counts.All)
	rows := map[uint64]advisoryListRow{}
	for _, row := range list.Data {
		rows[row.ID] = row
		assert.NotNil(t, row.Advisories, "advisories is always a list")
	}
	assert.Len(t, rows[stapled.ID].Advisories, 2)
	assert.Empty(t, rows[clean.ID].Advisories)
	assert.Empty(t, rows[uploaded.ID].Advisories, "uploaded certificates are out of scope")
	assert.Empty(t, rows[ignoredCert.ID].Advisories, "ignored findings are left out")

	// Without counts the page is evaluated on its own.
	list = advisoryListResponse{}
	require.Equal(t, http.StatusOK, env.do(t, http.MethodGet, "/certs", "", &list))
	for _, row := range list.Data {
		if row.ID == stapled.ID {
			assert.Len(t, row.Advisories, 2)
		}
	}

	list = advisoryListResponse{}
	require.Equal(t, http.StatusOK, env.do(t, http.MethodGet, "/certs?state=advisory&with_counts=true", "", &list))
	require.Len(t, list.Data, 1)
	assert.Equal(t, stapled.ID, list.Data[0].ID)
	assert.Equal(t, 1, list.Counts.NeedsAction)

	var detail advisoryListRow
	require.Equal(t, http.StatusOK, env.do(t, http.MethodGet, "/certs/"+strconv.FormatUint(stapled.ID, 10), "", &detail))
	assert.Equal(t, []string{"must_staple_unsupported", "auto_renewal_disabled"},
		[]string{detail.Advisories[0].RuleID, detail.Advisories[1].RuleID})
	detail = advisoryListRow{}
	require.Equal(t, http.StatusOK, env.do(t, http.MethodGet, "/certs/"+strconv.FormatUint(ignoredCert.ID, 10), "", &detail))
	assert.NotNil(t, detail.Advisories)
	assert.Empty(t, detail.Advisories)
}

func TestRemoveCertDeletesAdvisoryIgnores(t *testing.T) {
	env := setupAdvisoryAPITest(t)
	stapled, clean, _ := env.createCerts(t)
	for _, c := range []*model.Cert{stapled, clean} {
		_, err := certadvisory.AddIgnore(certadvisory.IgnoreRequest{CertID: c.ID, RuleID: model.CertAdvisoryRuleAll}, 0)
		require.NoError(t, err)
	}
	_, err := certadvisory.AddIgnore(certadvisory.IgnoreRequest{RuleID: "ca_discontinued"}, 0)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(settings.NginxSettings.ConfigDir, "ssl"), 0o755))

	env.router.DELETE("/certs/:id", RemoveCert)
	require.Equal(t, http.StatusOK, env.do(t, http.MethodDelete, "/certs/"+strconv.FormatUint(stapled.ID, 10), "", nil))

	var rows []model.CertAdvisoryIgnore
	require.NoError(t, env.db.Order("id").Find(&rows).Error)
	require.Len(t, rows, 2)
	assert.Equal(t, clean.ID, rows[0].CertID)
	assert.Equal(t, uint64(0), rows[1].CertID)
}
