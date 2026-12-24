package inspect

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/stretchr/testify/assert"
)

func TestBatcherFiltersAndBounds(t *testing.T) {
	ev := func(host, client string, flagged bool) inspect.Live {
		l := inspect.Live{Event: &inspect.Event{Host: host, RemoteAddr: client}}
		if flagged {
			l.Findings = []inspect.Finding{{Rule: "sqli"}}
		}
		return l
	}

	b := batcher{filter: liveFilter{Host: "Example.com", Flagged: true}}
	b.add(ev("example.com", "203.0.113.1", true))
	b.add(ev("example.com", "203.0.113.1", false))
	b.add(ev("other.test", "203.0.113.1", true))
	b.add(inspect.Live{})
	msg, ok := b.take()
	assert.True(t, ok)
	assert.Len(t, msg.Events, 1)

	_, ok = b.take()
	assert.False(t, ok, "an empty batch is not sent")

	b = batcher{filter: liveFilter{Client: "203.0.113.9"}}
	for range liveBatch + 5 {
		b.add(ev("example.com", "203.0.113.9", false))
	}
	b.add(ev("example.com", "203.0.113.1", false))
	msg, ok = b.take()
	assert.True(t, ok)
	assert.Len(t, msg.Events, liveBatch)
	assert.Equal(t, 5, msg.Skipped)
}
