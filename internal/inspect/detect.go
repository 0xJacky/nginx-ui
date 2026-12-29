package inspect

import (
	"container/list"
	"math"
	"sort"
	"sync"
	"time"
)

// Thresholds of the behavioural rules, per client and minute unless noted.
// They are deliberately conservative: a finding should be worth a look.
var Thresholds = struct {
	Flood            int     // requests a minute
	NotFound         int     // 404 answers a minute
	NotFoundRatio    float64 // share of 404 answers among them
	AuthFailures     int     // 401 and 403 answers a minute
	Hosts            int     // distinct hosts or SNI a minute
	StreamFlood      int     // stream sessions a minute
	EmptySessions    int     // stream sessions without a byte received
	ServerErrors     int     // 5xx answers of one host a minute
	ServerErrorRatio float64 // share of 5xx answers of one host
	SlowRequest      float64 // seconds a single request may take
}{
	Flood:            600,
	NotFound:         30,
	NotFoundRatio:    0.5,
	AuthFailures:     20,
	Hosts:            10,
	StreamFlood:      300,
	EmptySessions:    30,
	ServerErrors:     20,
	ServerErrorRatio: 0.2,
	SlowRequest:      10,
}

// scoreHalfLife is how fast the risk score of a client fades.
const scoreHalfLife = time.Hour

// maxMinuteScore is the most a client's risk score can rise within a minute.
const maxMinuteScore = 30

// defaultMaxClients bounds the client profiles kept in memory.
const defaultMaxClients = 50_000

// window counts one minute of traffic.
type window struct {
	minute        int64
	requests      int
	notFound      int
	authFailures  int
	serverErrors  int
	sessions      int
	emptySessions int
	hosts         map[string]struct{}
	// points is what the minute added to the risk score.
	points float64
}

// maxLate is how many minutes a request can arrive late. One that is older
// means that the clock was set back.
const maxLate = 2

// startsMinute reports whether an event of minute starts a new window after the
// one of current.
func startsMinute(minute, current int64) bool {
	return minute > current || minute < current-maxLate
}

func (w *window) reset(minute int64) {
	*w = window{minute: minute}
}

// ClientProfile is what Nginx UI knows about one client address.
type ClientProfile struct {
	Addr      string    `json:"addr"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	Requests  int64     `json:"requests"`
	Sessions  int64     `json:"sessions"`
	Errors    int64     `json:"errors"`
	// BytesSent and BytesReceived are what nginx sent the client and received
	// from it.
	BytesSent     int64 `json:"bytes_sent"`
	BytesReceived int64 `json:"bytes_received"`
	Findings      int64 `json:"findings"`
	// Score is the decayed sum of the weights of its findings.
	Score     float64  `json:"score"`
	LastRules []string `json:"last_rules,omitempty"`

	scoredAt time.Time
	win      window
	fired    map[string]int64 // rule -> minute it last fired
}

// decay brings the score to now.
func (p *ClientProfile) decay(now time.Time) {
	elapsed := now.Sub(p.scoredAt)
	if !p.scoredAt.IsZero() && elapsed <= 0 && elapsed > -maxLate*time.Minute {
		return
	}
	if !p.scoredAt.IsZero() && p.Score > 0 && elapsed > 0 {
		p.Score *= math.Pow(0.5, float64(elapsed)/float64(scoreHalfLife))
	}
	p.scoredAt = now
}

// hostWindow counts one minute of a host, for the operational insights.
type hostWindow struct {
	minute       int64
	requests     int
	serverErrors int
	fired        map[string]int64
}

// Result is what the detector made of one event.
type Result struct {
	Findings []Finding
	// Score is the risk score of the client after the event.
	Score float64
}

// Detector runs the rules. It keeps a bounded profile per client address,
// least recently seen first out, and is safe for concurrent use.
type Detector struct {
	mu         sync.Mutex
	maxClients int
	clients    map[string]*list.Element
	order      *list.List
	hosts      map[string]*hostWindow
}

// NewDetector returns a detector keeping up to maxClients profiles, the
// default when maxClients is not positive.
func NewDetector(maxClients int) *Detector {
	if maxClients <= 0 {
		maxClients = defaultMaxClients
	}
	return &Detector{
		maxClients: maxClients,
		clients:    map[string]*list.Element{},
		order:      list.New(),
		hosts:      map[string]*hostWindow{},
	}
}

func (d *Detector) profile(addr string, now time.Time) *ClientProfile {
	if el, ok := d.clients[addr]; ok {
		d.order.MoveToFront(el)
		return el.Value.(*ClientProfile)
	}
	p := &ClientProfile{Addr: addr, FirstSeen: now, fired: map[string]int64{}}
	d.clients[addr] = d.order.PushFront(p)
	for d.order.Len() > d.maxClients {
		oldest := d.order.Back()
		d.order.Remove(oldest)
		delete(d.clients, oldest.Value.(*ClientProfile).Addr)
	}
	return p
}

// once reports whether rule may fire for this minute and marks it fired: a
// behaviour is reported once a minute, not on every request that continues it.
func once(fired map[string]int64, rule string, minute int64) bool {
	if fired[rule] == minute {
		return false
	}
	fired[rule] = minute
	return true
}

// Inspect runs every rule on ev and updates the profile of its client.
func (d *Detector) Inspect(ev *Event) Result {
	findings := matchSignatures(ev)
	findings = append(findings, matchProtocol(ev)...)
	return d.inspect(ev, findings, false)
}

func (d *Detector) inspectForwarded(ev *Event, findings []Finding) Result {
	return d.inspect(ev, append([]Finding(nil), findings...), true)
}

func (d *Detector) inspect(ev *Event, findings []Finding, forwarded bool) Result {
	now := ev.Time
	minute := now.Unix() / 60

	d.mu.Lock()
	defer d.mu.Unlock()

	p := d.profile(ev.RemoteAddr, now)
	if now.After(p.LastSeen) {
		p.LastSeen = now
	}
	// Requests arrive a little out of order: one of the minute before counts
	// in the current one, or it would start the minute and its score limit over.
	if startsMinute(minute, p.win.minute) {
		p.win.reset(minute)
	}
	w := &p.win
	minute = w.minute
	host := ev.Host
	if ev.Kind == KindStream {
		host = ev.PrereadSNI
	} else if ev.TLSServerName != "" && host == "" {
		host = ev.TLSServerName
	}
	if host != "" && len(w.hosts) <= Thresholds.Hosts {
		if w.hosts == nil {
			w.hosts = map[string]struct{}{}
		}
		w.hosts[host] = struct{}{}
	}

	if ev.Kind == KindStream {
		p.Sessions++
		w.sessions++
		if ev.BytesReceived == 0 {
			w.emptySessions++
		}
		if w.sessions >= Thresholds.StreamFlood && once(p.fired, "connection_flood", minute) {
			findings = append(findings, Finding{Rule: "connection_flood", Category: CategoryAbuse, Severity: SeverityHigh, Title: "Connection flood"})
		}
		if w.emptySessions >= Thresholds.EmptySessions && once(p.fired, "port_probe", minute) {
			findings = append(findings, Finding{Rule: "port_probe", Category: CategoryProbe, Severity: SeverityMedium, Title: "Many connections without data (probing)"})
		}
	} else {
		p.Requests++
		w.requests++
		switch {
		case ev.Status == 404:
			w.notFound++
		case failedLogin(ev):
			w.authFailures++
		}
		if w.requests >= Thresholds.Flood && once(p.fired, "request_flood", minute) {
			findings = append(findings, Finding{Rule: "request_flood", Category: CategoryAbuse, Severity: SeverityHigh, Title: "Request flood"})
		}
		if w.notFound >= Thresholds.NotFound && float64(w.notFound) >= Thresholds.NotFoundRatio*float64(w.requests) && once(p.fired, "path_scan", minute) {
			findings = append(findings, Finding{Rule: "path_scan", Category: CategoryScanner, Severity: SeverityMedium, Title: "Path scanning (many 404s)"})
		}
		if w.authFailures >= Thresholds.AuthFailures && once(p.fired, "brute_force", minute) {
			findings = append(findings, Finding{Rule: "brute_force", Category: CategoryAbuse, Severity: SeverityHigh, Title: "Repeated authentication failures"})
		}
		if ev.Duration >= Thresholds.SlowRequest {
			findings = append(findings, Finding{Rule: "slow_request", Category: CategoryPerformance, Severity: SeverityInfo, Title: "Slow request"})
		}
		findings = append(findings, d.hostInsights(ev, minute)...)
	}
	if len(w.hosts) > Thresholds.Hosts && once(p.fired, "host_enumeration", minute) {
		findings = append(findings, Finding{Rule: "host_enumeration", Category: CategoryScanner, Severity: SeverityMedium, Title: "Many hosts from one client"})
	}
	if forwarded {
		seen := make(map[string]bool, len(findings))
		unique := findings[:0]
		for _, finding := range findings {
			if !seen[finding.Rule] {
				seen[finding.Rule] = true
				unique = append(unique, finding)
			}
		}
		findings = unique
	}
	if ev.Status >= 500 {
		p.Errors++
	}
	p.BytesSent += ev.BytesSent
	p.BytesReceived += receivedOf(ev)

	p.decay(now)
	clientFindings := 0
	worst := 0.0
	for _, f := range findings {
		if f.Category == CategoryAvailability || f.Category == CategoryPerformance {
			continue // about the server, not the client
		}
		clientFindings++
		worst = max(worst, scoreOf(f, ev))
		p.LastRules = appendRecent(p.LastRules, f.Rule)
	}
	// One request counts once, however many rules it matches, and a minute
	// adds a limited amount: the images of a page on another site could
	// otherwise get whoever opens it blocked at once.
	worst = min(worst, maxMinuteScore-w.points)
	w.points += worst
	p.Score += worst
	p.Findings += int64(clientFindings)
	return Result{Findings: findings, Score: p.Score}
}

// failedLogin reports whether an answer says that credentials were refused. A
// 401 to a request that brought none asks for them, as WebDAV and registry
// clients see it all the time. A 403 without an upstream is nginx itself, such
// as a deny list: counting it would keep a blocked client blocked for good.
func failedLogin(ev *Event) bool {
	switch ev.Status {
	case 401:
		return ev.AuthScheme != "" || ev.Method == "POST" || ev.Method == "PUT" || ev.Method == "PATCH"
	case 403:
		return !deniedByNginx(ev)
	}
	return false
}

// deniedByNginx reports whether nginx refused a request itself, as it does
// every request of a client that is blocked.
func deniedByNginx(ev *Event) bool { return ev.Status == 403 && ev.UpstreamAddr == "" }

// hostInsights notices hosts whose upstream fails.
func (d *Detector) hostInsights(ev *Event, minute int64) []Finding {
	if ev.Host == "" {
		return nil
	}
	h := d.hosts[ev.Host]
	if h == nil {
		if len(d.hosts) >= d.maxClients {
			clear(d.hosts)
		}
		h = &hostWindow{fired: map[string]int64{}}
		d.hosts[ev.Host] = h
	}
	if startsMinute(minute, h.minute) {
		h.minute, h.requests, h.serverErrors = minute, 0, 0
	}
	h.requests++
	if ev.Status >= 500 {
		h.serverErrors++
	}
	if h.serverErrors >= Thresholds.ServerErrors && float64(h.serverErrors) >= Thresholds.ServerErrorRatio*float64(h.requests) && once(h.fired, "server_errors", h.minute) {
		return []Finding{{Rule: "server_errors", Category: CategoryAvailability, Severity: SeverityMedium, Title: "Burst of server errors", Field: "host", Evidence: ev.Host}}
	}
	return nil
}

func appendRecent(rules []string, rule string) []string {
	for _, r := range rules {
		if r == rule {
			return rules
		}
	}
	rules = append(rules, rule)
	if len(rules) > 8 {
		rules = rules[len(rules)-8:]
	}
	return rules
}

// TopClients returns copies of the profiles with the highest current risk
// score, then the most recently seen.
func (d *Detector) TopClients(limit int, now time.Time) []ClientProfile {
	d.mu.Lock()
	out := make([]ClientProfile, 0, len(d.clients))
	for el := d.order.Front(); el != nil; el = el.Next() {
		p := el.Value.(*ClientProfile)
		p.decay(now)
		c := *p
		c.LastRules = append([]string(nil), p.LastRules...)
		c.fired, c.win = nil, window{}
		out = append(out, c)
	}
	d.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].LastSeen.After(out[j].LastSeen)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Client returns a copy of the profile of addr.
func (d *Detector) Client(addr string, now time.Time) (ClientProfile, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	el, ok := d.clients[addr]
	if !ok {
		return ClientProfile{}, false
	}
	p := el.Value.(*ClientProfile)
	p.decay(now)
	c := *p
	c.LastRules = append([]string(nil), p.LastRules...)
	c.fired, c.win = nil, window{}
	return c, true
}
