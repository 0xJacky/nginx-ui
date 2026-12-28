package fixture

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Build creates an isolated, stdio-only plugin executable for integration tests.
func Build(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate DNS records fixture")
	}
	source := filepath.Dir(filepath.Dir(file))
	dir := t.TempDir()
	command := exec.Command("go", "build", "-o", filepath.Join(dir, "fixture.exe"), filepath.Join(source, "main.go"))
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("build DNS records fixture: %v\n%s", err, output)
	}
	manifest, err := os.ReadFile(filepath.Join(source, "plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest = []byte(strings.ReplaceAll(string(manifest), "TEST_PLATFORM", runtime.GOOS+"-"+runtime.GOARCH))
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}
