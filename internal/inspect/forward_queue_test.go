package inspect

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForwardQueuePersistsRedactedEventsUntilAcknowledged(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "forward.db")
	q, err := openForwardQueue(path, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	event := request(func(e *Event) {
		e.Query = "token=secret+union+select+password+from+users"
		e.RequestHeaders = map[string]string{"cookie": "session=secret"}
	})
	if err := q.enqueue(ctx, NewDetector(0), event); err != nil {
		t.Fatal(err)
	}
	if event.Query != "token=secret+union+select+password+from+users" {
		t.Fatal("enqueue changed the original event")
	}
	id := q.id
	rows, err := q.pending(ctx, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("pending: %v, %v", rows, err)
	}
	if strings.Contains(string(rows[0].Payload), "secret") {
		t.Fatalf("queue contains a credential: %s", rows[0].Payload)
	}
	var saved forwardEvent
	if err := json.Unmarshal(rows[0].Payload, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Result.Findings) == 0 {
		t.Fatal("detection must run before redaction")
	}
	if err := q.close(); err != nil {
		t.Fatal(err)
	}
	q, err = openForwardQueue(path, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.close()
	if q.id != id {
		t.Fatal("queue identity changed after reopening")
	}
	rows, err = q.pending(ctx, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("after reopening: %v, %v", rows, err)
	}
	if err := q.acknowledge(ctx, []int64{rows[0].ID}); err != nil {
		t.Fatal(err)
	}
	rows, err = q.pending(ctx, 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("after acknowledgement: %v, %v", rows, err)
	}
	if err := q.enqueue(ctx, NewDetector(0), event); err != nil {
		t.Fatal(err)
	}
	rows, err = q.pending(ctx, 10)
	if err != nil || len(rows) != 1 || rows[0].ID <= 1 {
		t.Fatalf("IDs must not be reused: %v, %v", rows, err)
	}
}

func TestForwardQueueRefusesOverCapacityWithoutDroppingPendingEvents(t *testing.T) {
	ctx := context.Background()
	q, err := openForwardQueue(filepath.Join(t.TempDir(), "forward.db"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.close()
	if err := q.enqueue(ctx, NewDetector(0), request(nil)); err != nil {
		t.Fatal(err)
	}
	rows, err := q.pending(ctx, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("pending: %v, %v", rows, err)
	}
	q.maxBytes = int64(len(rows[0].Payload))
	if err := q.enqueue(ctx, NewDetector(0), request(nil)); !errors.Is(err, errForwardQueueFull) {
		t.Fatalf("enqueue: %v", err)
	}
	pending, err := q.pending(ctx, 10)
	if err != nil || len(pending) != 1 || pending[0].ID != rows[0].ID {
		t.Fatalf("pending after full: %v, %v", pending, err)
	}
	if err := q.acknowledge(ctx, []int64{rows[0].ID, rows[0].ID}); err != nil {
		t.Fatal(err)
	}
	if err := q.enqueue(ctx, NewDetector(0), request(nil)); err != nil {
		t.Fatalf("enqueue after acknowledgement: %v", err)
	}
	pending, err = q.pending(ctx, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending after enqueue: %v, %v", pending, err)
	}
	if err := q.acknowledge(ctx, []int64{rows[0].ID}); err != nil {
		t.Fatal(err)
	}
	pending, err = q.pending(ctx, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending: %v, %v", pending, err)
	}
}

func TestForwardQueueCreatesPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "forward.db")
	q, err := openForwardQueue(path, 1024)
	if err != nil {
		t.Fatal(err)
	}
	defer q.close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 && os.PathSeparator != '\\' {
		t.Fatalf("queue permissions: %v", info.Mode().Perm())
	}
}
