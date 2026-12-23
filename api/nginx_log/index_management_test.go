package nginx_log

import (
	"errors"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log/indexer"
	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// fakeRebuildIndexer runs a function in place of indexing a log group.
type fakeRebuildIndexer struct {
	indexer.LogIndexer
	index   func() error
	stopped bool
}

func (f *fakeRebuildIndexer) IndexLogGroupWithProgress(path string, _ *indexer.ProgressConfig) (map[string]uint64, *time.Time, *time.Time, error) {
	return map[string]uint64{path: 1}, nil, nil, f.index()
}

func (f *fakeRebuildIndexer) FlushAll() error { return nil }

func (f *fakeRebuildIndexer) IsHealthy() bool { return !f.stopped }

// TestRebuildSingleFileStatus rebuilds a log that was indexed before and checks
// its status during the rebuild and after each way it can end.
func TestRebuildSingleFileStatus(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t, "rebuild-single-file-status")), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.NginxLogIndex{}))
	previousDB, previousQueryDB := model.UseDB(), query.Q.UnderlyingDB()
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		if previousDB != nil {
			model.Use(previousDB)
		}
		if previousQueryDB != nil {
			query.SetDefault(previousQueryDB)
		}
	})

	const logPath = "/var/log/nginx/rebuild.log"
	manager := indexer.NewLogFileManager()
	manager.AddLogPath(logPath, "access", "rebuild.log", "/etc/nginx/nginx.conf")
	status := func() string {
		t.Helper()
		log, err := manager.GetLogByPath(logPath)
		require.NoError(t, err)
		return log.IndexStatus
	}

	for name, tt := range map[string]struct {
		end     func() error
		stopped bool
		want    indexer.IndexStatus
	}{
		"success": {func() error { return nil }, false, indexer.IndexStatusIndexed},
		"failure": {func() error { return errors.New("disk full") }, false, indexer.IndexStatusError},
		"panic":   {func() error { panic("boom") }, false, indexer.IndexStatusError},
		// The next start recovers a log that is still indexing.
		"stopped": {func() error { return errors.New("indexer not healthy") }, true, indexer.IndexStatusIndexing},
	} {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, manager.SaveIndexMetadata(logPath, 1, time.Now(), time.Second, nil, nil))
			require.Equal(t, string(indexer.IndexStatusIndexed), status())

			var during string
			func() {
				defer func() { _ = recover() }()
				rebuildSingleFile(&fakeRebuildIndexer{stopped: tt.stopped, index: func() error {
					during = status()
					return tt.end()
				}}, logPath, manager, nil)
			}()

			assert.Equal(t, string(indexer.IndexStatusIndexing), during)
			assert.Equal(t, string(tt.want), status())
		})
	}

	t.Run("unknown path gets no record", func(t *testing.T) {
		rebuildSingleFile(&fakeRebuildIndexer{index: func() error { return errors.New("no such log") }},
			"/var/log/nginx/unknown.log", manager, nil)
		var count int64
		require.NoError(t, db.Model(&model.NginxLogIndex{}).Where("path LIKE ?", "%unknown%").Count(&count).Error)
		assert.Zero(t, count)
	})
}
