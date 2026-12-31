package access_list

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const replicatedRules = "# Managed by Nginx UI: access list \"Office\" (office).\nallow 203.0.113.0/24;\ndeny all;\n"

// replicate writes a rule file the way another node does: without a stored
// list on this node.
func (env *serviceEnv) replicate(t *testing.T, slug string) string {
	t.Helper()
	path := filepath.Join(env.dir, "nginx-ui", "access", slug+".conf")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(replicatedRules), 0o644))
	return path
}

func requireNoLists(t *testing.T) {
	t.Helper()
	lists, err := All()
	require.NoError(t, err)
	assert.Empty(t, lists)
}

func TestCreateKeepsReplicatedFile(t *testing.T) {
	env := setupService(t)
	path := env.replicate(t, "office")
	env.writeSite(t, "nas", "server {\n    include nginx-ui/access/office.conf;\n}\n")

	_, err := Save(newList("Office", "office", allow("all")))
	require.Error(t, err)
	assertErrCode(t, err, ErrFileExists)
	assert.Contains(t, err.Error(), "nginx-ui/access/office.conf")

	assert.Equal(t, replicatedRules, env.read(t, "office"))
	assert.Zero(t, env.tests)
	requireNoLists(t)

	// Another identifier works, and so does this one once the file is gone.
	_, err = Save(newList("Office", "office-local", allow("::1")))
	require.NoError(t, err)
	require.NoError(t, os.Remove(path))
	_, err = Save(newList("Office", "office", allow("::1")))
	require.NoError(t, err)
	assert.Contains(t, env.read(t, "office"), "allow ::1;")
}

func TestCreateRefusesDanglingSymlink(t *testing.T) {
	env := setupService(t)
	path := env.replicate(t, "office")
	require.NoError(t, os.Remove(path))
	target := filepath.Join(env.dir, "elsewhere.conf")
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	_, err := Save(newList("Office", "office", allow("all")))
	require.Error(t, err)
	assertErrCode(t, err, ErrFileExists)
	_, err = os.Lstat(target)
	assert.True(t, os.IsNotExist(err), "nothing is written through the link")
	requireNoLists(t)
}

func TestCreateFailsWhenFileCannotBeChecked(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions are not enforced")
	}
	env := setupService(t)
	dir := filepath.Dir(env.replicate(t, "office"))
	require.NoError(t, os.Chmod(dir, 0o000))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	_, err := Save(newList("Office", "office", allow("all")))
	assertErrCode(t, err, ErrWriteAccessListFile)
	requireNoLists(t)

	require.NoError(t, os.Chmod(dir, 0o755))
	assert.Equal(t, replicatedRules, env.read(t, "office"))
}

// A synchronization holds the apply lock while it writes, so a create that
// started before it must still see the file.
func TestCreateSeesFileSynchronizedWhileWaiting(t *testing.T) {
	env := setupService(t)

	release := config.LockApply()
	result := make(chan error, 1)
	go func() {
		_, err := Save(newList("Office", "office", allow("all")))
		result <- err
	}()
	time.Sleep(50 * time.Millisecond)
	env.replicate(t, "office")
	release()

	assertErrCode(t, <-result, ErrFileExists)
	assert.Equal(t, replicatedRules, env.read(t, "office"))
	requireNoLists(t)
}

func TestConcurrentCreatesReportUsedIdentifier(t *testing.T) {
	setupService(t)

	release := config.LockApply()
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := Save(newList("Office", "office", allow("::1")))
			results <- err
		}()
	}
	time.Sleep(50 * time.Millisecond)
	release()

	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	assertErrCode(t, second, ErrSlugExists)
}

// Deleting a list and synchronizing a file with its identifier can both happen
// while a second delete or an update waits. Neither may touch that file.
func TestStaleRequestsKeepReplicatedFile(t *testing.T) {
	for name, request := range map[string]func(id uint64) error{
		"delete": Delete,
		"update": func(id uint64) error {
			changed := newList("Office", "office", allow("all"))
			changed.ID = id
			_, err := Save(changed)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := setupService(t)
			office, err := Save(newList("Office", "office", allow("::1")))
			require.NoError(t, err)

			release := config.LockApply()
			result := make(chan error, 1)
			go func() { result <- request(office.List.ID) }()
			time.Sleep(50 * time.Millisecond)
			require.NoError(t, model.UseDB().Unscoped().Delete(&model.AccessList{}, office.List.ID).Error)
			env.replicate(t, "office")
			release()

			assertErrCode(t, <-result, ErrAccessListNotFound)
			assert.Equal(t, replicatedRules, env.read(t, "office"))
			requireNoLists(t)
		})
	}
}

func TestUpdateRewritesOwnedFiles(t *testing.T) {
	env := setupService(t)
	office, err := Save(newList("Office", "office", allow("::1")))
	require.NoError(t, err)

	for _, address := range []string{"10.0.0.1", "10.0.0.2"} {
		changed := newList("Office", "office", allow(address))
		changed.ID = office.List.ID
		_, err = Save(changed)
		require.NoError(t, err)
		assert.Contains(t, env.read(t, "office"), "allow "+address+";")
	}
}
