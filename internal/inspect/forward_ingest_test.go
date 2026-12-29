package inspect

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestForwardIngestRetriesWithoutDoubleCounting(t *testing.T) {
	ctx := context.Background()
	q, err := openForwardQueue(filepath.Join(t.TempDir(), "forward.db"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer q.close()
	for range 2 {
		if err := q.enqueue(ctx, NewDetector(0), request(nil)); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := q.pending(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	store := openTestStore(t)
	ingestor := &forwardIngestor{store: store}
	if err := ingestor.ingest(ctx, 1, q.id, rows, 100); err != nil {
		t.Fatal(err)
	}
	// A controller restart after commit but before acknowledgement retries.
	ingestor = &forwardIngestor{store: store}
	if err := ingestor.ingest(ctx, 1, q.id, rows, 100); err != nil {
		t.Fatal(err)
	}
	overview, err := store.Overview(ctx, Filter{From: t0.Add(-time.Minute), To: t0.Add(time.Minute)}, t0.Add(time.Minute))
	if err != nil || overview.Requests != 2 {
		t.Fatalf("overview after retry: %+v, %v", overview, err)
	}
	if err := q.acknowledge(ctx, []int64{rows[0].ID, rows[1].ID}); err != nil {
		t.Fatal(err)
	}
	if err := q.enqueue(ctx, NewDetector(0), request(nil)); err != nil {
		t.Fatal(err)
	}
	rows, err = q.pending(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := ingestor.ingest(ctx, 1, q.id, rows, 100); err != nil {
		t.Fatal(err)
	}
	overview, err = store.Overview(ctx, Filter{From: t0.Add(-time.Minute), To: t0.Add(time.Minute)}, t0.Add(time.Minute))
	if err != nil || overview.Requests != 3 {
		t.Fatalf("overview after next batch: %+v, %v", overview, err)
	}
}

func TestForwardIngestRollsBackOnInvalidPayload(t *testing.T) {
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
	if err != nil {
		t.Fatal(err)
	}
	bad := append(append([]forwardRow(nil), rows...), forwardRow{ID: rows[0].ID + 1, Payload: []byte("{")})
	store := openTestStore(t)
	ingestor := &forwardIngestor{store: store}
	if err := ingestor.ingest(ctx, 1, q.id, bad, 100); err == nil {
		t.Fatal("invalid batch was accepted")
	}
	if err := ingestor.ingest(ctx, 1, q.id, rows, 100); err != nil {
		t.Fatal(err)
	}
	overview, err := store.Overview(ctx, Filter{From: t0.Add(-time.Minute), To: t0.Add(time.Minute)}, t0.Add(time.Minute))
	if err != nil || overview.Requests != 1 {
		t.Fatalf("overview after rollback: %+v, %v", overview, err)
	}
}

func TestForwardIngestRetriesAfterDatabaseFailure(t *testing.T) {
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
	if err != nil {
		t.Fatal(err)
	}
	store := openTestStore(t)
	if err := store.db.Exec("ALTER TABLE rollups RENAME TO rollups_away").Error; err != nil {
		t.Fatal(err)
	}
	ingestor := &forwardIngestor{store: store}
	if err := ingestor.ingest(ctx, 1, q.id, rows, 100); err == nil {
		t.Fatal("write to an unavailable rollup table succeeded")
	}
	var checkpointCount int64
	if err := store.db.Model(&forwardCheckpoint{}).Count(&checkpointCount).Error; err != nil || checkpointCount != 0 {
		t.Fatalf("checkpoint after failure: %d, %v", checkpointCount, err)
	}
	if err := store.db.Exec("ALTER TABLE rollups_away RENAME TO rollups").Error; err != nil {
		t.Fatal(err)
	}
	if err := ingestor.ingest(ctx, 1, q.id, rows, 100); err != nil {
		t.Fatal(err)
	}
	overview, err := store.Overview(ctx, Filter{From: t0.Add(-time.Minute), To: t0.Add(time.Minute)}, t0.Add(time.Minute))
	if err != nil || overview.Requests != 1 {
		t.Fatalf("overview after recovery: %+v, %v", overview, err)
	}
}
