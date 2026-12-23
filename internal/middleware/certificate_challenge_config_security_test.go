package middleware_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/0xJacky/Nginx-UI/api/audit"
	certificateapi "github.com/0xJacky/Nginx-UI/api/certificate"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	internaluser "github.com/0xJacky/Nginx-UI/internal/user"
	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const challengeOptionValue = "value-of-a-challenge-option"

// The challenge options of a certificate belong to a plugin. Callers that may
// only read see the credential id and the booleans, in the detail and the
// list, on this node and on a child of any version. Everybody else sees all of
// them, and the audit record holds none.
func TestCertificateChallengeOptionsAreMaskedForReadOnlyCallers(t *testing.T) {
	state := setupStoredSecretReadEndpoints(t)
	audits := recordAudits(t)

	options := map[string]any{
		"credential_id": "7",
		"disable_cname": true,
		"pin":           challengeOptionValue,
		"ttl":           float64(918273),
		"nested":        map[string]any{"enabled": false, "list": []any{challengeOptionValue, map[string]any{"x": challengeOptionValue}}},
	}
	masked := map[string]any{
		"credential_id": "7",
		"disable_cname": true,
		"pin":           appsettings.RedactedSensitiveValue,
		"ttl":           appsettings.RedactedSensitiveValue,
		"nested": map[string]any{"enabled": false, "list": []any{
			appsettings.RedactedSensitiveValue, map[string]any{"x": appsettings.RedactedSensitiveValue},
		}},
	}
	require.NoError(t, model.UseDB().Model(&model.Cert{}).Where("id = ?", state.certID).
		Select("challenge_config").Updates(&model.Cert{ChallengeConfig: options}).Error)

	reader := &model.User{Name: "challenge-reader", Status: true, Language: "en", Role: model.UserRoleReadOnly}
	require.NoError(t, model.UseDB().Create(reader).Error)
	readerPayload, err := internaluser.GenerateJWT(reader)
	require.NoError(t, err)

	// The answers of a child that predates the rule.
	older := startListSearchChild(t, "older-challenge-child", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record := map[string]any{"id": state.certID, "name": "example", "challenge_config": options}
		var answer any = record
		if filepath.Base(r.URL.Path) == "certs" {
			answer = map[string]any{"data": []any{record, map[string]any{"id": 99, "challenge_config": nil}}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(answer)
	}))

	local, controller := gin.New(), gin.New()
	for engine, handlers := range map[*gin.Engine][]gin.HandlerFunc{
		local:      {middleware.AuthRequired()},
		controller: {middleware.AuthRequired(), middleware.Proxy()},
	} {
		engine.Use(audit.LoggingMiddleware())
		certificateapi.InitCertificateRouter(engine.Group("/api", handlers...))
	}

	for _, target := range []struct {
		name   string
		router http.Handler
		nodeID uint64
	}{
		{"local", local, 0},
		{"relayed", controller, state.nodeID},
		{"older child", controller, older},
	} {
		for _, caller := range []struct {
			name, token string
			want        map[string]any
		}{
			{"api:read token", state.readToken, masked},
			{"read-only user", readerPayload.Token, masked},
			{"api:write token", state.writeToken, options},
			{"administrator", state.adminToken, options},
		} {
			for _, read := range []struct {
				name, path string
				field      []string
			}{
				{"detail", "/api/certs/" + strconv.FormatUint(state.certID, 10), []string{"challenge_config"}},
				{"list", "/api/certs", []string{"data", "0", "challenge_config"}},
				{"counted list", "/api/certs?with_counts=true", []string{"data", "0", "challenge_config"}},
			} {
				t.Run(target.name+"/"+caller.name+"/"+read.name, func(t *testing.T) {
					response := storedSecretRequest(target.router, read.path, caller.token, target.nodeID)
					require.Equal(t, http.StatusOK, response.Code, response.Body.String())
					require.Equal(t, caller.want, jsonAt(t, decodeJSONBody(t, response), read.field...))

					for field, value := range audits.next(t) {
						require.NotContains(t, value, challengeOptionValue, field)
					}
				})
			}
		}
	}

	var stored model.Cert
	require.NoError(t, model.UseDB().First(&stored, state.certID).Error)
	require.Equal(t, options, stored.ChallengeConfig)
}
