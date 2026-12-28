package notification

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy/logger"
)

// notificationWrite is a notification on its way to the database.
type notificationWrite struct {
	data *model.Notification
	// deliver sends the stored notification to the clients and external services.
	deliver func()
	// report, if set, is told once whether the notification was stored.
	report func(isStored bool)
}

func (w *notificationWrite) store() error {
	// A commit that failed was rolled back, but the ID it assigned is still set
	// and may belong to another notification by now.
	w.data.ID = 0
	return query.Notification.Create(w.data)
}

func (w *notificationWrite) finish(err error) {
	if err != nil {
		logger.Errorf("Notification %q was not stored: %v", w.data.Title, err)
	} else {
		w.deliver()
	}
	if w.report != nil {
		w.report(err == nil)
	}
}

// writeQueue keeps the notifications that could not be stored because another
// connection held the database lock longer than the busy timeout. One goroutine
// stores them in their original order and ends when none is left.
type writeQueue struct {
	// interval is the pause between two attempts. Each attempt also waits for
	// the lock up to the busy timeout.
	interval time.Duration
	// maxAge ends the attempts for a notification.
	maxAge time.Duration
	// limit is the number of notifications that can wait.
	limit int

	mu sync.Mutex
	// ctx ends the retries. Without one, nothing is retried.
	ctx     context.Context
	waiting []*notificationWrite
}

var writes = &writeQueue{interval: time.Second, maxAge: time.Hour, limit: 1000}

// Init enables the retries of notifications that cannot be stored because the
// database is locked. They end with ctx.
func Init(ctx context.Context) {
	writes.mu.Lock()
	defer writes.mu.Unlock()
	writes.ctx = ctx
}

// write stores and delivers a notification. While others wait for the database,
// it lines up behind them, so that the order is kept and the caller does not
// wait for the lock.
func (q *writeQueue) write(w *notificationWrite) {
	if q.enqueue(w, true) {
		return
	}
	err := w.store()
	if isDatabaseLocked(err) && q.enqueue(w, false) {
		logger.Warnf("Notification %q is stored later: %v", w.data.Title, err)
		return
	}
	w.finish(err)
}

// enqueue reports whether the queue took the notification. With isFollower, it
// only does so when others wait already.
func (q *writeQueue) enqueue(w *notificationWrite, isFollower bool) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.ctx == nil || q.ctx.Err() != nil || len(q.waiting) >= q.limit || isFollower && len(q.waiting) == 0 {
		return false
	}
	q.waiting = append(q.waiting, w)
	if len(q.waiting) == 1 {
		go q.run(q.ctx, w)
	}
	return true
}

// run stores the waiting notifications, beginning with w. A notification stays
// in the queue until it is finished, so there is never a second run. Once ctx
// has ended, each gets a last attempt until one finds the database locked.
func (q *writeQueue) run(ctx context.Context, w *notificationWrite) {
	var err error
	for ; w != nil; w = q.next() {
		if ctx.Err() == nil || !isDatabaseLocked(err) {
			err = q.retry(ctx, w)
		}
		w.finish(err)
	}
}

// next removes the first notification and returns the one after it, if any.
func (q *writeQueue) next() *notificationWrite {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting[0] = nil
	q.waiting = q.waiting[1:]
	if len(q.waiting) == 0 {
		q.waiting = nil
		return nil
	}
	return q.waiting[0]
}

// retry stores a notification as soon as the database is free. It gives up when
// ctx has ended or the notification is too old.
func (q *writeQueue) retry(ctx context.Context, w *notificationWrite) error {
	for {
		err := w.store()
		if !isDatabaseLocked(err) || ctx.Err() != nil || time.Since(w.data.CreatedAt) >= q.maxAge {
			return err
		}
		select {
		case <-ctx.Done():
		case <-time.After(q.interval):
		}
	}
}

// isDatabaseLocked reports whether SQLite refused a statement because another
// connection holds the lock. Nothing was stored then.
func isDatabaseLocked(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") ||
		strings.Contains(message, "database table is locked")
}
