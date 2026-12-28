package inspect

// OtherHost is the host the rollups count a request under once the hosts of
// its minute are over maxRollupHosts.
const OtherHost = "(other)"

// maxRollupHosts bounds the hosts one minute keeps rollups for, per kind.
// The rollups are keyed by $host, which the client sends: random Host headers
// on a catch-all server would otherwise add a row for every request. The
// size budget bounds the database either way; the limit keeps such traffic
// from pushing out the history of the real sites.
const maxRollupHosts = 500

type hostKey struct {
	kind Kind
	host string
}

// hostLimiter tracks the hosts of the current minute.
type hostLimiter struct {
	minute int64
	seen   map[hostKey]struct{}
	count  map[Kind]int
}

// rollupHost returns the host to count an event under in the rollups:
// OtherHost when the event brings a new host to a minute that is full, else
// an empty string for its own.
func (l *hostLimiter) rollupHost(ev *Event) string {
	if minute := ev.Time.Unix() / 60 * 60; startsMinute(minute/60, l.minute/60) || l.seen == nil {
		l.minute, l.seen, l.count = minute, map[hostKey]struct{}{}, map[Kind]int{}
	}
	key := hostKey{ev.Kind, hostOf(ev)}
	if _, ok := l.seen[key]; ok {
		return ""
	}
	if l.count[ev.Kind] >= maxRollupHosts {
		return OtherHost
	}
	l.seen[key] = struct{}{}
	l.count[ev.Kind]++
	return ""
}
