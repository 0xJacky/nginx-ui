package inspect

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/go-resty/resty/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestForwardingSurvivesWorkerRestartAndLostAcknowledgement(t *testing.T) {
	previous := *settings.InspectSettings
	t.Cleanup(func() { *settings.InspectSettings = previous })
	settings.InspectSettings.Enabled = false
	settings.InspectSettings.DatabasePath = filepath.Join(t.TempDir(), "inspect.db")
	socket, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	address := socket.LocalAddr().String()
	require.NoError(t, socket.Close())
	cfg := forwardConfig{Owner: uuid.NewString(), Address: address}
	start := func() context.CancelFunc {
		ctx, cancel := context.WithCancel(context.Background())
		require.NoError(t, startForwardWorker(ctx, cfg, false))
		return cancel
	}
	stop := func(cancel context.CancelFunc) {
		cancel()
		require.Eventually(t, func() bool {
			forwarding.Lock()
			defer forwarding.Unlock()
			return forwarding.worker == nil
		}, 5*time.Second, 10*time.Millisecond)
	}
	cancel := start()
	conn, err := net.Dial("udp", address)
	require.NoError(t, err)
	_, err = conn.Write(datagram(t, httpLine()))
	require.NoError(t, err)
	require.NoError(t, conn.Close())
	require.Eventually(t, func() bool {
		_, rows, err := ForwardBatch(context.Background(), cfg.Owner)
		return err == nil && len(rows) == 1
	}, 5*time.Second, 10*time.Millisecond)
	stop(cancel)

	cancel = start()
	defer stop(cancel)
	queueID, rows, err := ForwardBatch(context.Background(), cfg.Owner)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotContains(t, string(rows[0].Payload), "hunter2")
	_, _, err = ForwardBatch(context.Background(), uuid.NewString())
	require.Error(t, err)

	var ackCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/node/inspect/queue":
			id, rows, err := ForwardBatch(r.Context(), cfg.Owner)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(forwardResponse{QueueID: id, Rows: rows})
		case "/api/node/inspect/ack":
			if ackCalls.Add(1) == 1 {
				http.Error(w, "temporary failure", http.StatusServiceUnavailable)
				return
			}
			var body struct {
				QueueID string  `json:"queue_id"`
				IDs     []int64 `json:"ids"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if err := AcknowledgeForwardBatch(r.Context(), cfg.Owner, body.QueueID, body.IDs); err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	client := resty.New().SetBaseURL(server.URL)
	store := openTestStore(t)
	ingestor := &forwardIngestor{store: store}
	var published atomic.Int32
	ingestor.onCommit = func(records []Record) { published.Add(int32(len(records))) }
	_, err = pollForwardBatch(context.Background(), client, 1, ingestor, 100)
	require.Error(t, err)
	_, rows, err = ForwardBatch(context.Background(), cfg.Owner)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	_, err = pollForwardBatch(context.Background(), client, 1, ingestor, 100)
	require.NoError(t, err)
	require.EqualValues(t, 1, published.Load())
	_, rows, err = ForwardBatch(context.Background(), cfg.Owner)
	require.NoError(t, err)
	require.Empty(t, rows)

	var count int64
	require.NoError(t, store.db.Model(&RollupRow{}).Select("COALESCE(SUM(requests), 0)").Scan(&count).Error)
	require.EqualValues(t, 1, count)
	var checkpoint forwardCheckpoint
	require.NoError(t, store.db.Where("queue_id = ?", queueID).First(&checkpoint).Error)
	require.EqualValues(t, 1, checkpoint.LastID)
}
