package nginx_log

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log/indexer"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/searcher"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupTaskSchedulerTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.NginxLogIndex{}))

	model.Use(db)
	query.Use(db)
	query.SetDefault(db)

	return db
}

func TestNeedsRecovery(t *testing.T) {
	ts := &TaskScheduler{}

	tests := []struct {
		name     string
		status   string
		expected bool
	}{
		{
			name:     "indexing in progress should be recovered",
			status:   string(indexer.IndexStatusIndexing),
			expected: true,
		},
		{
			name:     "queued task should be recovered",
			status:   string(indexer.IndexStatusQueued),
			expected: true,
		},
		{
			name:     "not indexed task should be recovered for initial indexing",
			status:   string(indexer.IndexStatusNotIndexed),
			expected: true,
		},
		{
			name:     "indexed task should not be recovered",
			status:   string(indexer.IndexStatusIndexed),
			expected: false,
		},
		{
			name:     "error task should not be recovered when last indexed is zero",
			status:   string(indexer.IndexStatusError),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := &NginxLogWithIndex{
				Path:        "/var/log/nginx/access.log",
				IndexStatus: tt.status,
			}
			assert.Equal(t, tt.expected, ts.needsRecovery(log))
		})
	}
}

func TestTaskScheduler_IsTaskInProgress(t *testing.T) {
	ts := NewTaskScheduler(context.Background())
	logPath := "/var/log/nginx/access.log"

	assert.False(t, ts.IsTaskInProgress(logPath))

	lock := ts.acquireTaskLock(logPath)
	lock.Lock()
	defer lock.Unlock()

	assert.True(t, ts.IsTaskInProgress(logPath))
}

func TestTaskScheduler_AcquireTaskLock(t *testing.T) {
	ts := NewTaskScheduler(context.Background())
	logPath := "/var/log/nginx/access.log"

	lock, release := ts.AcquireTaskLock(logPath)
	assert.NotNil(t, lock)

	// A second acquire for the same path should report in progress.
	assert.True(t, ts.IsTaskInProgress(logPath))

	release()
	assert.False(t, ts.IsTaskInProgress(logPath))
}

func TestTaskScheduler_RecoverUnfinishedTasks_NilServices(t *testing.T) {
	ts := NewTaskScheduler(context.Background())
	ts.logFileManager = nil
	ts.modernIndexer = nil

	err := ts.RecoverUnfinishedTasks(context.Background())
	assert.NoError(t, err)
}

func TestTaskScheduler_RecoverUnfinishedTasks_InitialIndexing(t *testing.T) {
	setupTaskSchedulerTestDB(t)

	tempDir := t.TempDir()
	logPath := filepath.Join(tempDir, "access.log")
	require.NoError(t, os.WriteFile(logPath, []byte(
		`127.0.0.1 - - [22/Jul/2026:00:00:00 +0800] "GET / HTTP/1.1" 200 42 "-" "test"`+"\n"+
			`127.0.0.1 - - [22/Jul/2026:00:00:01 +0800] "GET /api HTTP/1.1" 200 84 "-" "test"`+"\n",
	), 0644))

	// Allow the indexer to access the test log file.
	settings.NginxSettings.LogDirWhiteList = []string{tempDir}
	t.Cleanup(func() {
		settings.NginxSettings.LogDirWhiteList = nil
	})

	// Initialize services state so GetLogFileManager/GetIndexer work.
	servicesMutex.Lock()
	oldServicesInitialized := servicesInitialized
	oldGlobalLogFileManager := globalLogFileManager
	oldGlobalIndexer := globalIndexer
	oldGlobalSearcher := globalSearcher
	t.Cleanup(func() {
		servicesMutex.Lock()
		servicesInitialized = oldServicesInitialized
		globalLogFileManager = oldGlobalLogFileManager
		globalIndexer = oldGlobalIndexer
		globalSearcher = oldGlobalSearcher
		servicesMutex.Unlock()
	})

	indexDir := filepath.Join(tempDir, "index")
	require.NoError(t, os.MkdirAll(indexDir, 0755))

	indexer.InitLogParser()

	indexerConfig := indexer.DefaultIndexerConfig()
	indexerConfig.IndexPath = indexDir
	idx := indexer.NewColumnarIndexer(indexerConfig)
	require.NoError(t, idx.Start(context.Background()))
	t.Cleanup(func() {
		_ = idx.Stop()
	})

	lfm := indexer.NewLogFileManager()
	lfm.SetIndexer(idx)
	lfm.AddLogPath(logPath, "access", "access.log", "/etc/nginx/nginx.conf")

	searchService := searcher.NewColumnarSearcher(searcher.DefaultSearcherConfig(), idx.Store())
	t.Cleanup(func() {
		_ = searchService.Stop()
	})

	globalLogFileManager = lfm
	globalIndexer = idx
	globalSearcher = searchService
	servicesInitialized = true
	servicesMutex.Unlock()

	// Before anything is indexed the searcher answers with an empty result
	// rather than an error.
	empty, err := searchService.Search(context.Background(), &searcher.SearchRequest{Limit: 10})
	require.NoError(t, err)
	require.Zero(t, empty.TotalHits)

	ts := NewTaskScheduler(context.Background())
	err = ts.RecoverUnfinishedTasks(context.Background())
	require.NoError(t, err)

	// Wait for the background indexing task to complete and persist the result.
	q := query.NginxLogIndex
	var record *model.NginxLogIndex
	require.Eventually(t, func() bool {
		rec, err := q.Where(q.Path.Eq(logPath)).First()
		if err != nil {
			return false
		}
		record = rec
		return rec.IndexStatus == string(indexer.IndexStatusIndexed) && rec.DocumentCount > 0
	}, 30*time.Second, 200*time.Millisecond, "indexing task did not complete")

	assert.Equal(t, string(indexer.IndexStatusIndexed), record.IndexStatus)
	assert.Greater(t, record.DocumentCount, uint64(0))
	// The searcher reads the indexer's store, so the indexed rows are
	// searchable without any shard hand-over.
	result, err := searchService.Search(context.Background(), &searcher.SearchRequest{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, record.DocumentCount, result.TotalHits)
}

// fakeGroupIndexer runs a function in place of indexing a log group.
type fakeGroupIndexer struct {
	indexer.LogIndexer
	index func(path string) error
}

func (f *fakeGroupIndexer) IndexLogGroupWithProgress(path string, _ *indexer.ProgressConfig) (map[string]uint64, *time.Time, *time.Time, error) {
	return map[string]uint64{path: 1}, nil, nil, f.index(path)
}

// newStatusTestScheduler returns a scheduler that calls index for each log
// group, and a function that reads the stored status of a log.
func newStatusTestScheduler(t *testing.T, ctx context.Context, index func(path string) error) (*TaskScheduler, *indexer.LogFileManager, func(path string) *model.NginxLogIndex) {
	t.Helper()
	previousDB, previousQueryDB := model.UseDB(), query.Q.UnderlyingDB()
	setupTaskSchedulerTestDB(t)

	manager := indexer.NewLogFileManager()
	servicesMutex.Lock()
	previousManager, previousInitialized := globalLogFileManager, servicesInitialized
	globalLogFileManager, servicesInitialized = manager, true
	servicesMutex.Unlock()
	t.Cleanup(func() {
		servicesMutex.Lock()
		globalLogFileManager, servicesInitialized = previousManager, previousInitialized
		servicesMutex.Unlock()
		if previousDB != nil {
			model.Use(previousDB)
		}
		if previousQueryDB != nil {
			query.SetDefault(previousQueryDB)
		}
	})

	ts := NewTaskScheduler(ctx)
	ts.logFileManager = manager
	ts.modernIndexer = &fakeGroupIndexer{index: index}
	return ts, manager, func(path string) *model.NginxLogIndex {
		t.Helper()
		record, err := manager.GetPersistence().GetLogIndex(path)
		require.NoError(t, err)
		return record
	}
}

// TestTaskSchedulerStatusOfAnIndexedLog re-indexes a log that was indexed
// before and checks its status during the run and after each way it can end.
func TestTaskSchedulerStatusOfAnIndexedLog(t *testing.T) {
	const logPath = "/var/log/nginx/status.log"

	for name, tt := range map[string]struct {
		end         func(cancel context.CancelFunc) error
		wantStatus  indexer.IndexStatus
		wantMessage string
	}{
		"success": {func(context.CancelFunc) error { return nil }, indexer.IndexStatusIndexed, ""},
		"failure": {func(context.CancelFunc) error { return errors.New("disk full") }, indexer.IndexStatusError, "disk full"},
		"panic":   {func(context.CancelFunc) error { panic("boom") }, indexer.IndexStatusError, "panic during indexing: boom"},
		"stopped": {func(cancel context.CancelFunc) error {
			cancel()
			return errors.New("indexer not healthy")
		}, indexer.IndexStatusIndexing, ""},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			var during string
			var stored func(string) *model.NginxLogIndex
			ts, manager, stored := newStatusTestScheduler(t, ctx, func(path string) error {
				during = stored(path).IndexStatus
				return tt.end(cancel)
			})
			require.NoError(t, manager.SaveIndexMetadata(logPath, 1, time.Now(), time.Second, nil, nil))

			require.NoError(t, ts.ScheduleIndexTask(ctx, logPath, nil))
			ts.wg.Wait()

			assert.Equal(t, string(indexer.IndexStatusIndexing), during)
			record := stored(logPath)
			assert.Equal(t, string(tt.wantStatus), record.IndexStatus)
			assert.Equal(t, tt.wantMessage, record.ErrorMessage)
		})
	}
}

// TestRecoverUnfinishedTasksAfterACrash starts with the records a crashed
// process leaves behind: none of them may stay queued or indexing.
func TestRecoverUnfinishedTasksAfterACrash(t *testing.T) {
	const interrupted = "/var/log/nginx/interrupted.log"
	const rotated = interrupted + ".1"
	const gone = "/var/log/nginx-ui-test-missing/gone.log"

	var indexed []string
	ts, manager, stored := newStatusTestScheduler(t, context.Background(), func(path string) error {
		indexed = append(indexed, path)
		return nil
	})
	manager.AddLogPath(interrupted, "access", "interrupted.log", "/etc/nginx/nginx.conf")
	for path, status := range map[string]indexer.IndexStatus{
		interrupted: indexer.IndexStatusIndexing,
		rotated:     indexer.IndexStatusIndexing,
		gone:        indexer.IndexStatusQueued,
	} {
		require.NoError(t, manager.SaveIndexMetadata(path, 1, time.Now(), time.Second, nil, nil))
		require.NoError(t, manager.GetPersistence().SetIndexStatus(path, string(status), 1, ""))
	}

	require.NoError(t, ts.RecoverUnfinishedTasks(context.Background()))
	ts.wg.Wait()

	assert.Equal(t, []string{interrupted}, indexed)
	assert.Equal(t, string(indexer.IndexStatusIndexed), stored(interrupted).IndexStatus)
	assert.Equal(t, string(indexer.IndexStatusNotIndexed), stored(rotated).IndexStatus)
	assert.Equal(t, string(indexer.IndexStatusNotIndexed), stored(gone).IndexStatus)

	group, err := manager.GetLogByPath(interrupted)
	require.NoError(t, err)
	assert.Equal(t, string(indexer.IndexStatusIndexed), group.IndexStatus)
}
