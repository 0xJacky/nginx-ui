package settings

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestBannedLoginIPsAreListedAndLifted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.BanIP{}))
	query.SetDefault(db)
	previous := settings.AuthSettings.MaxAttempts
	settings.AuthSettings.MaxAttempts = 3
	t.Cleanup(func() { settings.AuthSettings.MaxAttempts = previous })

	later, earlier := time.Now().Add(time.Hour).Unix(), time.Now().Add(-time.Hour).Unix()
	require.NoError(t, db.Create([]model.BanIP{
		{IP: "192.0.2.1", Attempts: 3, ExpiredAt: later},
		{IP: "192.0.2.2", Attempts: 5, ExpiredAt: later},
		{IP: "192.0.2.3", Attempts: 2, ExpiredAt: later},
		{IP: "192.0.2.4", Attempts: 9, ExpiredAt: earlier},
	}).Error)

	router := gin.New()
	router.GET("/banned_ips", GetBanLoginIP)
	router.DELETE("/banned_ip", RemoveBannedIP)
	banned := func() (ips []string) {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/banned_ips", nil))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var rows []model.BanIP
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &rows))
		for _, row := range rows {
			ips = append(ips, row.IP)
		}
		return ips
	}

	// Neither a client below the limit nor one whose ban ended is banned.
	assert.ElementsMatch(t, []string{"192.0.2.1", "192.0.2.2"}, banned())

	request := httptest.NewRequest(http.MethodDelete, "/banned_ip", strings.NewReader(`{"ip":"192.0.2.1"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.Equal(t, []string{"192.0.2.2"}, banned())
}
