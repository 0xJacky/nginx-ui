package blocklist

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// stubSiteFiles points the site hooks at a sites-available directory below
// confDir and records the saves.
type stubSiteFiles struct {
	dir string

	mu    sync.Mutex
	saves []string
	// lockHeld records, for every save, whether config.LockApply was held.
	lockHeld []bool
}

func newStubSiteFiles(t *testing.T, confDir string) *stubSiteFiles {
	t.Helper()
	stub := &stubSiteFiles{dir: filepath.Join(confDir, "sites-available")}
	require.NoError(t, os.MkdirAll(stub.dir, 0o755))

	origResolve, origManaged, origSave, origLock := resolveSitePath, checkSiteManaged, saveSite, lockApply
	t.Cleanup(func() {
		resolveSitePath, checkSiteManaged, saveSite, lockApply = origResolve, origManaged, origSave, origLock
	})
	resolveSitePath = func(name string) (string, error) {
		return filepath.Join(stub.dir, name), nil
	}
	checkSiteManaged = func(string) error { return nil }
	saveSite = func(_ context.Context, name, content string, _ uint64, _ []uint64) error {
		release, acquired := config.TryLockApply()
		if acquired {
			release()
		}
		stub.mu.Lock()
		stub.saves = append(stub.saves, name)
		stub.lockHeld = append(stub.lockHeld, !acquired)
		stub.mu.Unlock()
		return os.WriteFile(filepath.Join(stub.dir, name), []byte(content), 0o644)
	}
	return stub
}

func (s *stubSiteFiles) write(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(s.dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

// TestApplySiteOneReturnsDatabaseErrors checks that a failing site lookup
// stops the apply. Saving without the record would write an empty namespace
// and sync node list back and drop the site's sync settings.
func TestApplySiteOneReturnsDatabaseErrors(t *testing.T) {
	_, confDir := setup(t)
	stub := newStubSiteFiles(t, confDir)
	content := "server {\n    listen 80;\n    server_name app.example.com;\n}\n"
	path := stub.write(t, "app.conf", content)

	require.NoError(t, model.UseDB().Migrator().DropTable(&model.Site{}))

	for _, enable := range []bool{true, false} {
		err := applySiteOne(context.Background(), "app.conf", 5, enable)
		require.Error(t, err)
		assert.NotErrorIs(t, err, gorm.ErrRecordNotFound)
	}

	assert.Empty(t, stub.saves)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, content, string(after))
}

// TestApplySiteOneWithoutSiteRecord checks that a site that has no database
// record yet is still updated.
func TestApplySiteOneWithoutSiteRecord(t *testing.T) {
	_, confDir := setup(t)
	stub := newStubSiteFiles(t, confDir)
	path := stub.write(t, "app.conf", "server {\n    listen 80;\n    server_name app.example.com;\n}\n")

	require.NoError(t, applySiteOne(context.Background(), "app.conf", 5, true))

	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(after), "include blocklists/5.conf;")
	assert.Equal(t, []string{"app.conf"}, stub.saves)
}

// TestApplySiteOneHoldsTheApplyLock checks that the site file is read,
// changed and saved under config.LockApply, which the site editor saves
// under too, so a save that lands while the apply waits is kept.
func TestApplySiteOneHoldsTheApplyLock(t *testing.T) {
	_, confDir := setup(t)
	stub := newStubSiteFiles(t, confDir)
	path := stub.write(t, "app.conf", "server {\n    listen 80;\n    server_name app.example.com;\n}\n")

	waiting := make(chan struct{})
	lockApply = func() func() {
		close(waiting)
		return config.LockApply()
	}

	// Stand in for a site editor save that holds the lock while it writes.
	release := config.LockApply()
	done := make(chan error, 1)
	go func() { done <- applySiteOne(context.Background(), "app.conf", 5, true) }()

	select {
	case <-waiting:
	case <-time.After(10 * time.Second):
		release()
		t.Fatal("applySiteOne did not take the apply lock")
	}
	edited := "server {\n    listen 80;\n    server_name app.example.com edited.example.com;\n}\n"
	require.NoError(t, os.WriteFile(path, []byte(edited), 0o644))
	release()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("applySiteOne did not finish after the lock was released")
	}

	after, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "server {\n    listen 80;\n    server_name app.example.com edited.example.com;\n    include blocklists/5.conf;\n}\n", string(after))
	assert.Equal(t, []bool{true}, stub.lockHeld)
}
