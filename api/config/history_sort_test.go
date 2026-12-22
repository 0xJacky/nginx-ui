package config

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	appsettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The history of a file lists its revisions by when they were saved. Any other
// sort keeps the default order, newest first.
func TestConfigHistorySortsByTimeOnly(t *testing.T) {
	router := setupConfigListSearch(t, readOnlyListCaller)
	keyPath := filepath.Join(appsettings.NginxSettings.ConfigDir, "ssl", "site.key")

	// ids 1..3. Content and save time sort in an order that is neither id order.
	saved := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, rank := range []int{1, 2, 0} {
		at := saved.Add(time.Duration(rank) * time.Hour)
		require.NoError(t, model.UseDB().Create(&model.ConfigBackup{
			Model: model.Model{CreatedAt: at, UpdatedAt: at},
			Name:  "site.key", FilePath: keyPath, Content: "revision-" + string(rune('a'+rank)),
		}).Error)
	}

	ids := func(t *testing.T, rawQuery string) []uint64 {
		t.Helper()
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/config_histories?"+rawQuery, nil))
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		require.NotContains(t, recorder.Body.String(), "revision-")
		var list struct {
			Data []struct {
				ID uint64 `json:"id"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &list), recorder.Body.String())
		out := []uint64{}
		for _, item := range list.Data {
			out = append(out, item.ID)
		}
		return out
	}

	newestFirst := []uint64{3, 2, 1}
	require.Equal(t, newestFirst, ids(t, ""))
	assert.Equal(t, []uint64{3, 1, 2}, ids(t, "sort_by=created_at&order=asc"))
	assert.Equal(t, []uint64{2, 1, 3}, ids(t, "sort_by=updated_at&order=desc"))
	for _, order := range []string{"asc", "desc"} {
		assert.Equal(t, newestFirst, ids(t, "sort_by=content&order="+order), order)
	}
}
