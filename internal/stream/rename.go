package stream

import (
	"context"
	"net/http"
	"runtime"
	"sync"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/internal/notification"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/uozi-tech/cosy/logger"
)

func Rename(ctx context.Context, oldName string, newName string) (err error) {
	oldPath, err := ResolveAvailablePath(oldName)
	if err != nil {
		return err
	}

	newPath, err := ResolveAvailablePath(newName)
	if err != nil {
		return err
	}

	if oldPath == newPath {
		return
	}

	err = config.ValidateConfigFilename(newPath)
	if err != nil {
		return
	}
	// Neither end of the rename may lie in the nginx modules directory or
	// hold it.
	for _, path := range []string{oldPath, newPath} {
		if err = config.ValidateConfigWritePath(path); err != nil {
			return
		}
	}

	// check if dst file exists, do not rename
	destinationExists, err := nginx.Exists(newPath)
	if err != nil {
		return err
	}
	if destinationExists {
		return ErrDstFileExists
	}

	s := query.Stream
	_, _ = s.Where(s.Path.Eq(oldPath)).Update(s.Path, newPath)

	// certificates are linked to their config by file name
	c := query.Cert
	_, _ = c.Where(c.Filename.Eq(oldName)).Update(c.Filename, newName)

	err = nginx.Rename(oldPath, newPath)
	if err != nil {
		return
	}

	// recreate a soft link
	oldEnabledConfigFilePath, err := ResolveEnabledPath(oldName)
	if err != nil {
		return err
	}

	// Any entry in the enabled tree counts, not only a symlink: a copied
	// config or a restored backup leaves a regular file there, and leaving it
	// behind would keep serving the old content under the old name.
	relinked := false
	enabledEntryExists, err := nginx.EntryExists(oldEnabledConfigFilePath)
	if err != nil {
		return err
	}
	if enabledEntryExists {
		_ = nginx.Remove(oldEnabledConfigFilePath)
		var newEnabledConfigFilePath string
		newEnabledConfigFilePath, err = ResolveEnabledPath(newName)
		if err != nil {
			return err
		}

		err = nginx.Symlink(newPath, newEnabledConfigFilePath)
		if err != nil {
			return
		}

		relinked = true
	}

	// Only the enabled tree feeds the running Nginx. A rename that did not touch
	// it changes nothing locally, which is always the case for a remote
	// namespace because it never creates a local symlink.
	if relinked {
		// test nginx configuration
		res := nginx.Control(nginx.TestConfig)
		if res.IsError() {
			return res.GetError()
		}

		// reload nginx
		res = nginx.Control(nginx.Reload)
		if res.IsError() {
			return res.GetError()
		}
	}

	// update LLM history
	g := query.LLMSession
	_, _ = g.Where(g.Path.Eq(oldPath)).Update(g.Path, newPath)

	// update config history
	b := query.ConfigBackup
	_, _ = b.Where(b.FilePath.Eq(oldPath)).Updates(map[string]any{
		"filepath": newPath,
		"name":     newName,
	})

	syncCtx := context.WithoutCancel(ctx)
	startSync(func() { syncRename(syncCtx, oldName, newName) })

	return
}

func syncRename(ctx context.Context, oldName, newName string) {
	nodes := getSyncNodes(ctx, newName)
	if err := nodeauth.CheckResourceName(newName); err != nil && len(nodes) > 0 {
		// No later sync could address the stream under this name.
		notification.Error("Rename Remote Stream Error", err.Error(), nil)
		return
	}

	wg := &sync.WaitGroup{}
	wg.Add(len(nodes))

	for _, node := range nodes {
		go func() {
			defer func() {
				if err := recover(); err != nil {
					buf := make([]byte, 1024)
					runtime.Stack(buf, false)
					logger.Errorf("%s\n%s", err, buf)
				}
			}()
			defer wg.Done()

			resp, err := nodeauth.SendResourceRequestWithContext(ctx, node, http.MethodPost, "streams", oldName, "rename", map[string]string{
				"new_name": newName,
			})
			if err != nil {
				notification.Error("Rename Remote Stream Error", err.Error(), nil)
				return
			}
			if resp.StatusCode() != http.StatusOK {
				notification.Error("Rename Remote Stream Error", "Rename stream %{name} to %{new_name} on %{node} failed",
					NewSyncResult(node.Name, oldName, resp).
						SetNewName(newName))
				return
			}
			notification.Success("Rename Remote Stream Success", "Rename stream %{name} to %{new_name} on %{node} successfully",
				NewSyncResult(node.Name, oldName, resp).
					SetNewName(newName))
		}()
	}

	wg.Wait()
}
