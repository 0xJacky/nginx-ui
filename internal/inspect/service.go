package inspect

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy/logger"
)

// Pipeline tuning.
const (
	queueSize           = 8192
	flushInterval       = time.Second
	flushRecords        = 500
	maintenanceInterval = 10 * time.Minute
	budgetCheckInterval = time.Minute
	subscriberBuffer    = 256
)

// sampler lets through up to perSecond ordinary events a second.
type sampler struct {
	second int64
	used   int
}

func (s *sampler) allow(t time.Time, perSecond int) bool {
	if sec := t.Unix(); sec != s.second {
		s.second, s.used = sec, 0
	}
	if s.used >= perSecond {
		return false
	}
	s.used++
	return true
}

// flaggedFactor is how many more events with a finding or a server error are
// stored a second than ordinary ones. They have a limit too, so that an
// attack or an outage, where every request is one of them, cannot grow the
// database without bound between two maintenance runs.
const flaggedFactor = 10

// samplers limit the stored events a second.
type samplers struct {
	ordinary, flagged sampler
}

// storePolicy decides whether an event is stored and why: events with a
// finding above info or a server error before ordinary ones, each up to its
// rate. Every event counts in the rollups whatever is decided here.
func storePolicy(ev *Event, res Result, s *samplers, perSecond int) (bool, string) {
	why := ""
	for _, f := range res.Findings {
		if f.Severity != SeverityInfo {
			why = "finding"
			break
		}
	}
	if why == "" && ev.Status >= 500 {
		why = "error"
	}
	if why != "" {
		if s.flagged.allow(ev.Time, perSecond*flaggedFactor) {
			return true, why
		}
		return false, ""
	}
	if s.ordinary.allow(ev.Time, perSecond) {
		return true, "sample"
	}
	return false, ""
}

// Status is what the inspection pipeline is doing.
type Status struct {
	Enabled       bool              `json:"enabled"`
	Running       bool              `json:"running"`
	ListenAddress string            `json:"listen_address"`
	Error         string            `json:"error,omitempty"`
	Receiver      ReceiverStats     `json:"receiver"`
	Stored        uint64            `json:"stored"`
	WriteErrors   uint64            `json:"write_errors"`
	LastWrite     time.Time         `json:"last_write"`
	Database      string            `json:"database"`
	Maintenance   MaintenanceReport `json:"maintenance"`
	// Mode is observe or enforce, AutoBlocked the clients blocked since
	// the start.
	Mode        string `json:"mode"`
	AutoBlocked uint64 `json:"auto_blocked"`
}

// Service runs the pipeline: receiver, detector, redaction, sampling and the
// batched writer, plus the periodic maintenance of the database.
type Service struct {
	Detector *Detector
	// countries looks up the country of clients, nil when that is off.
	countries *countryCache
	Store     *Store
	// blocker blocks clients in the enforce mode.
	blocker *autoBlocker

	receiver *Receiver
	address  string
	running  atomic.Bool
	stored   atomic.Uint64
	failed   atomic.Uint64
	lastErr  atomic.Pointer[string]
	lastPut  atomic.Int64

	// cfg is a copy of the settings the service was started with.
	cfg *settings.Inspect

	subMu sync.Mutex
	subs  map[chan Live]struct{}
	// ended is set once the service publishes nothing more.
	ended bool
}

// Live is an event as the live view shows it, with what the detector found.
type Live struct {
	Event    *Event    `json:"event"`
	Findings []Finding `json:"findings,omitempty"`
	Score    float64   `json:"score"`
	Stored   bool      `json:"stored"`
}

var current atomic.Pointer[Service]

// Current returns the running service, nil when inspection is off.
func Current() *Service { return current.Load() }

// retryDelay is how long after a failed start inspection is started again.
// While Nginx UI hands over to a new process, after an upgrade or a restart
// from the web interface, the old one still holds the listen address.
var retryDelay = 5 * time.Second

// lifecycle is the running service and how to stop it, so that a change of
// the settings takes effect without restarting Nginx UI.
var lifecycle struct {
	sync.Mutex
	root context.Context
	stop context.CancelFunc
	done chan struct{}
	// socket stays open from one service to the next while the listen
	// address stays the same: with no socket, nginx gets "connection
	// refused" and logs an error for every request.
	socket     net.PacketConn
	socketAddr string
	// retry starts inspection again after a failure, which is logged once.
	retry   *time.Timer
	failure string
}

// Start runs inspection, when it is enabled in the settings, until ctx ends.
// Restart applies a change of the settings later on.
func Start(ctx context.Context) {
	lifecycle.Lock()
	lifecycle.root = ctx
	lifecycle.Unlock()
	if err := startSavedForwardWorker(ctx); err != nil {
		logger.Error("inspect: cannot start forwarding receiver:", err)
		go retryForwardWorker(ctx)
	}
	Restart()
	// The process can live on after ctx ends, as the connection proxy of the
	// one that replaced it, so the socket is given up here.
	context.AfterFunc(ctx, func() { release(ctx) })

	follow(ctx)
}

// following counts the calls of follow that a retry started, for the tests.
var following sync.WaitGroup

// follow brings the nginx configuration in line with the settings, after a
// start or once a failed start succeeded.
func follow(ctx context.Context) {
	if ForwardingEnabled() {
		return
	}
	enabled := settings.InspectSettings.Enabled
	if !enabled && !installed() {
		// Inspection was never used: spare the start reading every site.
		return
	}

	// The settings page pauses and resumes the sites, but an edit of app.ini
	// turns inspection off or on without it, and a pause or a resume can
	// fail. Off, sites that still send to it would fill the error log of
	// nginx; on, the sites a pause took out get their inspection back.
	EnabledChanged(ctx, enabled)
	if !enabled {
		return
	}
	// An upgrade of Nginx UI or of nginx can change the log formats: the
	// fields of a new version, or variables nginx now offers. Writing them
	// again on start moves inspected sites over; a format that did not
	// change is left alone and nginx is not reloaded.
	if err := RefreshFormats(); err != nil {
		logger.Warn("inspect: write log formats:", err)
	}
	if err := Retarget(ctx); err != nil {
		logger.Warn("inspect: send to the new listen address:", err)
	}
}

func retryForwardWorker(ctx context.Context) {
	ticker := time.NewTicker(retryDelay)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := startSavedForwardWorker(ctx); err == nil {
				return
			} else {
				logger.Error("inspect: cannot start forwarding receiver:", err)
			}
		}
	}
}

// release stops the service of a start whose context ended and closes its
// socket.
func release(ctx context.Context) {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if lifecycle.root != ctx {
		return
	}
	halt()
	current.Store(nil)
	closeSocket()
}

// halt stops the running service and waits for it to write its last batch and
// close the database. The caller holds the lifecycle lock.
func halt() {
	if lifecycle.retry != nil {
		lifecycle.retry.Stop()
		lifecycle.retry = nil
	}
	if lifecycle.stop != nil {
		lifecycle.stop()
		<-lifecycle.done
		lifecycle.stop, lifecycle.done = nil, nil
	}
}

// closeSocket gives up the kept socket. The caller holds the lifecycle lock.
func closeSocket() {
	if lifecycle.socket != nil {
		_ = lifecycle.socket.Close()
		lifecycle.socket, lifecycle.socketAddr = nil, ""
	}
}

// Restart stops the running service and starts it again with the current
// settings when they enable it. It does nothing before Start.
func Restart() {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	restart()
}

// restart is Restart for a caller that holds the lifecycle lock.
func restart() {
	halt()

	root := lifecycle.root
	// The service works with a copy: a save writes into the live settings
	// while it runs, and every save that changes them restarts it.
	live := *settings.InspectSettings
	cfg := &live
	enabled := root != nil && root.Err() == nil && cfg.Enabled
	if !enabled || lifecycle.socketAddr != cfg.GetListenAddress() {
		closeSocket()
	}
	if !enabled {
		current.Store(nil)
		lifecycle.failure = ""
		return
	}
	svc, err := newService(cfg)
	if err != nil {
		msg := err.Error()
		if msg != lifecycle.failure {
			logger.Error("inspect: cannot start, trying again every", retryDelay, ":", err)
		}
		lifecycle.failure = msg
		fail(cfg, msg)
		return
	}
	lifecycle.failure = ""
	current.Store(svc)
	ctx, cancel := context.WithCancel(root)
	done := make(chan struct{})
	lifecycle.stop, lifecycle.done = cancel, done
	go func() {
		defer close(done)
		svc.run(ctx)
		current.CompareAndSwap(svc, nil)
		if ctx.Err() == nil {
			// The socket broke. The lock is taken once done is closed, since
			// a restart holds it while it waits for that.
			go recoverFrom(svc, done)
		}
	}()
}

// fail shows why inspection does not run and starts it again in a moment. The
// caller holds the lifecycle lock.
func fail(cfg *settings.Inspect, msg string) {
	failed := &Service{address: cfg.GetListenAddress()}
	failed.lastErr.Store(&msg)
	current.Store(failed)
	root := lifecycle.root
	var timer *time.Timer
	timer = time.AfterFunc(retryDelay, func() {
		lifecycle.Lock()
		defer lifecycle.Unlock()
		// Another restart may have come first.
		if lifecycle.retry != timer {
			return
		}
		restart()
		if lifecycle.stop != nil {
			following.Go(func() { follow(root) })
		}
	})
	lifecycle.retry = timer
}

// recoverFrom starts inspection again after the receiver of svc stopped on
// its own.
func recoverFrom(svc *Service, done chan struct{}) {
	<-done
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if lifecycle.done != done {
		return
	}
	halt()
	closeSocket()
	msg := "the receiver stopped"
	if last := svc.lastErr.Load(); last != nil {
		msg = *last
	}
	fail(svc.cfg, msg)
}

// keptReceiver reads from the socket of the previous service, or opens one.
// The caller holds the lifecycle lock.
func keptReceiver(cfg *settings.Inspect) (*Receiver, error) {
	address := cfg.GetListenAddress()
	if lifecycle.socket == nil {
		r, err := Listen(address, queueSize, cfg.GetMaxBodyBytes)
		if err != nil {
			return nil, err
		}
		lifecycle.socket, lifecycle.socketAddr = r.conn, address
	}
	return newReceiver(lifecycle.socket, queueSize, cfg.GetMaxBodyBytes, true), nil
}

func newService(cfg *settings.Inspect) (*Service, error) {
	// The socket comes first and stays open when the database fails: sites
	// that are inspected already would fill the error log of nginx.
	receiver, err := keptReceiver(cfg)
	if err != nil {
		return nil, err
	}
	store, err := OpenStore(cfg.GetDatabasePath())
	if err != nil {
		return nil, err
	}
	svc := &Service{
		Detector: NewDetector(0),
		Store:    store,
		receiver: receiver,
		address:  receiver.Addr().String(),
		subs:     map[chan Live]struct{}{},
		blocker:  newAutoBlocker(),
		cfg:      cfg,
	}
	if cfg.CountryLookup {
		svc.countries = newCountryCache(nil)
	}
	return svc, nil
}

// PolicyFromSettings returns the retention and size budget of the settings.
func PolicyFromSettings() Policy {
	return policyOf(settings.InspectSettings)
}

func policyOf(cfg *settings.Inspect) Policy {
	return Policy{
		EventRetention:   cfg.GetRetention(),
		FindingRetention: cfg.GetFindingRetention(),
		MaxBytes:         cfg.GetMaxDatabaseBytes(),
	}
}

func (s *Service) run(ctx context.Context) {
	s.running.Store(true)
	defer s.running.Store(false)
	defer s.Store.Close()
	defer s.closeSubscribers()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		if err := s.receiver.Run(ctx); err != nil {
			logger.Error("inspect: receiver stopped:", err)
			msg := err.Error()
			s.lastErr.Store(&msg)
		}
	}()

	var wg sync.WaitGroup
	wg.Go(func() { s.pollForwarding(ctx) })
	wg.Go(func() {
		maintain := func() time.Time {
			now := time.Now()
			if r := s.Store.Maintain(ctx, policyOf(s.cfg), now); r.Error != "" {
				logger.Warn("inspect: maintenance:", r.Error)
			}
			if _, err := purgeExpiredBlocks(ctx, now); err != nil {
				logger.Warn("inspect: delete expired blocks:", err)
			}
			return now
		}
		last := maintain()
		// The size is checked every minute, which only reads two pragmas,
		// so a burst that fills the budget is cut back before the next
		// regular run.
		t := time.NewTicker(budgetCheckInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				if now.Sub(last) >= maintenanceInterval || s.Store.OverBudget(ctx, policyOf(s.cfg).MaxBytes) {
					last = maintain()
				}
			}
		}
	})
	if s.blocker != nil {
		wg.Go(func() { s.blocker.run(ctx) })
	}
	defer wg.Wait()

	s.consume(ctx, s.receiver.Events(), s.cfg.GetMaxEventsPerSecond)
	// The receiver can stop on an error; the others end with ctx.
	cancel()
}

// maxAhead is how far the clock of nginx may be ahead.
const maxAhead = time.Minute

// notAhead dates an event from the future now. The minute windows only move
// forward, so one such event would hold them until its time comes.
func notAhead(ev *Event, now time.Time) {
	if ev.Time.Sub(now) > maxAhead {
		ev.Time = now
	}
}

// consume runs the events through the detector and writes them in batches
// until in is closed.
func (s *Service) consume(ctx context.Context, in <-chan *Event, perSecond func() int) {
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	var (
		batch   Batch
		sampled samplers
		hosts   hostLimiter
	)
	flush := func() {
		if batch.Len() == 0 {
			return
		}
		// The writer outlives ctx by a moment so that the last batch is
		// not lost on shutdown.
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		n := 0
		for _, r := range batch.Records {
			if r.Store {
				n++
			}
		}
		if err := s.Store.Write(wctx, &batch); err != nil {
			s.failed.Add(1)
			msg := err.Error()
			s.lastErr.Store(&msg)
			logger.Warn("inspect: write:", err)
		} else {
			// A write works again, for example since the disk has space.
			s.lastErr.Store(nil)
			s.stored.Add(uint64(n))
			s.lastPut.Store(time.Now().UnixMilli())
		}
		batch = Batch{}
	}
	defer flush()
	for {
		select {
		case ev, ok := <-in:
			if !ok {
				return
			}
			notAhead(ev, time.Now())
			if s.countries != nil {
				ev.Country = s.countries.Country(ev.RemoteAddr)
			}
			res := s.Detector.Inspect(ev)
			if clientProven(ev) {
				s.blocker.consider(s.cfg, ev.RemoteAddr, res, time.Now())
			}
			Redact(ev)
			store, why := storePolicy(ev, res, &sampled, perSecond())
			batch.Add(Record{Event: ev, Result: res, Store: store, StoredBy: why, RollupHost: hosts.rollupHost(ev)})
			s.publish(Live{Event: ev, Findings: res.Findings, Score: res.Score, Stored: store})
			if len(batch.Records) >= flushRecords {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

// Subscribe returns a channel of live events. A subscriber that does not keep
// up misses events instead of slowing the pipeline down. cancel must be
// called when done.
func (s *Service) Subscribe() (<-chan Live, func()) {
	ch := make(chan Live, subscriberBuffer)
	s.subMu.Lock()
	defer s.subMu.Unlock()
	if s.ended {
		close(ch)
		return ch, func() {}
	}
	s.subs[ch] = struct{}{}
	return ch, func() {
		s.subMu.Lock()
		defer s.subMu.Unlock()
		if _, ok := s.subs[ch]; ok {
			delete(s.subs, ch)
			close(ch)
		}
	}
}

// closeSubscribers ends the live views when the service ends, so that they
// connect again to the next one.
func (s *Service) closeSubscribers() {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	s.ended = true
	for ch := range s.subs {
		delete(s.subs, ch)
		close(ch)
	}
}

func (s *Service) publish(l Live) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- l:
		default:
		}
	}
}

// Status reports what the service is doing.
func (s *Service) Status() Status {
	st := Status{
		Enabled:       settings.InspectSettings.Enabled,
		Running:       s.running.Load(),
		ListenAddress: s.address,
		Stored:        s.stored.Load(),
		WriteErrors:   s.failed.Load(),
		Mode:          settings.InspectModeObserve,
	}
	if msg := s.lastErr.Load(); msg != nil {
		st.Error = *msg
	}
	if ms := s.lastPut.Load(); ms > 0 {
		st.LastWrite = time.UnixMilli(ms)
	}
	if s.receiver != nil {
		st.Receiver = s.receiver.Stats()
	}
	if settings.InspectSettings.IsEnforcing() {
		st.Mode = settings.InspectModeEnforce
	}
	if s.blocker != nil {
		st.AutoBlocked = s.blocker.blocked.Load()
	}
	if s.Store != nil {
		st.Database = s.Store.Path()
		st.Maintenance = s.Store.LastMaintenance()
	}
	return st
}
