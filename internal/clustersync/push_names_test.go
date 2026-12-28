package clustersync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/go-resty/resty/v2"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// newNamesNode returns a node that routes and reads names like the site and
// stream endpoints do, and a function that returns what it received.
func newNamesNode(t *testing.T) (nodeRef, func() []string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var mu sync.Mutex
	var seen []string
	engine := gin.New()
	for _, collection := range []string{"sites", "streams"} {
		for _, action := range []string{"", "/enable", "/disable"} {
			engine.POST("/api/"+collection+"/:name"+action, func(c *gin.Context) {
				mu.Lock()
				defer mu.Unlock()
				seen = append(seen, collection+action+" "+helper.UnescapeURL(c.Param("name")))
				c.JSON(http.StatusOK, gin.H{"message": "ok"})
			})
		}
	}
	server := httptest.NewServer(engine)
	t.Cleanup(server.Close)
	return nodeRef{id: 1, name: "remote", client: resty.New().SetBaseURL(server.URL)}, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(seen)
	}
}

func TestSiteAndStreamItemsKeepTheirName(t *testing.T) {
	for _, name := range []string{"example.com", "victim.conf?y", "a#b", "50% off", "with space", "a+b", "例え"} {
		t.Run(name, func(t *testing.T) {
			node, seen := newNamesNode(t)
			require.NoError(t, siteItem(name, "", "", "", true, true).push(context.Background(), node))
			require.NoError(t, streamItem(name, "", "", "", false, true).push(context.Background(), node))
			require.Equal(t, []string{
				"sites " + name, "sites/enable " + name, "streams " + name, "streams/disable " + name,
			}, seen())
		})
	}
}

// A node decodes a name until nothing is left to decode, so a file with an
// escape in its name must neither be staged nor pushed. The sync reports it.
func TestSyncReportsNamesTheNodeReadsDifferently(t *testing.T) {
	const good, bad = "a.conf", "a%2Econf"
	confDir := withConfDir(t, map[string]string{
		"sites-available/" + good: "server {}\n", "sites-available/" + bad: "server {}\n",
		"streams-available/" + good: "server {}\n", "streams-available/" + bad: "server {}\n",
	})
	originalQueryDB, originalModelDB := query.Q.UnderlyingDB(), model.UseDB()
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Namespace{}, &model.Site{}, &model.Stream{}))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		model.Use(originalModelDB)
		if originalQueryDB != nil {
			query.SetDefault(originalQueryDB)
		}
	})
	for _, dir := range []string{"sites-enabled", "streams-enabled"} {
		require.NoError(t, os.MkdirAll(filepath.Join(confDir, dir), 0o755))
	}
	for _, name := range []string{good, bad} {
		require.NoError(t, db.Create(&model.Site{Path: filepath.Join(confDir, "sites-available", name)}).Error)
		require.NoError(t, db.Create(&model.Stream{Path: filepath.Join(confDir, "streams-available", name)}).Error)
	}

	node, seen := newNamesNode(t)
	for _, collect := range []func(*model.Namespace, bool) ([]item, []ConfigFile, error){collectSiteItems, collectStreamItems} {
		items, files, err := collect(nil, true)
		require.NoError(t, err)
		require.Len(t, files, 1)
		require.Equal(t, good, files[0].Name)

		require.Len(t, items, 2)
		for _, item := range items {
			err := item.push(context.Background(), node)
			if item.name == bad {
				require.ErrorContains(t, err, "cannot be sent to a node")
			} else {
				require.NoError(t, err)
			}
		}
	}
	require.Equal(t, []string{"sites " + good, "sites/disable " + good, "streams " + good, "streams/disable " + good}, seen())
}
