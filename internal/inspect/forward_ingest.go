package inspect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// forwardCheckpoint is committed together with the corresponding rollups and
// events. A retried batch after a lost acknowledgement is therefore harmless.
type forwardCheckpoint struct {
	SourceID uint64 `gorm:"primaryKey;autoIncrement:false"`
	QueueID  string `gorm:"primaryKey"`
	LastID   int64  `gorm:"not null"`
}

func (forwardCheckpoint) TableName() string { return "forward_checkpoints" }

type forwardIngestor struct {
	mu        sync.Mutex
	store     *Store
	countries *countryCache
	sampled   samplers
	hosts     hostLimiter
	ready     bool
	onCommit  func([]Record)
}

func (i *forwardIngestor) ingest(ctx context.Context, sourceID uint64, queueID string, rows []forwardRow, perSecond int) error {
	if _, err := uuid.Parse(queueID); err != nil {
		return fmt.Errorf("inspect: invalid forwarding queue identity: %w", err)
	}
	if i.store == nil || sourceID == 0 || perSecond < 1 || len(rows) == 0 || len(rows) > 500 {
		return errors.New("inspect: invalid forwarding batch")
	}
	var previous int64
	for _, row := range rows {
		if row.ID <= previous || len(row.Payload) == 0 || len(row.Payload) > 1<<20 {
			return errors.New("inspect: invalid forwarding record")
		}
		previous = row.ID
	}

	i.mu.Lock()
	defer i.mu.Unlock()
	if !i.ready {
		if err := i.store.db.WithContext(ctx).AutoMigrate(&forwardCheckpoint{}); err != nil {
			return err
		}
		i.ready = true
	}
	sampled := i.sampled
	hosts := i.hosts
	hosts.seen = maps.Clone(hosts.seen)
	hosts.count = maps.Clone(hosts.count)
	var accepted []Record
	err := i.store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var checkpoint forwardCheckpoint
		err := tx.Where("source_id = ? AND queue_id = ?", sourceID, queueID).First(&checkpoint).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			checkpoint.SourceID, checkpoint.QueueID = sourceID, queueID
		}
		var batch Batch
		for _, row := range rows {
			if row.ID <= checkpoint.LastID {
				continue
			}
			var forwarded forwardEvent
			if err := json.Unmarshal(row.Payload, &forwarded); err != nil {
				return fmt.Errorf("inspect: invalid forwarding payload: %w", err)
			}
			event := &forwarded.Event
			if event.Time.IsZero() || event.Kind != KindHTTP && event.Kind != KindStream {
				return errors.New("inspect: invalid forwarded event")
			}
			notAhead(event, time.Now())
			if i.countries != nil {
				event.Country = i.countries.Country(event.RemoteAddr)
			}
			Redact(event)
			store, why := storePolicy(event, forwarded.Result, &sampled, perSecond)
			record := Record{
				Event: event, Result: forwarded.Result, Store: store,
				StoredBy: why, RollupHost: hosts.rollupHost(event),
			}
			batch.Add(record)
			accepted = append(accepted, record)
			checkpoint.LastID = row.ID
		}
		if batch.Len() == 0 {
			return nil
		}
		if err := i.store.writeBatch(tx, &batch); err != nil {
			return err
		}
		return tx.Save(&checkpoint).Error
	})
	if err != nil {
		return err
	}
	i.sampled, i.hosts = sampled, hosts
	if i.onCommit != nil && len(accepted) > 0 {
		i.onCommit(accepted)
	}
	return nil
}
