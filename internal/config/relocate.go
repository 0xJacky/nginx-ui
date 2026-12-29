package config

import (
	"context"
	"path/filepath"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/google/uuid"
)

// applyMove makes the running Nginx use the tree that move leaves behind, and
// calls undo when Nginx rejects it.
//
// A tree Nginx already rejected before the move is no reason to refuse it:
// removing a broken file is how it gets repaired, and with two of them the
// first removal cannot pass the test. The move is kept then, without a reload.
func applyMove(move, undo func() error) error {
	release := LockApply()
	defer release()

	if err := move(); err != nil {
		return err
	}

	test := nginx.Control(nginx.TestConfig)
	if !test.IsError() {
		if result := nginx.Control(nginx.Reload); result.IsError() {
			return RollbackError(result.GetError(), func() error {
				if err := undo(); err != nil {
					return err
				}
				return reloadRestored()
			})
		}
		return nil
	}

	if err := undo(); err != nil {
		return RollbackError(test.GetError(), func() error { return err })
	}
	if nginx.Control(nginx.TestConfig).IsError() {
		return move()
	}
	return test.GetError()
}

// Rename moves a configuration file or directory, reloads Nginx and lets the
// records of the moved files follow. A single file is also renamed on the nodes
// it is synchronized to, a directory on syncNodeIDs.
func Rename(ctx context.Context, origPath, newPath string, syncNodeIDs []uint64) error {
	stat, err := nginx.Stat(origPath)
	if err != nil {
		return err
	}

	err = applyMove(
		func() error { return nginx.Rename(origPath, newPath) },
		func() error { return nginx.Rename(newPath, origPath) },
	)
	if err != nil {
		return err
	}

	if stat.IsDir() {
		err = renameDirectoryRecords(origPath, newPath)
	} else {
		q := query.Config
		cfg, findErr := q.Where(q.Filepath.Eq(origPath)).FirstOrInit()
		if findErr != nil {
			return findErr
		}
		syncNodeIDs = cfg.SyncNodeIds
		err = renameFileRecords(origPath, newPath)
	}
	if err != nil {
		return err
	}

	return SyncRenameOnRemoteServer(ctx, origPath, newPath, syncNodeIDs)
}

func renameFileRecords(origPath, newPath string) error {
	g := query.LLMSession
	_, _ = g.Where(g.Path.Eq(newPath)).Delete()
	_, _ = g.Where(g.Path.Eq(origPath)).Update(g.Path, newPath)

	name := filepath.Base(newPath)
	b := query.ConfigBackup
	_, _ = b.Where(b.FilePath.Eq(origPath)).Updates(map[string]any{"filepath": newPath, "name": name})

	q := query.Config
	_, err := q.Where(q.Filepath.Eq(origPath)).Updates(&model.Config{Filepath: newPath, Name: name})
	return err
}

func renameDirectoryRecords(origPath, newPath string) error {
	from, to := directoryRange(origPath)

	g := query.LLMSession
	_, _ = g.Where(g.Path.Gte(from), g.Path.Lt(to)).Update(g.Path, g.Path.Replace(origPath, newPath))

	b := query.ConfigBackup
	_, _ = b.Where(b.FilePath.Gte(from), b.FilePath.Lt(to)).Update(b.FilePath, b.FilePath.Replace(origPath, newPath))

	q := query.Config
	_, err := q.Where(q.Filepath.Gte(from), q.Filepath.Lt(to)).Update(q.Filepath, q.Filepath.Replace(origPath, newPath))
	return err
}

// Delete removes a configuration file or directory, reloads Nginx and cleans up
// the records of the removed files.
//
// The entry is moved aside first, so that it can be put back when Nginx needs
// it. The dot in front of its name hides it from the wildcards of an include.
func Delete(fullPath string, isDir bool) error {
	aside := filepath.Join(filepath.Dir(fullPath), "."+filepath.Base(fullPath)+".deleted-"+uuid.NewString()[:8])
	err := applyMove(
		func() error { return nginx.Rename(fullPath, aside) },
		func() error { return nginx.Rename(aside, fullPath) },
	)
	if err != nil {
		return err
	}
	if err = nginx.RemoveAll(aside); err != nil {
		return err
	}
	return CleanupDatabaseRecords(fullPath, isDir)
}
