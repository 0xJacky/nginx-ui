package clustersync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/basic_auth"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// passwordRetryDelays spaces the attempts to update a node. When they are used
// up, the node is tried again when it comes back online or a file changes.
var passwordRetryDelays = []time.Duration{
	30 * time.Second, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour,
}

// pendingPassword is a password file a node does not have in its current state.
// Every change creates a new one, so a push that read an earlier content cannot
// settle a later change.
type pendingPassword struct {
	// isReporting is set while the notification about the failure is not stored
	// yet, which takes until the database is free.
	isReporting bool
	isReported  bool
}

type passwordNode struct {
	// pushing holds one token while a push that carries password files runs.
	pushing  chan struct{}
	pending  map[string]*pendingPassword
	failures int
	timer    *time.Timer
}

// passwordQueue keeps the password files on the nodes up to date. A user who was
// removed can sign in on a node until the node has the new file, so a failed
// push is not dropped. Pushes to one node run one after the other, and each
// reads the files when its turn comes, so the newest content arrives last.
type passwordQueue struct {
	mu    sync.Mutex
	nodes map[uint64]*passwordNode
}

var passwordPushes = &passwordQueue{nodes: map[uint64]*passwordNode{}}

// InitPasswordFileRetry updates the nodes that missed a password file as soon as
// they are online again.
func InitPasswordFileRetry(ctx context.Context) {
	q := passwordPushes
	unsubscribe := event.Subscribe(func(e event.Event) {
		if e.Type != event.TypeNodeStatusChanged {
			return
		}
		data, _ := e.Data.(map[string]any)
		nodeID, _ := data["node_id"].(uint64)
		if online, _ := data["online"].(bool); online && q.restart(nodeID) {
			go q.retry(nodeID)
		}
	})
	context.AfterFunc(ctx, func() {
		unsubscribe()
		q.reset()
	})
}

// node returns the state of a node. The caller holds q.mu.
func (q *passwordQueue) node(id uint64) *passwordNode {
	n := q.nodes[id]
	if n == nil {
		n = &passwordNode{pushing: make(chan struct{}, 1), pending: map[string]*pendingPassword{}}
		q.nodes[id] = n
	}
	return n
}

// lock waits until no other push with password files runs on the node.
func (q *passwordQueue) lock(ctx context.Context, id uint64) (release func(), err error) {
	q.mu.Lock()
	pushing := q.node(id).pushing
	q.mu.Unlock()
	select {
	case pushing <- struct{}{}:
		return func() { <-pushing }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// push records that the nodes need the files and makes the first attempt.
func (q *passwordQueue) push(ctx context.Context, slugs []string, nodeIDs []uint64) error {
	if len(slugs) == 0 || len(nodeIDs) == 0 {
		return nil
	}
	q.mu.Lock()
	for _, id := range nodeIDs {
		n := q.node(id)
		for _, slug := range slugs {
			n.pending[slug] = &pendingPassword{}
		}
		n.failures = 0
		n.stopTimer()
	}
	q.mu.Unlock()

	failures := make([]error, len(nodeIDs))
	var wg sync.WaitGroup
	for i, id := range nodeIDs {
		wg.Go(func() { failures[i] = q.attempt(ctx, id) })
	}
	wg.Wait()
	return errors.Join(failures...)
}

func (n *passwordNode) stopTimer() {
	if n.timer != nil {
		n.timer.Stop()
		n.timer = nil
	}
}

// restart grants a node that misses files a new round of attempts.
func (q *passwordQueue) restart(id uint64) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := q.nodes[id]
	if n == nil || len(n.pending) == 0 {
		return false
	}
	n.failures = 0
	n.stopTimer()
	return true
}

func (q *passwordQueue) reset() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, n := range q.nodes {
		n.stopTimer()
		clear(n.pending)
	}
}

func (q *passwordQueue) retry(id uint64) {
	if err := q.attempt(context.Background(), id); err != nil {
		logger.Warnf("Updating the password files on node %d failed again: %v", id, err)
	}
}

// attempt sends a node every file it misses.
func (q *passwordQueue) attempt(ctx context.Context, id uint64) (err error) {
	release, err := q.lock(ctx, id)
	if err != nil {
		q.settle(id, "", q.pending(id, nil), err)
		return err
	}
	defer release()

	batch := q.pending(id, nil)
	if len(batch) == 0 {
		return nil
	}
	name := fmt.Sprintf("#%d", id)
	defer func() {
		if failure := recover(); failure != nil {
			buf := make([]byte, 1024)
			runtime.Stack(buf, false)
			logger.Errorf("%v\n%s", failure, buf)
			err = fmt.Errorf("pushing password files panicked: %v", failure)
			q.settle(id, name, batch, err)
		}
	}()

	nodes, err := resolveNodes([]uint64{id})
	if err == nil {
		if len(nodes) == 0 {
			// A disabled node is updated when it is back.
			return nil
		}
		name = nodes[0].name
		err = pushPasswordFiles(ctx, nodes[0], slices.Sorted(maps.Keys(batch)))
	}
	q.settle(id, name, batch, err)
	if err != nil {
		return fmt.Errorf("node %s: %w", name, err)
	}
	return nil
}

// pending returns the files a node misses. With slugs, only those among them.
func (q *passwordQueue) pending(id uint64, slugs []string) map[string]*pendingPassword {
	q.mu.Lock()
	defer q.mu.Unlock()
	batch := maps.Clone(q.node(id).pending)
	maps.DeleteFunc(batch, func(slug string, _ *pendingPassword) bool {
		return slugs != nil && !slices.Contains(slugs, slug)
	})
	return batch
}

// settle records the outcome of a push that carried batch. The first failure of
// a change is reported, and so is the push that succeeds after it. A failure
// whose notification could not be stored is reported again by the next one.
func (q *passwordQueue) settle(id uint64, name string, batch map[string]*pendingPassword, err error) {
	var reported []string
	q.mu.Lock()
	n := q.node(id)
	for slug, p := range batch {
		// A later change has its own push, which reports its own outcome.
		if n.pending[slug] != p {
			continue
		}
		if err == nil {
			delete(n.pending, slug)
			if p.isReporting || p.isReported {
				reported = append(reported, slug)
			}
		} else if !p.isReporting && !p.isReported {
			p.isReporting = true
			reported = append(reported, slug)
		}
	}
	switch {
	case len(n.pending) == 0:
		n.failures = 0
		n.stopTimer()
	case err != nil && n.failures < len(passwordRetryDelays):
		n.stopTimer()
		n.timer = time.AfterFunc(passwordRetryDelays[n.failures], func() { q.retry(id) })
		n.failures++
	}
	q.mu.Unlock()

	slices.Sort(reported)
	for _, slug := range reported {
		if err == nil {
			notification.Success("Sync Password File Success", "Password file %{file} is up to date on %{node} again", map[string]any{
				"file": basic_auth.DirectivePath(slug),
				"node": name,
			})
			continue
		}
		p := batch[slug]
		notification.ErrorWithResult("Sync Password File Error", "Password file %{file} could not be updated on %{node}. Removed users and old passwords may still work there until a retry succeeds: %{error}", map[string]any{
			"file":  basic_auth.DirectivePath(slug),
			"node":  name,
			"error": err.Error(),
		}, func(isStored bool) {
			q.mu.Lock()
			defer q.mu.Unlock()
			p.isReporting, p.isReported = false, isStored
		})
	}
}

// pushPasswordFiles brings files on a node to their current state. The caller
// holds the lock of the node.
func pushPasswordFiles(ctx context.Context, node nodeRef, slugs []string) error {
	contents, err := basic_auth.ReadFiles(slugs)
	failures := []error{err}
	if err == nil {
		for _, slug := range slugs {
			if _, ok := contents[basic_auth.DirectivePath(slug)]; ok {
				continue
			}
			// The node may still have a copy with users who were removed.
			deleted, err := basic_auth.IsDeleted(slug)
			if deleted {
				err = deletePasswordFile(ctx, node, slug)
			} else if err == nil {
				err = cosy.WrapErrorWithParams(basic_auth.ErrReadFile, basic_auth.DirectivePath(slug)+" is missing")
			}
			failures = append(failures, err)
		}
	}
	if len(contents) > 0 {
		_, err = pushConfigBatch(ctx, node, passwordConfigFiles(contents), true)
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

func deletePasswordFile(ctx context.Context, node nodeRef, slug string) error {
	file := basic_auth.DirectivePath(slug)
	body, _, err := node.postForBody(ctx, "/api/config_delete", map[string]any{
		"base_path": path.Dir(file),
		"name":      path.Base(file),
	})
	// A node without the file is in the desired state.
	var answer cosy.Error
	missing, _ := errors.AsType[*cosy.Error](config.ErrFileNotFound)
	if err != nil && json.Unmarshal(body, &answer) == nil && answer.Scope == missing.Scope && answer.Code == missing.Code {
		return nil
	}
	return err
}

// passwordFileSlugs returns the managed password files among files.
func passwordFileSlugs(files []ConfigFile) []string {
	var slugs []string
	for _, file := range files {
		if slug, ok := basic_auth.SlugFromPath(file.RelativePath()); ok {
			slugs = append(slugs, slug)
		}
	}
	return slugs
}

// pushBatchWithPasswordFiles pushes a batch that was collected earlier. The
// password files in it are read again once no other push of them runs, since
// their users may have changed in the meantime.
func pushBatchWithPasswordFiles(ctx context.Context, node nodeRef, files []ConfigFile, slugs []string, overwrite bool) (outcome, error) {
	release, err := passwordPushes.lock(ctx, node.id)
	if err != nil {
		return outcome{}, err
	}
	defer release()

	batch := passwordPushes.pending(node.id, slugs)
	contents, readErr := basic_auth.ReadFiles(slugs)
	current := make([]ConfigFile, 0, len(files))
	for _, file := range files {
		if slug, ok := basic_auth.SlugFromPath(file.RelativePath()); ok {
			content, exists := contents[basic_auth.DirectivePath(slug)]
			if !exists {
				// A copy the node may have is not settled by this push.
				delete(batch, slug)
				continue
			}
			file.Content = content
		}
		current = append(current, file)
	}
	if len(current) == 0 {
		return outcome{}, readErr
	}
	pushed, err := pushConfigBatch(ctx, node, current, overwrite)
	if err = errors.Join(readErr, err); err == nil && overwrite {
		passwordPushes.settle(node.id, node.name, batch, nil)
	}
	return pushed, err
}
