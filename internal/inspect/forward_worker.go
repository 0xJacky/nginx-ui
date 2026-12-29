package inspect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/google/uuid"
	"github.com/uozi-tech/cosy/logger"
)

const forwardQueueBytes = 512 << 20

type forwardConfig struct {
	Owner   string `json:"owner"`
	Address string `json:"address"`
}

type forwardingWorker struct {
	config  forwardConfig
	queue   *forwardQueue
	dropped atomic.Uint64
}

var forwarding struct {
	sync.Mutex
	worker *forwardingWorker
}

func forwardConfigPath() string {
	return filepath.Join(filepath.Dir(settings.InspectSettings.GetDatabasePath()), "inspect-forward.json")
}

func forwardQueuePath() string {
	return filepath.Join(filepath.Dir(settings.InspectSettings.GetDatabasePath()), "inspect-forward.db")
}

func validateForwardConfig(cfg forwardConfig) error {
	if _, err := uuid.Parse(cfg.Owner); err != nil {
		return errors.New("inspect: invalid forwarding controller")
	}
	host, port, err := net.SplitHostPort(cfg.Address)
	ip := net.ParseIP(host)
	n, portErr := strconv.Atoi(port)
	if err != nil || ip == nil || !ip.IsLoopback() || portErr != nil || n < 1 || n > 65535 {
		return errors.New("inspect: forwarding requires a loopback address and a fixed port")
	}
	return nil
}

// ForwardingEnabled reports whether this node is dedicated to forwarding.
func ForwardingEnabled() bool {
	forwarding.Lock()
	defer forwarding.Unlock()
	if forwarding.worker != nil {
		return true
	}
	_, err := os.Stat(forwardConfigPath())
	return err == nil
}

func startForwardWorker(ctx context.Context, cfg forwardConfig, persist bool) error {
	if err := validateForwardConfig(cfg); err != nil {
		return err
	}
	forwarding.Lock()
	defer forwarding.Unlock()
	if forwarding.worker != nil {
		if forwarding.worker.config != cfg {
			return errors.New("inspect: this node already forwards to another controller or address")
		}
		return nil
	}
	if settings.InspectSettings.Enabled {
		return errors.New("inspect: disable local inspection before enabling cluster forwarding")
	}
	if persist {
		raw, err := os.ReadFile(forwardConfigPath())
		if err == nil {
			var existing forwardConfig
			if err := json.Unmarshal(raw, &existing); err != nil {
				return err
			}
			if existing != cfg {
				return errors.New("inspect: this node already forwards to another controller or address")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		} else {
			for _, dir := range []string{"sites-available", "streams-available"} {
				states, stateErr := States(dir)
				if stateErr != nil && !errors.Is(stateErr, os.ErrNotExist) {
					return stateErr
				}
				for _, state := range states {
					if state.Error != "" {
						return fmt.Errorf("inspect: cannot inspect %s: %s", state.Name, state.Error)
					}
					if state.Inspected != "none" {
						return errors.New("inspect: remove local inspection before enabling cluster forwarding")
					}
				}
			}
		}
	}
	receiver, err := Listen(cfg.Address, queueSize, settings.InspectSettings.GetMaxBodyBytes)
	if err != nil {
		return err
	}
	queue, err := openForwardQueue(forwardQueuePath(), forwardQueueBytes)
	if err != nil {
		_ = receiver.conn.Close()
		return err
	}
	if persist {
		raw, err := json.Marshal(cfg)
		if err == nil {
			err = os.MkdirAll(filepath.Dir(forwardConfigPath()), 0o750)
		}
		if err == nil {
			err = writeAside(forwardConfigPath(), raw)
		}
		if err != nil {
			_ = queue.close()
			_ = receiver.conn.Close()
			return err
		}
	}
	worker := &forwardingWorker{config: cfg, queue: queue}
	forwarding.worker = worker
	go worker.run(ctx, receiver)
	return nil
}

func (w *forwardingWorker) run(ctx context.Context, receiver *Receiver) {
	go func() {
		if err := receiver.Run(ctx); err != nil {
			logger.Error("inspect: forwarding receiver stopped:", err)
		}
	}()
	detector := NewDetector(0)
	var lastError time.Time
	for event := range receiver.Events() {
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		err := w.queue.enqueue(writeCtx, detector, event)
		cancel()
		if err != nil {
			dropped := w.dropped.Add(1)
			if time.Since(lastError) >= time.Minute {
				logger.Errorf("inspect: forwarding events dropped=%d: %v", dropped, err)
				lastError = time.Now()
			}
		}
	}
	forwarding.Lock()
	if forwarding.worker == w {
		forwarding.worker = nil
	}
	if err := w.queue.close(); err != nil {
		logger.Error("inspect: close forwarding queue:", err)
	}
	forwarding.Unlock()
	if ctx.Err() == nil {
		go retryForwardWorker(ctx)
	}
}

func startSavedForwardWorker(ctx context.Context) error {
	raw, err := os.ReadFile(forwardConfigPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var cfg forwardConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	return startForwardWorker(ctx, cfg, false)
}

// PrepareForwarding starts the durable receiver before installing the format.
func PrepareForwarding(owner, address, block string) error {
	if block != "http" && block != "stream" {
		return errors.New("inspect: invalid forwarding block")
	}
	lifecycle.Lock()
	ctx := lifecycle.root
	lifecycle.Unlock()
	if ctx == nil || ctx.Err() != nil {
		return errors.New("inspect: service is not ready")
	}
	if err := startForwardWorker(ctx, forwardConfig{Owner: owner, Address: address}, true); err != nil {
		return err
	}
	if err := ensureInheritedFile(block); err != nil {
		return fmt.Errorf("install forwarding access logs: %w", err)
	}
	if err := EnsureInstalled(block); err != nil {
		return fmt.Errorf("install forwarding format: %w", err)
	}
	return nil
}

// ForwardBatch lists records for the authenticated controller.
func ForwardBatch(ctx context.Context, owner string) (string, []forwardRow, error) {
	forwarding.Lock()
	defer forwarding.Unlock()
	w := forwarding.worker
	if w == nil {
		if _, err := os.Stat(forwardConfigPath()); err == nil {
			return "", nil, errors.New("inspect: forwarding receiver is not running")
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", nil, err
		}
		return "", nil, nil
	}
	if w.config.Owner != owner {
		return "", nil, errors.New("inspect: forwarding belongs to another controller")
	}
	rows, err := w.queue.pending(ctx, 100)
	return w.queue.id, rows, err
}

// AcknowledgeForwardBatch removes only records accepted by the controller.
func AcknowledgeForwardBatch(ctx context.Context, owner, queueID string, ids []int64) error {
	forwarding.Lock()
	defer forwarding.Unlock()
	w := forwarding.worker
	if w == nil || w.config.Owner != owner || w.queue.id != queueID {
		return errors.New("inspect: forwarding queue does not match the controller")
	}
	return w.queue.acknowledge(ctx, ids)
}
