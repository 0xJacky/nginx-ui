package analytic

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/testdb"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// start is on a full day, so the steps of every range line up with it. It is a
// recent one: FlushHistory deletes the rows that expired by the real clock, so
// the tests would fail once a fixed date is older than the retention.
var start = time.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)

func useHistory(t *testing.T, days int) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(testdb.DSN(t)), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.AnalyticHistory{}))
	model.Use(db)
	previousDays, previous := settings.AnalyticSettings.HistoryDays, history
	settings.AnalyticSettings.HistoryDays = days
	history = &historyRecorder{}
	t.Cleanup(func() {
		settings.AnalyticSettings.HistoryDays, history = previousDays, previous
		model.Use(nil)
	})
	return db
}

func rowCount(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var count int64
	require.NoError(t, db.Model(&model.AnalyticHistory{}).Count(&count).Error)
	return count
}

// record feeds two samples per minute.
func record(from time.Time, minutes int, sample historySample) {
	for i := range minutes * 2 {
		history.add(from.Add(time.Duration(i)*30*time.Second), sample)
	}
}

func TestSamplesAreAveragedPerMinute(t *testing.T) {
	useHistory(t, 7)
	history.add(start, historySample{cpuUser: 10, cpuTotal: 20, netRecv: 1000, netSent: 10, diskReads: 999})
	history.add(start.Add(20*time.Second), historySample{cpuUser: 20, cpuTotal: 40, netRecv: 3000, netSent: 30, diskReads: 40, diskWrite: 10})
	history.add(start.Add(40*time.Second), historySample{cpuUser: 30, cpuTotal: 60, netRecv: 5000, netSent: 50, diskReads: 60, diskWrite: 30})
	history.add(start.Add(time.Minute), historySample{})

	require.Len(t, history.pending, 1)
	assert.Equal(t, &model.AnalyticHistory{
		Time: start.Unix(), CPUUser: 20, CPUTotal: 40, NetRecv: 3000, NetSent: 30,
		// 100 reads and 40 writes in 40 seconds. The first sample has no
		// earlier one, so its operations belong to an unknown time.
		DiskReads: 2.5, DiskWrites: 1,
	}, history.pending[0])
}

func TestHistoryIsWrittenInBatches(t *testing.T) {
	db := useHistory(t, 7)
	record(start, historyFlushSize, historySample{cpuTotal: 50})
	assert.Zero(t, rowCount(t, db))

	history.add(start.Add(historyFlushSize*time.Minute), historySample{cpuTotal: 50})
	assert.EqualValues(t, historyFlushSize, rowCount(t, db))
	assert.Empty(t, history.pending)

	// The shutdown writes the rest, and a restart within the same minute
	// replaces the row.
	FlushHistory()
	assert.EqualValues(t, historyFlushSize+1, rowCount(t, db))
	history = &historyRecorder{}
	history.add(start.Add(historyFlushSize*time.Minute+10*time.Second), historySample{cpuTotal: 70})
	FlushHistory()
	assert.EqualValues(t, historyFlushSize+1, rowCount(t, db))
}

func TestHistoryCombinesStoredAndRecentMinutes(t *testing.T) {
	useHistory(t, 7)
	record(start, 45, historySample{cpuTotal: 50, netRecv: 100})
	now := start.Add(45*time.Minute - time.Second)

	hour, err := GetHistory("1h", now)
	require.NoError(t, err)
	require.Len(t, hour.Points, 60)
	assert.EqualValues(t, 60_000, hour.Step)
	assert.Equal(t, start.Add(-15*time.Minute).UnixMilli(), hour.Start)
	for i, point := range hour.Points {
		if i < 15 {
			assert.Nil(t, point, "minute %d was not recorded", i)
			continue
		}
		require.NotNil(t, point, "minute %d", i)
		assert.Equal(t, 50.0, point.CPUTotal)
		assert.EqualValues(t, 100, point.NetRecv)
	}

	for name, want := range map[string]int{"12h": 144, "1d": 144, "7d": 168} {
		longer, err := GetHistory(name, now)
		require.NoError(t, err)
		assert.Len(t, longer.Points, want, name)
		assert.Equal(t, 50.0, longer.Points[want-1].CPUTotal, name)
	}

	_, err = GetHistory("1y", now)
	assert.ErrorIs(t, err, ErrUnknownHistoryRange)
}

func TestStepsAverageTheirRows(t *testing.T) {
	points := averageSteps([]*model.AnalyticHistory{
		{Time: 0, CPUTotal: 90},
		{Time: 100, CPUTotal: 10, NetSent: 10, DiskReads: 1},
		{Time: 160, CPUTotal: 20, NetSent: 30, DiskReads: 2},
		{Time: 400, CPUTotal: 90},
	}, 100, 100, 3)
	require.NotNil(t, points[0])
	assert.Equal(t, model.AnalyticHistory{Time: 100, CPUTotal: 15, NetSent: 20, DiskReads: 1.5}, *points[0])
	assert.Nil(t, points[1])
	assert.Nil(t, points[2])
}

func TestExpiredRowsAreDeleted(t *testing.T) {
	db := useHistory(t, 2)
	require.NoError(t, db.Create([]model.AnalyticHistory{
		{Time: start.Add(-49 * time.Hour).Unix()},
		{Time: start.Add(-47 * time.Hour).Unix()},
	}).Error)
	record(start, historyFlushSize+1, historySample{})
	assert.EqualValues(t, historyFlushSize+1, rowCount(t, db))
}

func TestNothingIsWrittenWhenTurnedOff(t *testing.T) {
	db := useHistory(t, 0)
	require.NoError(t, db.Create(&model.AnalyticHistory{Time: start.Add(-time.Hour).Unix()}).Error)
	record(start, 3*historyFlushSize, historySample{cpuTotal: 50})
	FlushHistory()
	assert.Zero(t, rowCount(t, db), "rows from before it was turned off are deleted")
}

func TestFailedWritesAreRetriedWithinALimit(t *testing.T) {
	db := useHistory(t, 7)
	fail := true
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:fail", func(tx *gorm.DB) {
		if fail {
			_ = tx.AddError(errors.New("disk full"))
		}
	}))
	record(start, maxPendingHistory+10, historySample{cpuTotal: 50})
	assert.Len(t, history.pending, maxPendingHistory)

	fail = false
	FlushHistory()
	assert.EqualValues(t, maxPendingHistory, rowCount(t, db))
	assert.Empty(t, history.pending)
}

// TestDailyDiskWrites measures what a day of history writes. The rollback
// journal SQLite uses by default holds a copy of every changed page on top,
// which at most doubles the result. Set HISTORY_WRITES to run it.
func TestDailyDiskWrites(t *testing.T) {
	if os.Getenv("HISTORY_WRITES") == "" {
		t.Skip("measurement, not a check")
	}
	path := filepath.Join(t.TempDir(), "size.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.AnalyticHistory{}))
	useHistory(t, 7)
	model.Use(db)

	// A full table first, so the deletes of a steady state are included.
	varied := func(i int) historySample {
		return historySample{cpuUser: float64(i%97) + .37, cpuTotal: float64(i%89) + .73, netRecv: uint64(i * 7919 % 9_000_000), netSent: uint64(i * 104729 % 9_000_000), diskReads: uint64(i % 50), diskWrite: uint64(i % 90)}
	}
	day := 24 * 60 * 2
	for i := range 8 * day {
		history.add(start.Add(time.Duration(i)*30*time.Second), varied(i))
	}
	info, err := os.Stat(path)
	require.NoError(t, err)
	t.Logf("database with 7 days: %d KiB, %d rows", info.Size()/1024, rowCount(t, db))

	// Under WAL without checkpoints the log holds every page of every commit.
	require.NoError(t, db.Exec("PRAGMA journal_mode=WAL").Error)
	require.NoError(t, db.Exec("PRAGMA wal_autocheckpoint=0").Error)
	for i := range day {
		history.add(start.Add(8*24*time.Hour+time.Duration(i)*30*time.Second), varied(i))
	}
	info, err = os.Stat(path + "-wal")
	require.NoError(t, err)
	t.Logf("one day: %d commits, %d KiB of pages", 24*60/historyFlushSize, info.Size()/1024)
}
