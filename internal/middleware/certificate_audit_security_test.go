package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/api/audit"
	certificateapi "github.com/0xJacky/Nginx-UI/api/certificate"
	notificationapi "github.com/0xJacky/Nginx-UI/api/notification"
	sitesapi "github.com/0xJacky/Nginx-UI/api/sites"
	"github.com/0xJacky/Nginx-UI/internal/certadvisory"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const alertURLValue = "value-in-a-monitor-url"

// The operations on a certificate that has challenge options, and the
// notification reads, answer in full while their audit record holds neither
// the options nor the URL of a stored alert, on this node and when relayed.
func TestAuditRecordsLeaveOutChallengeOptionsAndAlertURLs(t *testing.T) {
	state := setupStoredSecretReadEndpoints(t)
	db := model.UseDB()
	require.NoError(t, db.AutoMigrate(&model.Site{}, &model.Stream{}, &model.Namespace{}, &model.AcmeUser{},
		&model.CertAdvisoryIgnore{}, &model.Notification{}))
	audits := recordAudits(t)

	const target = "https://status.example.com/up?sig=" + alertURLValue
	alert := &model.Notification{Title: "Site Health Check Failed", Details: map[string]any{"target": target}}
	require.NoError(t, db.Create(alert).Error)

	register := func(group *gin.RouterGroup) {
		certificateapi.InitCertificateRouter(group)
		sitesapi.InitRouter(group)
		notificationapi.InitRouter(group)
	}
	child, local, controller := gin.New(), gin.New(), gin.New()
	register(child.Group("/api", middleware.AuthRequired()))
	childID := startListSearchChild(t, "audited-child", child)
	local.Use(audit.LoggingMiddleware())
	register(local.Group("/api", middleware.AuthRequired()))
	controller.Use(audit.LoggingMiddleware())
	register(controller.Group("/api", middleware.AuthRequired(), middleware.Proxy()))

	certPath := "/api/certs/" + strconv.FormatUint(state.certID, 10)
	for _, node := range []struct {
		name   string
		router http.Handler
		nodeID uint64
	}{
		{"local", local, 0},
		{"relayed", controller, childID},
	} {
		for _, tc := range []struct {
			name, method, path, body string
			// answered is a value the caller gets, recorded one the audit
			// record keeps.
			answered, recorded string
		}{
			{"automatic renewal of a site", http.MethodPost, "/api/auto_cert/example.org",
				`{"domains":["example.org"],"challenge_method":"dns01","key_type":"P256","challenge_config":{"pin":"` + challengeOptionValue + `"}}`,
				challengeOptionValue, "/api/auto_cert/example.org"},
			{"automatic renewal switch", http.MethodPost, certPath + "/auto_renewal",
				`{"enabled":true}`, challengeOptionValue, `{"enabled":true}`},
			{"advisory fix", http.MethodPost, certPath + "/advisories/" + certadvisory.RuleAutoRenewalDisabled + "/fix",
				"", "reissue_required", "/advisories/"},
			{"recommendation", http.MethodPost, "/api/cert_recommendation",
				`{"domains":["example.com"]}`, challengeOptionValue, `{"domains":["example.com"]}`},
			{"notification list", http.MethodGet, "/api/notifications", "", alertURLValue, "/api/notifications"},
			{"notification detail", http.MethodGet, "/api/notifications/" + strconv.FormatUint(alert.ID, 10),
				"", alertURLValue, "/api/notifications/"},
		} {
			t.Run(node.name+"/"+tc.name, func(t *testing.T) {
				// A recommendation needs the key file. The other answers hold no
				// private key then, which would be left out on its own.
				keyPath := ""
				if tc.path == "/api/cert_recommendation" {
					keyPath = state.keyPath
				}
				require.NoError(t, db.Model(&model.Cert{}).Where("id = ?", state.certID).
					Select("domains", "challenge_method", "auto_cert", "challenge_config", "ssl_certificate_key_path").
					Updates(&model.Cert{
						Domains:               []string{"example.com"},
						ChallengeMethod:       "dns01",
						AutoCert:              model.AutoCertDisabled,
						ChallengeConfig:       map[string]any{"pin": challengeOptionValue},
						SSLCertificateKeyPath: keyPath,
					}).Error)

				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				request := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)).WithContext(ctx)
				request.Header.Set("Authorization", "Bearer "+state.adminToken)
				request.Header.Set("Content-Type", "application/json")
				if node.nodeID != 0 {
					request.Header.Set("X-Node-ID", strconv.FormatUint(node.nodeID, 10))
				}
				response := httptest.NewRecorder()
				node.router.ServeHTTP(response, request)
				record := audits.next(t)
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				require.Contains(t, response.Body.String(), tc.answered)

				require.Contains(t, record["req_url"]+record["req_body"], tc.recorded)
				if strings.Contains(tc.path, "/advisories/") {
					// The answer holds no part of the certificate, so it is kept.
					require.Contains(t, record["resp_body"], tc.answered)
				} else {
					require.Equal(t, "[sensitive response redacted]", record["resp_body"])
				}
				for field, value := range record {
					require.NotContains(t, value, challengeOptionValue, field)
					require.NotContains(t, value, alertURLValue, field)
				}
			})
		}
	}
}
