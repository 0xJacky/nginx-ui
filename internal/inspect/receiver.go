package inspect

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"time"
)

// receiveBuffer is the socket buffer asked for; it absorbs bursts while the
// pipeline is busy. The kernel may grant less.
const receiveBuffer = 4 << 20

// maxDatagram is the largest syslog message nginx sends over UDP.
const maxDatagram = 64 << 10

// ReceiverStats counts what the receiver saw since it started.
type ReceiverStats struct {
	Received  uint64 `json:"received"`
	Malformed uint64 `json:"malformed"`
	// Dropped are events there was no room for, in the queue of the pipeline
	// or, on Linux, in the buffer of the socket. Nginx is never slowed down:
	// when Nginx UI falls behind, events are dropped and counted here.
	Dropped uint64 `json:"dropped"`
}

// Receiver reads the syslog datagrams nginx sends and hands decoded events to
// a bounded queue.
type Receiver struct {
	conn    net.PacketConn
	events  chan *Event
	maxBody func() int
	// keep leaves the socket open when Run returns, for the next receiver.
	keep bool

	received  atomic.Uint64
	malformed atomic.Uint64
	dropped   atomic.Uint64
	// lost is what the socket had dropped before this receiver.
	lost uint64
}

// Listen opens the UDP socket. queue bounds the decoded events waiting for the
// pipeline; maxBody returns the current body limit.
func Listen(address string, queue int, maxBody func() int) (*Receiver, error) {
	conn, err := net.ListenPacket("udp", address)
	if err != nil {
		return nil, err
	}
	if udp, ok := conn.(*net.UDPConn); ok {
		_ = udp.SetReadBuffer(receiveBuffer)
	}
	return newReceiver(conn, queue, maxBody, false), nil
}

func newReceiver(conn net.PacketConn, queue int, maxBody func() int, keep bool) *Receiver {
	return &Receiver{conn: conn, events: make(chan *Event, queue), maxBody: maxBody, keep: keep, lost: socketDrops(conn)}
}

// Addr is the address the receiver listens on.
func (r *Receiver) Addr() net.Addr { return r.conn.LocalAddr() }

// Events delivers the decoded events. It is closed when Run returns.
func (r *Receiver) Events() <-chan *Event { return r.events }

// Stats returns the counters.
func (r *Receiver) Stats() ReceiverStats {
	return ReceiverStats{
		Received:  r.received.Load(),
		Malformed: r.malformed.Load(),
		Dropped:   r.dropped.Load() + r.lostNow(),
	}
}

// lostNow is what the socket dropped since this receiver started. The count
// of a closed socket is gone and reads as 0.
func (r *Receiver) lostNow() uint64 {
	if n := socketDrops(r.conn); n > r.lost {
		return n - r.lost
	}
	return 0
}

// Run reads until ctx ends or the socket fails.
func (r *Receiver) Run(ctx context.Context) error {
	defer close(r.events)
	if r.keep {
		// A socket kept from an earlier receiver had its deadline set to
		// stop that one; clear it before ctx can set it again.
		_ = r.conn.SetReadDeadline(time.Time{})
	} else {
		defer r.conn.Close()
	}
	stop := context.AfterFunc(ctx, func() { _ = r.conn.SetReadDeadline(time.Unix(1, 0)) })
	defer stop()

	buf := make([]byte, maxDatagram)
	for {
		n, _, err := r.conn.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				continue
			}
			return err
		}
		r.received.Add(1)
		ev, err := Decode(buf[:n], r.maxBody())
		if err != nil {
			r.malformed.Add(1)
			continue
		}
		select {
		case r.events <- ev:
		default:
			r.dropped.Add(1)
		}
	}
}
