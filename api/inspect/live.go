package inspect

import (
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/internal/kernel"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/uozi-tech/cosy/logger"
)

const (
	// liveInterval is how often a batch is sent. A dashboard cannot show
	// more, and one message per interval keeps a busy server from flooding
	// the browser.
	liveInterval = 250 * time.Millisecond
	// liveBatch bounds the events of one message. The rest are counted.
	liveBatch = 200
)

// liveFilter selects the live events a viewer wants.
type liveFilter struct {
	Host   string `form:"host"`
	Client string `form:"client"`
	// Flagged keeps only events with a finding.
	Flagged bool `form:"flagged"`
}

func (f liveFilter) match(l inspect.Live) bool {
	if l.Event == nil {
		return false
	}
	if f.Flagged && len(l.Findings) == 0 {
		return false
	}
	if f.Host != "" && !strings.EqualFold(f.Host, l.Event.Host) && !strings.EqualFold(f.Host, l.Event.ServerName) {
		return false
	}
	if f.Client != "" && f.Client != l.Event.RemoteAddr {
		return false
	}
	return true
}

// liveMessage is one batch of live events.
type liveMessage struct {
	Events []inspect.Live `json:"events"`
	// Skipped counts the events that matched but did not fit the batch.
	Skipped int `json:"skipped"`
}

// batcher gathers matching events between two sends.
type batcher struct {
	filter  liveFilter
	events  []inspect.Live
	skipped int
}

func (b *batcher) add(l inspect.Live) {
	if !b.filter.match(l) {
		return
	}
	if len(b.events) >= liveBatch {
		b.skipped++
		return
	}
	b.events = append(b.events, l)
}

// take returns the batch and starts a new one; ok is false when there is
// nothing to send.
func (b *batcher) take() (liveMessage, bool) {
	if len(b.events) == 0 && b.skipped == 0 {
		return liveMessage{}, false
	}
	msg := liveMessage{Events: b.events, Skipped: b.skipped}
	b.events, b.skipped = nil, 0
	return msg, true
}

// Live streams the events as they are inspected, in batches.
func Live(c *gin.Context) {
	var filter liveFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		queryError(c, ErrBadFilter)
		return
	}
	svc := service(c)
	if svc == nil {
		return
	}
	upgrader := websocket.Upgrader{CheckOrigin: middleware.CheckWebSocketOrigin}
	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		logger.Error(err)
		return
	}
	defer ws.Close()
	keepalive := helper.StartWebSocketKeepaliveReader(ws)
	defer keepalive.Stop()

	events, cancel := svc.Subscribe()
	defer cancel()
	ticker := time.NewTicker(liveInterval)
	defer ticker.Stop()

	b := batcher{filter: filter}
	for {
		select {
		case <-kernel.Context.Done():
			return
		case <-keepalive.Done():
			return
		case l, ok := <-events:
			if !ok {
				return
			}
			b.add(l)
		case <-ticker.C:
			msg, ok := b.take()
			if !ok {
				continue
			}
			_ = ws.SetWriteDeadline(time.Now().Add(helper.WebSocketWriteWait))
			if err := ws.WriteJSON(msg); err != nil {
				return
			}
		}
	}
}

// InitWebSocketRouter registers the live view.
func InitWebSocketRouter(r *gin.RouterGroup) {
	r.GET("inspect/live", Live)
}
