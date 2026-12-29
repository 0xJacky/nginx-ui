package inspect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/go-resty/resty/v2"
	"github.com/uozi-tech/cosy/logger"
)

const forwardPollInterval = 10 * time.Second

type forwardResponse struct {
	QueueID string       `json:"queue_id"`
	Rows    []forwardRow `json:"rows"`
}

func (s *Service) pollForwarding(ctx context.Context) {
	ingestor := &forwardIngestor{store: s.Store, countries: s.countries, onCommit: s.publishForwarded}
	poll := func() {
		db := model.UseDB()
		if db == nil {
			return
		}
		var nodes []model.Node
		if err := db.WithContext(ctx).Where("enabled = ?", true).Find(&nodes).Error; err != nil {
			logger.Error("inspect: list forwarding nodes:", err)
			return
		}
		limit := make(chan struct{}, 8)
		var wg sync.WaitGroup
		for i := range nodes {
			node := nodes[i]
			select {
			case <-ctx.Done():
				wg.Wait()
				return
			case limit <- struct{}{}:
			}
			wg.Go(func() {
				defer func() { <-limit }()
				if err := pollForwardNode(ctx, &node, ingestor, s.cfg.GetMaxEventsPerSecond()); err != nil && ctx.Err() == nil {
					logger.Errorf("inspect: forwarding from %s: %v", node.Name, err)
				}
			})
		}
		wg.Wait()
	}
	poll()
	ticker := time.NewTicker(forwardPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			poll()
		}
	}
}

func (s *Service) publishForwarded(records []Record) {
	now := time.Now()
	for _, record := range records {
		if now.Sub(record.Event.Time) > maxLate*time.Minute {
			continue
		}
		result := s.Detector.inspectForwarded(record.Event, record.Result.Findings)
		if clientProven(record.Event) && now.Sub(record.Event.Time) <= time.Minute {
			s.blocker.consider(s.cfg, record.Event.RemoteAddr, result, now)
		}
		s.publish(Live{Event: record.Event, Findings: result.Findings, Score: result.Score, Stored: record.Store})
	}
}

func pollForwardNode(ctx context.Context, node *model.Node, ingestor *forwardIngestor, perSecond int) error {
	client := nodeauth.NewRestyClient(node).SetBaseURL(node.URL).SetTimeout(15 * time.Second)
	for range 1000 {
		more, err := pollForwardBatch(ctx, client, node.ID, ingestor, perSecond)
		if err != nil || !more {
			return err
		}
	}
	return nil
}

func pollForwardBatch(ctx context.Context, client *resty.Client, sourceID uint64, ingestor *forwardIngestor, perSecond int) (bool, error) {
	var batch forwardResponse
	resp, err := client.R().SetContext(ctx).SetResult(&batch).Get("/api/node/inspect/queue")
	if err != nil {
		return false, err
	}
	if resp.StatusCode() == http.StatusNoContent || resp.StatusCode() == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode() != http.StatusOK {
		return false, fmt.Errorf("queue HTTP %d: %s", resp.StatusCode(), resp.String())
	}
	if len(batch.Rows) == 0 {
		return false, nil
	}
	if len(batch.Rows) > 100 {
		return false, errors.New("inspect: forwarding batch exceeds the limit")
	}
	if err := ingestor.ingest(ctx, sourceID, batch.QueueID, batch.Rows, perSecond); err != nil {
		return false, err
	}
	ids := make([]int64, len(batch.Rows))
	for i, row := range batch.Rows {
		ids[i] = row.ID
	}
	resp, err = client.R().SetContext(ctx).SetBody(map[string]any{
		"queue_id": batch.QueueID, "ids": ids,
	}).Post("/api/node/inspect/ack")
	if err != nil {
		return false, err
	}
	if resp.StatusCode() != http.StatusNoContent {
		return false, fmt.Errorf("acknowledgement HTTP %d: %s", resp.StatusCode(), resp.String())
	}
	return len(batch.Rows) == 100, nil
}
