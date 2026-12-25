package certreplace

import (
	"bytes"
	"context"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/event"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

// Selection names the certificates to replace in one site or stream.
type Selection struct {
	Kind site.CertificateUsageKind `json:"kind" binding:"required"`
	Name string                    `json:"name" binding:"required,notrim"`
	// Revision is the one the preview returned for the target.
	Revision string `json:"revision" binding:"required"`
	// Pairs are the ids of the pairs to replace.
	Pairs []int `json:"pairs" binding:"required"`
}

// Request is one batch.
type Request struct {
	Targets []Selection `json:"targets" binding:"required,dive"`
	// AcceptUncoveredNames confirms replacing a certificate in a server block
	// with a name the new one is not valid for.
	AcceptUncoveredNames bool `json:"accept_uncovered_names"`
}

// Replaced is a site or stream the batch changed.
type Replaced struct {
	Kind  site.CertificateUsageKind `json:"kind"`
	Name  string                    `json:"name"`
	Pairs int                       `json:"pairs"`
	// ApplyState says whether the Nginx of this node runs the change.
	ApplyState config.ApplyState `json:"apply_state"`
	SyncNodes  int               `json:"sync_nodes"`
}

// Result is the outcome of a batch that was applied.
type Result struct {
	Targets []Replaced `json:"targets"`
}

// change is a file the batch rewrites.
type change struct {
	*inspection
	rewritten string
	count     int
	mode      os.FileMode
}

// Replace points the selected pairs at the certificate id: all of them, or none
// when anything fails. The apply lock is held from reading the files to the
// reload, so a concurrent save or batch comes before or after this one as a
// whole.
func Replace(ctx context.Context, id uint64, request Request) (*Result, error) {
	if len(request.Targets) == 0 {
		return nil, ErrNothingChosen
	}

	release := config.LockApply()
	defer release()

	changes, err := plan(id, request)
	if err != nil {
		return nil, err
	}
	if err = apply(changes); err != nil {
		return nil, err
	}

	result := &Result{Targets: make([]Replaced, 0, len(changes))}
	for _, c := range changes {
		state := config.ApplyStateNotEnabled
		if c.Loaded {
			state = config.ApplyStateApplied
		}
		result.Targets = append(result.Targets, Replaced{
			Kind: c.Kind, Name: c.Name, Pairs: c.count, ApplyState: state, SyncNodes: c.SyncNodes,
		})
		if c.Kind == site.CertificateUsageSite {
			event.PublishSiteSaved(c.Name)
		}
	}
	logger.Infof("Replaced certificates in %d sites and streams: certificate=%d", len(changes), id)
	startSync(ctx, changes)
	return result, nil
}

// plan checks the whole batch against the files as they are now and prepares
// the new content of each. It writes nothing.
func plan(id uint64, request Request) ([]*change, error) {
	certificate, err := loadCertificate(id)
	if err != nil {
		return nil, err
	}
	inspector, err := newInspector(certificate)
	if err != nil {
		return nil, err
	}

	changes := make([]*change, 0, len(request.Targets))
	files := make(map[string]bool, len(request.Targets))
	var stale []string
	for _, selection := range request.Targets {
		if len(selection.Pairs) == 0 {
			return nil, ErrNothingChosen
		}
		path, _, err := resolveTarget(selection.Kind, selection.Name)
		if err != nil {
			return nil, cosy.WrapErrorWithParams(ErrInvalidTarget, selection.Name)
		}
		target, err := inspector.inspect(selection.Kind, selection.Name)
		if err != nil || target.Revision != selection.Revision {
			stale = append(stale, selection.Name)
			continue
		}
		// Two names can link to one file, and the second would undo the first.
		file, err := nginx.EvalSymlinks(path)
		if err != nil || files[file] {
			return nil, cosy.WrapErrorWithParams(ErrInvalidTarget, selection.Name)
		}
		files[file] = true
		changes = append(changes, &change{inspection: target})
	}
	if len(stale) > 0 {
		return nil, cosy.WrapErrorWithParams(ErrTargetsChanged, strings.Join(stale, ", "))
	}

	var uncovered []string
	for index, c := range changes {
		names, err := c.prepare(request.Targets[index].Pairs, certificate)
		if err != nil {
			return nil, err
		}
		uncovered = append(uncovered, names...)
	}
	if len(uncovered) > 0 && !request.AcceptUncoveredNames {
		slices.Sort(uncovered)
		return nil, cosy.WrapErrorWithParams(ErrNamesUncovered, strings.Join(slices.Compact(uncovered), ", "))
	}
	return changes, nil
}

// prepare builds the new content of the file and returns the server names the
// certificate is not valid for.
func (c *change) prepare(ids []int, certificate *Certificate) (uncovered []string, err error) {
	chosen := make(map[int]bool, len(ids))
	servers := make(map[int]bool, len(ids))
	for _, id := range ids {
		if c.Reason != "" || id < 0 || id >= len(c.Pairs) || c.Pairs[id].State != PairReady || chosen[id] {
			return nil, cosy.WrapErrorWithParams(ErrPairNotAllowed, c.Name)
		}
		pair := c.Pairs[id]
		if servers[pair.Server] {
			return nil, cosy.WrapErrorWithParams(ErrTwoPairsInOne, c.Name)
		}
		servers[pair.Server] = true
		chosen[id] = true
		uncovered = append(uncovered, pair.UncoveredNames...)
	}

	if c.rewritten, err = rewritePairs(string(c.content), c.pairs, chosen,
		certificate.SSLCertificate, certificate.SSLCertificateKey); err != nil {
		return nil, cosy.WrapErrorWithParams(ErrConfigRejected, c.Name, err.Error())
	}
	// The file only gets two new values, so a restricted directive it already
	// holds stays, while none can be added.
	if err = config.ValidateDerivedConfigFile(c.path, []byte(c.rewritten), c.path, c.content); err != nil {
		return nil, cosy.WrapErrorWithParams(ErrConfigRejected, c.Name, err.Error())
	}
	info, err := nginx.Stat(c.path)
	if err != nil {
		return nil, cosy.WrapErrorWithParams(ErrTargetsChanged, c.Name)
	}
	c.mode = info.Mode().Perm()
	c.count = len(chosen)
	return uncovered, nil
}

// apply backs up and writes every file, then tests and reloads Nginx. Whatever
// fails, every file gets its previous content back.
func apply(changes []*change) error {
	for _, c := range changes {
		if err := config.CheckAndCreateHistory(c.path, c.rewritten); err != nil {
			return cosy.WrapErrorWithParams(ErrBackupFailed, c.Name, err.Error())
		}
	}

	tx := &config.FileTransaction{}
	done := false
	defer func() {
		// A panic must not leave half of the batch behind either.
		if !done {
			if err := tx.Rollback(); err != nil {
				logger.Errorf("Restoring the files of a certificate replacement failed: %v", err)
			}
		}
	}()
	fail := func(err error, rollback func() error, params ...string) error {
		done = true
		if rollbackErr := rollback(); rollbackErr != nil {
			return cosy.WrapErrorWithParams(ErrRollbackFailed,
				cosy.WrapErrorWithParams(err, params...).Error()+"; "+rollbackErr.Error())
		}
		return cosy.WrapErrorWithParams(err, params...)
	}

	testNginx := false
	for _, c := range changes {
		// Renaming, deleting or editing a file by hand does not take the lock.
		current, err := nginx.ReadRegularFile(c.path, maxConfigFileBytes)
		if err != nil || !bytes.Equal(current, c.content) {
			return fail(ErrTargetsChanged, tx.Rollback, c.Name)
		}
		if err = tx.Write(c.path, []byte(c.rewritten), c.mode); err != nil {
			return fail(ErrWriteFailed, tx.Rollback, c.Name, err.Error())
		}
		testNginx = testNginx || c.Loaded
	}

	// Without a loaded file nothing changed for the Nginx of this node, and an
	// unrelated broken file must not stop the batch.
	if testNginx {
		if res := nginx.Control(nginx.TestConfig); res.IsError() {
			return fail(ErrTestFailed, tx.Rollback, res.GetError().Error())
		}
		if res := nginx.Control(nginx.Reload); res.IsError() {
			return fail(ErrReloadFailed, tx.RollbackAndReload, res.GetError().Error())
		}
	}
	done = true
	return nil
}

// pendingSyncs tracks the running replications, so a test can wait for them.
var pendingSyncs sync.WaitGroup

// startSync replicates the changed files to their sync nodes in the
// background, like saving each of them does. The files go one after another, so
// a large batch does not make a node test all of them at the same time.
func startSync(ctx context.Context, changes []*change) {
	ctx = context.WithoutCancel(ctx)
	pendingSyncs.Add(1)
	go func() {
		defer pendingSyncs.Done()
		for _, c := range changes {
			if c.SyncNodes > 0 {
				syncChange(ctx, c.Kind, c.Name)
			}
		}
	}()
}

func syncChange(ctx context.Context, kind site.CertificateUsageKind, name string) {
	defer func() {
		if err := recover(); err != nil {
			logger.Errorf("Replicating %s %q after a certificate replacement panicked: %v", kind, name, err)
		}
	}()
	replicate := site.SyncSaved
	if kind == site.CertificateUsageStream {
		replicate = stream.SyncSaved
	}
	if err := replicate(ctx, name); err != nil {
		logger.Errorf("Replicating %s %q after a certificate replacement failed: %v", kind, name, err)
	}
}

// WaitForSync blocks until every replication started by Replace has returned.
func WaitForSync() {
	pendingSyncs.Wait()
}
