package analytic

import (
	"math"
	"slices"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	historyResolution = time.Minute
	// historyFlushSize is how many minutes are written in one transaction.
	// SQLite rewrites whole pages and syncs the disk on every commit, so
	// writing rarely matters more than writing little. Queries include the
	// minutes that are not written yet; only a crash loses them.
	historyFlushSize = 30
	// maxPendingHistory bounds the memory while the database refuses writes.
	maxPendingHistory = 24 * 60
	// historyCleanupInterval is how often expired rows are deleted.
	historyCleanupInterval = 6 * time.Hour
)

// HistoryRange is a time range the charts offer. The step keeps every range
// below 200 points.
type HistoryRange struct {
	Duration time.Duration
	Step     time.Duration
}

var historyRanges = map[string]HistoryRange{
	"1h":  {Duration: time.Hour, Step: time.Minute},
	"12h": {Duration: 12 * time.Hour, Step: 5 * time.Minute},
	"1d":  {Duration: 24 * time.Hour, Step: 10 * time.Minute},
	"7d":  {Duration: 7 * 24 * time.Hour, Step: time.Hour},
}

// History is a chart range. Points holds one entry per step beginning at
// Start; an entry is nil when nothing was recorded in that time.
type History struct {
	// Start and Step are in milliseconds.
	Start  int64                    `json:"start"`
	Step   int64                    `json:"step"`
	Points []*model.AnalyticHistory `json:"points"`
}

// historySample is what one pass of the recorder measured.
type historySample struct {
	cpuUser, cpuTotal    float64
	netRecv, netSent     uint64 // bytes per second
	diskReads, diskWrite uint64 // operations since the previous pass
}

type historyRecorder struct {
	mu sync.Mutex
	// minute is the start of the minute the sums belong to, zero before the
	// first sample.
	minute  time.Time
	sums    historySample
	recvSum float64
	sentSum float64
	count   int
	// diskTime is the time the summed disk operations took place in.
	diskTime   time.Duration
	lastSample time.Time
	pending    []*model.AnalyticHistory
	// unwritten counts the minutes since the last write, failed ones included,
	// so a full disk is not tried again every minute.
	unwritten   int
	lastCleanup time.Time
}

var history = &historyRecorder{}

// add takes a sample into the average of its minute. Finishing the last
// minute of a batch writes the batch.
func (r *historyRecorder) add(now time.Time, sample historySample) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if settings.AnalyticSettings.GetHistoryDays() == 0 {
		r.reset()
		r.pending = nil
		// Rows from before it was turned off go away as well. Deleting nothing
		// does not write to the disk.
		if db := model.UseDB(); db != nil && r.cleanupDue(now) {
			r.lastCleanup = now
			if err := deleteExpiredHistory(db, now); err != nil {
				logger.Errorf("Deleting the server statistics failed: %v", err)
			}
		}
		return
	}

	minute := now.Truncate(historyResolution)
	if !r.minute.IsZero() && !minute.Equal(r.minute) {
		r.finishMinute()
		if r.unwritten >= historyFlushSize {
			r.flush(now)
		}
	}
	r.minute = minute

	r.sums.cpuUser += sample.cpuUser
	r.sums.cpuTotal += sample.cpuTotal
	r.recvSum += float64(sample.netRecv)
	r.sentSum += float64(sample.netSent)
	r.count++
	// The first sample after a start has no previous one to measure from.
	if elapsed := now.Sub(r.lastSample); !r.lastSample.IsZero() && elapsed > 0 {
		r.sums.diskReads += sample.diskReads
		r.sums.diskWrite += sample.diskWrite
		r.diskTime += elapsed
	}
	r.lastSample = now
}

func (r *historyRecorder) reset() {
	r.minute, r.sums, r.recvSum, r.sentSum, r.count, r.diskTime = time.Time{}, historySample{}, 0, 0, 0, 0
}

// current returns the average of the running minute, or nil without samples.
func (r *historyRecorder) current() *model.AnalyticHistory {
	if r.count == 0 {
		return nil
	}
	count := float64(r.count)
	point := &model.AnalyticHistory{
		Time:     r.minute.Unix(),
		CPUUser:  round(r.sums.cpuUser / count),
		CPUTotal: round(r.sums.cpuTotal / count),
		NetRecv:  int64(r.recvSum / count),
		NetSent:  int64(r.sentSum / count),
	}
	if seconds := r.diskTime.Seconds(); seconds > 0 {
		point.DiskReads = round(float64(r.sums.diskReads) / seconds)
		point.DiskWrites = round(float64(r.sums.diskWrite) / seconds)
	}
	return point
}

func (r *historyRecorder) finishMinute() {
	if point := r.current(); point != nil {
		r.pending = append(r.pending, point)
		r.unwritten++
		if excess := len(r.pending) - maxPendingHistory; excess > 0 {
			r.pending = slices.Delete(r.pending, 0, excess)
		}
	}
	r.reset()
}

// flush writes the pending minutes in one transaction and deletes expired
// rows now and then. After a failure the minutes are kept for the next try.
func (r *historyRecorder) flush(now time.Time) {
	db := model.UseDB()
	if db == nil || len(r.pending) == 0 {
		return
	}
	r.unwritten = 0
	cleanup := r.cleanupDue(now)
	err := db.Transaction(func(tx *gorm.DB) error {
		// A restart or a clock change can record a minute twice.
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&r.pending).Error; err != nil {
			return err
		}
		if !cleanup {
			return nil
		}
		return deleteExpiredHistory(tx, now)
	})
	if err != nil {
		logger.Errorf("Storing the server statistics failed: %v", err)
		return
	}
	r.pending = nil
	if cleanup {
		r.lastCleanup = now
	}
}

func (r *historyRecorder) cleanupDue(now time.Time) bool {
	return now.Sub(r.lastCleanup) >= historyCleanupInterval
}

func deleteExpiredHistory(db *gorm.DB, now time.Time) error {
	expired := now.Add(-settings.AnalyticSettings.GetHistoryRetention()).Unix()
	return db.Where("time < ?", expired).Delete(&model.AnalyticHistory{}).Error
}

// FlushHistory writes what has not been stored yet. It runs on shutdown.
func FlushHistory() {
	history.mu.Lock()
	defer history.mu.Unlock()
	history.finishMinute()
	history.flush(time.Now())
}

// GetHistory returns the statistics of a named range, averaged per step.
func GetHistory(name string, now time.Time) (*History, error) {
	window, ok := historyRanges[name]
	if !ok {
		return nil, ErrUnknownHistoryRange
	}
	step := int64(window.Step / time.Second)
	count := int64(window.Duration / window.Step)
	// The last step is the running one.
	start := now.Unix()/step*step - (count-1)*step

	// Take the unwritten minutes first: a batch written in between is then
	// seen twice instead of not at all, and the query skips it.
	history.mu.Lock()
	recent := slices.Clone(history.pending)
	if point := history.current(); point != nil {
		recent = append(recent, point)
	}
	history.mu.Unlock()
	end := now.Unix()
	if len(recent) > 0 {
		end = min(end, recent[0].Time-1)
	}

	var rows []*model.AnalyticHistory
	err := model.UseDB().Where("time >= ? AND time <= ?", start, end).Order("time").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	rows = append(rows, recent...)

	return &History{Start: start * 1000, Step: step * 1000, Points: averageSteps(rows, start, step, count)}, nil
}

// averageSteps combines the rows of every step into one point.
func averageSteps(rows []*model.AnalyticHistory, start, step, count int64) []*model.AnalyticHistory {
	points := make([]*model.AnalyticHistory, count)
	sizes := make([]int64, count)
	for _, row := range rows {
		index := (row.Time - start) / step
		if row.Time < start || index >= count {
			continue
		}
		point := points[index]
		if point == nil {
			point = &model.AnalyticHistory{Time: start + index*step}
			points[index] = point
		}
		sizes[index]++
		point.CPUUser += row.CPUUser
		point.CPUTotal += row.CPUTotal
		point.NetRecv += row.NetRecv
		point.NetSent += row.NetSent
		point.DiskReads += row.DiskReads
		point.DiskWrites += row.DiskWrites
	}
	for i, point := range points {
		if point == nil {
			continue
		}
		size := float64(sizes[i])
		point.CPUUser = round(point.CPUUser / size)
		point.CPUTotal = round(point.CPUTotal / size)
		point.NetRecv /= sizes[i]
		point.NetSent /= sizes[i]
		point.DiskReads = round(point.DiskReads / size)
		point.DiskWrites = round(point.DiskWrites / size)
	}
	return points
}

func round(value float64) float64 {
	return math.Round(value*100) / 100
}
