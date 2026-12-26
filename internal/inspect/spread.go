package inspect

import (
	"math"
	"time"
)

// maxSpreadMinutes bounds how far back the bytes of one request are spread:
// a session that lasted longer counts its bytes over its last day, so one
// event never touches more than this many rollup rows.
const maxSpreadMinutes = 24 * 60

// spreadMinMs is the duration from which the bytes of a request are spread.
// Shorter requests count in the minute they ended, which is close enough.
const spreadMinMs = 1000

// receivedOf is what nginx received for an event: the request with its body
// for HTTP, the bytes from the client for a stream session.
func receivedOf(ev *Event) int64 {
	if ev.Kind == KindStream {
		return ev.BytesReceived
	}
	return ev.RequestLength
}

// spreadBytes shares the bytes of a request or session among the minutes it
// lasted. Nginx logs a request once it ends, so without this a download that
// ran for an hour would count all its bytes in its last minute. end is when
// it ended, d how long it took. add receives the start of each minute in
// Unix seconds with the share of that minute, in proportion to the time the
// request spent in it; the shares add up to sent and received exactly.
func spreadBytes(end time.Time, d time.Duration, sent, received int64, add func(minute, sent, received int64)) {
	endMs := end.UnixMilli()
	lastMinute := floorDiv(endMs, 60_000) * 60
	startMs := endMs - d.Milliseconds()
	if earliest := (lastMinute - (maxSpreadMinutes-1)*60) * 1000; startMs < earliest {
		startMs = earliest
	}
	if d.Milliseconds() < spreadMinMs || floorDiv(startMs, 60_000)*60 == lastMinute {
		add(lastMinute, sent, received)
		return
	}
	span := float64(endMs - startMs)
	var doneSent, doneReceived int64
	for minute := floorDiv(startMs, 60_000) * 60; minute <= lastMinute; minute += 60 {
		if minute == lastMinute {
			add(minute, sent-doneSent, received-doneReceived)
			return
		}
		// The share of the time up to the end of this minute, rounded once
		// on the running total so that no byte is lost or counted twice.
		elapsed := float64((minute+60)*1000-startMs) / span
		s := int64(math.Round(float64(sent)*elapsed)) - doneSent
		r := int64(math.Round(float64(received)*elapsed)) - doneReceived
		doneSent += s
		doneReceived += r
		add(minute, s, r)
	}
}

// floorDiv divides rounding down, also for times before 1970.
func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}
