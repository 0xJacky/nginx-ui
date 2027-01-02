package stream

import (
	"context"
	"net/http"
	"runtime"
	"sync"

	"github.com/0xJacky/Nginx-UI/internal/clustersync"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy/logger"
)

// Save saves a site configuration file
func Save(ctx context.Context, name string, content string, overwrite bool, syncNodeIds []uint64, postAction string, opts ...MutateOption) (err error) {
	// Hold the apply lock for the whole write -> test -> reload sequence so a
	// concurrent configuration or stream mutation cannot make this save fail on
	// somebody else's file. `nginx -t` always covers the whole tree.
	release := config.LockApply()
	defer release()

	return SaveLocked(ctx, name, content, overwrite, syncNodeIds, postAction, opts...)
}

// SaveLocked is Save for a caller that already holds config.LockApply, so it
// can read the file, change it and write it back without a concurrent save
// landing in between. It must not be called without the lock.
func SaveLocked(ctx context.Context, name string, content string, overwrite bool, syncNodeIds []uint64, postAction string, opts ...MutateOption) (err error) {
	options := resolveMutateOptions(opts)

	path, err := ResolveAvailablePath(name)
	if err != nil {
		return err
	}

	if !overwrite {
		exists, existsErr := nginx.Exists(path)
		if existsErr != nil {
			return existsErr
		}
		if exists {
			return ErrDstFileExists
		}
	}

	err = options.validate(path, content)
	if err != nil {
		return
	}

	err = config.CheckAndCreateHistory(path, content)
	if err != nil {
		return
	}

	snapshot, err := config.CaptureFile(path)
	if err != nil {
		return
	}

	err = config.WriteFile(path, []byte(content), 0644)
	if err != nil {
		return config.RollbackError(err, func() error {
			return snapshot.Restore(path)
		})
	}

	enabledConfigFilePath, err := ResolveEnabledPath(name)
	if err != nil {
		return config.RollbackError(err, func() error {
			return snapshot.Restore(path)
		})
	}

	// A remote namespace is served by its member nodes only, so the local Nginx
	// must neither validate nor load the configuration. Nothing can be enabled
	// locally for such a stream, so the namespace is only resolved when the
	// stream currently participates in the local Nginx.
	isEnabled, err := nginx.Exists(enabledConfigFilePath)
	if err != nil {
		return config.RollbackError(err, func() error {
			return snapshot.Restore(path)
		})
	}
	remoteDeploy := false
	if isEnabled {
		remoteDeploy = IsRemoteDeploy(name)
	}
	reloadRequested := postAction == model.PostSyncActionReloadNginx
	logger.Infof("Nginx apply decision after stream save: stream=%q enabled=%t remote_deploy=%t post_action=%q",
		name, isEnabled, remoteDeploy, postAction)

	if !isEnabled {
		options.reportApplyState(config.ApplyStateNotEnabled)
		logger.Infof("Skipping Nginx test and reload after stream save: stream=%q reason=not_enabled post_action=%q",
			name, postAction)
	} else if remoteDeploy {
		options.reportApplyState(config.ApplyStateNotEnabled)
		logger.Infof("Skipping Nginx test and reload after stream save: stream=%q reason=remote_deploy post_action=%q",
			name, postAction)
	} else {
		// Test nginx configuration. A rejected configuration must not survive on
		// disk: the running Nginx keeps its valid in-memory configuration, so the
		// breakage would only surface on the next Nginx start.
		logger.Infof("Testing Nginx configuration after stream save: stream=%q", name)
		res := nginx.Control(nginx.TestConfig)
		if res.IsError() {
			logger.Errorf("Nginx configuration test after stream save failed: stream=%q error=%v", name, res.GetError())
			return config.RollbackError(res.GetError(), func() error {
				return snapshot.Restore(path)
			})
		}
		logger.Infof("Nginx configuration test after stream save succeeded: stream=%q", name)

		if reloadRequested {
			logger.Infof("Reloading Nginx after stream save: stream=%q", name)
			res = nginx.Control(nginx.Reload)
			if res.IsError() {
				logger.Errorf("Nginx reload after stream save failed: stream=%q error=%v", name, res.GetError())
				return config.RollbackError(res.GetError(), func() error {
					return config.RestoreAndReload(path, snapshot)
				})
			}
			options.reportApplyState(config.ApplyStateApplied)
			logger.Infof("Nginx reload after stream save succeeded: stream=%q", name)
		} else {
			options.reportApplyState(config.ApplyStateReloadPending)
			logger.Infof("Skipping Nginx reload after stream save: stream=%q reason=post_action post_action=%q",
				name, postAction)
		}
	}

	if !options.keepSyncNodes {
		s := query.Stream
		_, err = s.Where(s.Path.Eq(path)).
			Select(s.SyncNodeIDs).
			Updates(&model.Stream{
				SyncNodeIDs: syncNodeIds,
			})
		if err != nil {
			return
		}
	}

	// Moving a stream into a remote namespace detaches it from the local Nginx.
	if remoteDeploy {
		if detachErr := detachFromLocalNginx(name); detachErr != nil {
			logger.Error(detachErr)
		}
	}

	startSyncSave(ctx, name, content)

	return
}

// pendingSyncs tracks the background replications started by stream mutations
// so callers that swap global settings (tests) can wait for them to finish first.
var pendingSyncs sync.WaitGroup

func startSync(fn func()) {
	pendingSyncs.Go(func() {
		fn()
	})
}

func startSyncSave(ctx context.Context, name, content string) {
	syncCtx := context.WithoutCancel(ctx)
	startSync(func() {
		syncSave(syncCtx, name, content)
	})
}

// WaitForSync blocks until every background replication started by Save has
// returned.
func WaitForSync() {
	pendingSyncs.Wait()
}

// SyncSaved replicates the stream file as it is on disk now to its sync nodes,
// as Save does after a successful save, and returns when every node answered.
// It is for a caller that wrote the file itself. The file is read under the
// apply lock, so the nodes never get content a running save may still take
// back. The caller must not hold the lock.
func SyncSaved(ctx context.Context, name string) error {
	path, err := ResolveAvailablePath(name)
	if err != nil {
		return err
	}
	content, err := func() ([]byte, error) {
		release := config.LockApply()
		defer release()
		return nginx.ReadFile(path)
	}()
	if err != nil {
		return err
	}
	syncSave(ctx, name, string(content))
	return nil
}

func syncSave(ctx context.Context, name string, content string) {
	nodes, postSyncAction, namespaceName := getSyncData(ctx, name)
	clustersync.PushAccessListsToNodes(content, nodes)
	clustersync.PushSnippetsToNodes(ctx, content, nodes)
	clustersync.PushCertificatesToNodes(content, nodes)

	wg := &sync.WaitGroup{}
	wg.Add(len(nodes))

	for _, node := range nodes {
		go func(node *model.Node) {
			defer func() {
				if err := recover(); err != nil {
					buf := make([]byte, 1024)
					runtime.Stack(buf, false)
					logger.Errorf("%s\n%s", err, buf)
				}
			}()
			defer wg.Done()

			logger.Infof("Saving stream to remote node: stream=%q node=%q post_action=%q", name, node.Name, postSyncAction)
			resp, err := nodeauth.SendResourceRequestWithContext(ctx, node, http.MethodPost, "streams", name, "", map[string]any{
				"content":     content,
				"overwrite":   true,
				"post_action": postSyncAction,
				"namespace":   namespaceName,
			})
			if err != nil {
				logger.Errorf("Remote stream save request failed: stream=%q node=%q error=%v", name, node.Name, err)
				notification.Error("Save Remote Stream Error", err.Error(), nil)
				return
			}
			if resp.StatusCode() != http.StatusOK {
				logger.Errorf("Remote stream save rejected: stream=%q node=%q status=%d", name, node.Name, resp.StatusCode())
				notification.Error("Save Remote Stream Error", "Save stream %{name} to %{node} failed", NewSyncResult(node.Name, name, resp))
				return
			}
			result := NewSyncResult(node.Name, name, resp)
			logger.Infof("Remote stream save succeeded: stream=%q node=%q apply_state=%q", name, node.Name, result.ApplyState())
			notifyRemoteSave(result)

			// Mirror the deployment intent only on the node that accepted this
			// save. Broadcasting here once per successful node creates N-by-N
			// enable requests and duplicate notifications.
			if IsDeployed(name) {
				syncEnableOnNode(ctx, name, node)
			} else {
				logger.Infof("Skipping remote stream enable after save: stream=%q node=%q reason=not_deployed", name, node.Name)
			}
		}(node)
	}

	wg.Wait()
}

// notifyRemoteSave reports a save a node accepted, telling a change that is
// live there from one that only waits for a reload. A node that does not
// enable the stream, or that runs an older version and does not say, is reported
// as saved and nothing more.
func notifyRemoteSave(result *SyncResult) {
	switch result.ApplyState() {
	case config.ApplyStateApplied:
		notification.Success("Save Remote Stream Success", "Stream %{name} is saved to %{node} and applied", result)
	case config.ApplyStateReloadPending:
		notification.Info("Remote Stream Reload Pending", "Stream %{name} is saved to %{node} but not live yet, reload Nginx on the node to apply it", result)
	default:
		notification.Success("Save Remote Stream Success", "Save stream %{name} to %{node} successfully", result)
	}
}
