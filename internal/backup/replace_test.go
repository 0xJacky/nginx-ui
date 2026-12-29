package backup

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplaceFilesWithRollbackRestoresOriginals(t *testing.T) {
	directory := t.TempDir()
	firstDestination := filepath.Join(directory, "app.ini")
	secondDestination := filepath.Join(directory, "database.db")
	require.NoError(t, os.WriteFile(firstDestination, []byte("old-config"), 0o600))
	require.NoError(t, os.WriteFile(secondDestination, []byte("old-db"), 0o600))

	firstStage := filepath.Join(directory, "config.stage")
	missingSecondStage := filepath.Join(directory, "missing.stage")
	require.NoError(t, os.WriteFile(firstStage, []byte("new-config"), 0o600))

	err := replaceFilesWithRollback([]stagedFileReplacement{
		{destination: firstDestination, staged: firstStage},
		{destination: secondDestination, staged: missingSecondStage},
	}, nil)
	require.Error(t, err)

	firstContent, err := os.ReadFile(firstDestination)
	require.NoError(t, err)
	secondContent, err := os.ReadFile(secondDestination)
	require.NoError(t, err)
	assert.Equal(t, "old-config", string(firstContent))
	assert.Equal(t, "old-db", string(secondContent))
}

func TestReplaceDirectoryInstallsCompleteCandidate(t *testing.T) {
	parent := t.TempDir()
	destination := filepath.Join(parent, "nginx")
	candidate := filepath.Join(parent, "candidate")
	require.NoError(t, os.MkdirAll(destination, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(destination, "old.conf"), []byte("old"), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(candidate, "sites"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(candidate, "nginx.conf"), []byte("new"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(candidate, "sites", "app.conf"), []byte("site"), 0o600))

	require.NoError(t, replaceDirectory(candidate, destination))
	_, err := os.Stat(filepath.Join(destination, "old.conf"))
	assert.True(t, os.IsNotExist(err))
	content, err := os.ReadFile(filepath.Join(destination, "sites", "app.conf"))
	require.NoError(t, err)
	assert.Equal(t, "site", string(content))
}

func TestCrossTargetFailureRollsBackEarlierDirectoryReplacement(t *testing.T) {
	nginxParent := t.TempDir()
	nginxDestination := filepath.Join(nginxParent, "nginx")
	nginxCandidate := filepath.Join(nginxParent, "candidate")
	require.NoError(t, os.MkdirAll(nginxDestination, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(nginxDestination, "nginx.conf"), []byte("old"), 0o600))
	require.NoError(t, os.MkdirAll(nginxCandidate, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(nginxCandidate, "nginx.conf"), []byte("new"), 0o600))

	appliedDirectory, err := applyDirectoryWithRollback(nginxCandidate, nginxDestination)
	require.NoError(t, err)
	fileParent := t.TempDir()
	fileDestination := filepath.Join(fileParent, "app.ini")
	require.NoError(t, os.WriteFile(fileDestination, []byte("old-config"), 0o600))
	_, err = applyFilesWithRollback([]stagedFileReplacement{{
		destination: fileDestination,
		staged:      filepath.Join(fileParent, "missing-stage"),
	}}, nil)
	require.Error(t, err)
	require.NoError(t, appliedDirectory.Rollback())

	content, err := os.ReadFile(filepath.Join(nginxDestination, "nginx.conf"))
	require.NoError(t, err)
	assert.Equal(t, "old", string(content))
}

// overlayfs answers EXDEV for a directory that comes from an image layer. The
// content is then replaced in place, and can still be rolled back.
func TestApplyDirectoryReplacesInPlaceWhenItCannotBeMoved(t *testing.T) {
	original := renameDirectory
	renameDirectory = func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
	t.Cleanup(func() { renameDirectory = original })

	root := t.TempDir()
	candidate, destination := filepath.Join(root, "candidate"), filepath.Join(root, "nginx")
	for path, content := range map[string]string{
		filepath.Join(candidate, "nginx.conf"):   "restored",
		filepath.Join(destination, "nginx.conf"): "current",
		filepath.Join(destination, "extra.conf"): "extra",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	read := func(name string) string {
		content, err := os.ReadFile(filepath.Join(destination, name))
		require.NoError(t, err)
		return string(content)
	}

	applied, err := applyDirectoryWithRollback(candidate, destination)
	require.NoError(t, err)
	require.Equal(t, "restored", read("nginx.conf"))
	require.NoFileExists(t, filepath.Join(destination, "extra.conf"))

	require.NoError(t, applied.Rollback())
	require.Equal(t, "current", read("nginx.conf"))
	require.Equal(t, "extra", read("extra.conf"))
}
