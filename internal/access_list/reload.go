package access_list

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy/logger"
)

// reloadRetryInterval spaces the attempts to load pending lists while the
// configuration does not pass the test, for example because a site is broken.
const reloadRetryInterval = time.Minute

// Nginx access of the deferred reload. Tests replace it.
var (
	lastConfigLoad = nginx.LastConfigLoad
	isNginxRunning = nginx.IsRunning
	reloadPending  = func() error {
		if result := nginx.Control(nginx.TestConfig); result.IsError() {
			return result.GetError()
		}
		if result := nginx.Control(nginx.Reload); result.IsError() {
			return result.GetError()
		}
		return nil
	}
)

// deferredReload is the one reload shared by every list that waits for it.
// Which lists wait is stored in the database, so a restart of Nginx UI does not
// lose them.
type deferredReload struct {
	mu    sync.Mutex
	timer *time.Timer
	// dueAt is when the reload runs, zero when no list waits.
	dueAt time.Time
	// writtenAt is when the last pending file was written. A reload that
	// started later loaded it.
	writtenAt time.Time
	lastError string
	// replicate pushes lists that became live to the nodes that use them.
	replicate func(slugs []string, refs []Reference)
}

var deferred deferredReload

// PendingReload describes the reload the pending lists wait for.
type PendingReload struct {
	// ReloadAt is when Nginx is reloaded next.
	ReloadAt time.Time `json:"reload_at"`
	// Error is the reason the previous attempt failed.
	Error string `json:"reload_error,omitempty"`
}

// CurrentPendingReload returns the reload pending lists wait for, or nil when
// there is none.
func CurrentPendingReload() *PendingReload {
	deferred.mu.Lock()
	defer deferred.mu.Unlock()
	if deferred.dueAt.IsZero() {
		return nil
	}
	return &PendingReload{ReloadAt: deferred.dueAt, Error: deferred.lastError}
}

// InitDeferredReload resumes the reload the lists stored as pending wait for,
// and applies them early when something else reloads Nginx. replicate receives
// the lists a deferred reload made live.
func InitDeferredReload(ctx context.Context, replicate func(slugs []string, refs []Reference)) {
	deferred.mu.Lock()
	deferred.replicate = replicate
	deferred.mu.Unlock()

	unsubscribe := event.Subscribe(func(e event.Event) {
		// The event fires inside the reload, whose caller may hold the apply
		// lock, so the work moves to its own goroutine.
		if e.Type == event.TypeNginxReloaded && CurrentPendingReload() != nil {
			go runDeferredReload(false)
		}
	})
	context.AfterFunc(ctx, func() {
		unsubscribe()
		deferred.reset()
	})

	if pending, err := pendingLists(); err != nil {
		logger.Errorf("Loading access lists that wait for a reload failed: %v", err)
	} else if len(pending) > 0 {
		deferReload(time.Now())
	}
}

func pendingLists() ([]*model.AccessList, error) {
	a := query.AccessList
	return a.Where(a.ReloadPending.Is(true)).Find()
}

// deferReload schedules the shared reload for at, or keeps the earlier one that
// is already scheduled.
func deferReload(at time.Time) {
	deferred.mu.Lock()
	defer deferred.mu.Unlock()
	deferred.writtenAt = time.Now()
	if !deferred.dueAt.IsZero() && deferred.dueAt.Before(at) {
		return
	}
	deferred.schedule(at)
}

func (d *deferredReload) schedule(at time.Time) {
	if d.timer != nil {
		d.timer.Stop()
	}
	d.dueAt = at
	d.timer = time.AfterFunc(time.Until(at), func() { runDeferredReload(true) })
}

func (d *deferredReload) reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.timer != nil {
		d.timer.Stop()
	}
	d.timer = nil
	d.dueAt = time.Time{}
	d.lastError = ""
}

func (d *deferredReload) isLoaded() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return lastConfigLoad().After(d.writtenAt)
}

// runDeferredReload makes the pending lists live. It only settles them when
// something else reloaded Nginx since they were written, and reloads itself
// when isDue is set.
//
// Every pending file passed the test when it was stored, so a failure here
// comes from another part of the configuration. The lists stay stored, Nginx
// keeps its running configuration, and the reload is tried again.
func runDeferredReload(isDue bool) {
	release := config.LockApply()
	defer release()

	if !deferred.isLoaded() {
		if !isDue {
			return
		}
		pending, err := pendingLists()
		if err != nil {
			deferred.fail(err, nil)
			return
		}
		if len(pending) == 0 {
			deferred.reset()
			return
		}
		// Reloading a stopped Nginx would start it. It reads the stored files
		// whenever it is started.
		if !isNginxRunning() {
			deferred.retry()
			return
		}
		if err := reloadPending(); err != nil {
			deferred.fail(err, pending)
			return
		}
	}
	settlePending()
}

func (d *deferredReload) retry() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.schedule(time.Now().Add(reloadRetryInterval))
}

// fail records why the reload failed, notifies the operator the first time, and
// schedules the next attempt.
func (d *deferredReload) fail(err error, lists []*model.AccessList) {
	logger.Errorf("Reloading Nginx for updated access lists failed: %v", err)

	d.mu.Lock()
	isFirst := d.lastError == ""
	d.lastError = err.Error()
	d.schedule(time.Now().Add(reloadRetryInterval))
	d.mu.Unlock()

	if !isFirst || len(lists) == 0 {
		return
	}
	names := make([]string, 0, len(lists))
	for _, list := range lists {
		names = append(names, list.Name)
	}
	notification.Error("Access List Reload Failed", "Access lists %{lists} are stored but not applied, because Nginx could not be reloaded: %{error}", map[string]any{
		"lists": strings.Join(names, ", "),
		"error": err.Error(),
	})
}

// settlePending records that the running Nginx uses every pending list, and
// replicates them. The caller holds the apply lock, and Nginx was reloaded
// after the files were written.
func settlePending() {
	pending, err := pendingLists()
	if err != nil {
		deferred.fail(err, nil)
		return
	}
	if len(pending) == 0 {
		deferred.reset()
		return
	}

	ids := make([]uint64, 0, len(pending))
	for _, list := range pending {
		ids = append(ids, list.ID)
	}
	// UpdateColumn leaves updated_at alone: the content of the list is the same.
	a := query.AccessList
	if _, err = a.Where(a.ID.In(ids...)).UpdateColumn(a.ReloadPending, false); err != nil {
		deferred.fail(err, nil)
		return
	}
	deferred.reset()

	deferred.mu.Lock()
	replicate := deferred.replicate
	deferred.mu.Unlock()
	if replicate == nil {
		return
	}
	lists, err := All()
	if err != nil {
		logger.Errorf("Replicating updated access lists failed: %v", err)
		return
	}
	var slugs []string
	for _, list := range pending {
		slugs = append(slugs, list.Slug)
		for _, dependent := range Dependents(list.ID, lists) {
			slugs = append(slugs, dependent.Slug)
		}
	}
	slices.Sort(slugs)
	slugs = slices.Compact(slugs)
	go replicate(slugs, FilterReferences(ScanReferences(), slugs...))
}
