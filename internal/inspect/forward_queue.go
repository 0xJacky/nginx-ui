package inspect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var errForwardQueueFull = errors.New("inspect: forwarding queue is full")

// forwardQueue stores redacted events until the controller acknowledges them.
// maxBytes limits the total payload size, not SQLite's file or WAL size.
type forwardQueue struct {
	db       *gorm.DB
	id       string
	maxBytes int64
}

type forwardEvent struct {
	Event  Event  `json:"event"`
	Result Result `json:"result"`
}

type forwardRow struct {
	ID      int64  `gorm:"primaryKey;autoIncrement" json:"id"`
	Payload []byte `gorm:"not null" json:"payload"`
}

func (forwardRow) TableName() string { return "forward_queue" }

type forwardMeta struct {
	Key   string `gorm:"primaryKey"`
	Value string `gorm:"not null"`
}

func (forwardMeta) TableName() string { return "forward_meta" }

type forwardCounter struct {
	ID   int   `gorm:"primaryKey;autoIncrement:false"`
	Used int64 `gorm:"not null"`
}

func (forwardCounter) TableName() string { return "forward_counter" }

func openForwardQueue(path string, maxBytes int64) (*forwardQueue, error) {
	if maxBytes <= 0 {
		return nil, errors.New("inspect: forwarding queue capacity must be positive")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}

	db, sqlDB, err := openPool(path + "?_journal_mode=WAL&_busy_timeout=5000&_synchronous=FULL")
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	ok := false
	defer func() {
		if !ok {
			_ = sqlDB.Close()
		}
	}()
	if err := db.AutoMigrate(&forwardRow{}, &forwardMeta{}, &forwardCounter{}); err != nil {
		return nil, err
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return nil, err
	}
	if err := db.Exec("INSERT OR IGNORE INTO forward_meta (key, value) VALUES (?, ?)", "id", id.String()).Error; err != nil {
		return nil, err
	}
	var meta forwardMeta
	if err := db.Where("key = ?", "id").First(&meta).Error; err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(meta.Value); err != nil {
		return nil, fmt.Errorf("inspect: invalid forwarding queue identity: %w", err)
	}
	if err := db.Exec("INSERT OR IGNORE INTO forward_counter (id, used) VALUES (1, (SELECT COALESCE(SUM(length(payload)), 0) FROM forward_queue))").Error; err != nil {
		return nil, err
	}
	ok = true
	return &forwardQueue{db: db, id: meta.Value, maxBytes: maxBytes}, nil
}

func (q *forwardQueue) close() error {
	db, err := q.db.DB()
	if err != nil {
		return err
	}
	return db.Close()
}

// enqueue detects on the original event, then redacts a copy before writing.
func (q *forwardQueue) enqueue(ctx context.Context, detector *Detector, event *Event) error {
	if detector == nil || event == nil {
		return errors.New("inspect: detector and event are required")
	}
	result := detector.Inspect(event)
	copy := *event
	copy.RequestHeaders = maps.Clone(event.RequestHeaders)
	copy.ResponseHeaders = maps.Clone(event.ResponseHeaders)
	Redact(&copy)
	payload, err := json.Marshal(forwardEvent{Event: copy, Result: result})
	if err != nil {
		return err
	}
	size := int64(len(payload))
	if size > q.maxBytes {
		return errForwardQueueFull
	}
	return q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updated := tx.Exec("UPDATE forward_counter SET used = used + ? WHERE id = 1 AND used >= 0 AND used <= ?", size, q.maxBytes-size)
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return errForwardQueueFull
		}
		return tx.Create(&forwardRow{Payload: payload}).Error
	})
}

// pending returns the oldest records without removing them.
func (q *forwardQueue) pending(ctx context.Context, limit int) ([]forwardRow, error) {
	if limit < 1 || limit > 500 {
		return nil, errors.New("inspect: invalid forwarding batch size")
	}
	var rows []forwardRow
	if err := q.db.WithContext(ctx).Order("id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// acknowledge removes only the records explicitly accepted by the controller.
func (q *forwardQueue) acknowledge(ctx context.Context, ids []int64) error {
	if len(ids) == 0 || len(ids) > 500 {
		return errors.New("inspect: invalid forwarding acknowledgement")
	}
	for _, id := range ids {
		if id <= 0 {
			return errors.New("inspect: invalid forwarding record ID")
		}
	}
	return q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var removed int64
		if err := tx.Model(&forwardRow{}).Where("id IN ?", ids).
			Select("COALESCE(SUM(length(payload)), 0)").Scan(&removed).Error; err != nil {
			return err
		}
		if err := tx.Where("id IN ?", ids).Delete(&forwardRow{}).Error; err != nil {
			return err
		}
		updated := tx.Exec("UPDATE forward_counter SET used = used - ? WHERE id = 1 AND used >= ?", removed, removed)
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return errors.New("inspect: invalid forwarding queue size")
		}
		return nil
	})
}
