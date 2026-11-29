package cert

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy"
)

// A certificate write may not land in the nginx modules directory, whose
// files load_module trusts, even when that directory sits inside the config
// directory.
func TestCertificateWriteRefusesModulesDir(t *testing.T) {
	content := testValidatedContent(t)
	modulesDir := filepath.Join(settings.NginxSettings.ConfigDir, "modules")
	if err := os.MkdirAll(modulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(config.SetNginxPathLayoutForTesting(settings.NginxSettings.ConfigDir, modulesDir))

	content.SSLCertificatePath = filepath.Join(modulesDir, "chain.pem")
	err := content.WriteFile()
	cosyErr, ok := errors.AsType[*cosy.Error](err)
	want, _ := errors.AsType[*cosy.Error](config.ErrPathInNginxModulesDir)
	if !ok || cosyErr.Scope != want.Scope || cosyErr.Code != want.Code {
		t.Fatalf("expected the modules directory refusal, got %v", err)
	}
	if _, err := os.Stat(content.SSLCertificatePath); !os.IsNotExist(err) {
		t.Fatalf("certificate was written into the modules directory: %v", err)
	}

	// Outside it the same write succeeds.
	content.SSLCertificatePath = filepath.Join(settings.NginxSettings.ConfigDir, "ssl", "chain.pem")
	if err := content.WriteFile(); err != nil {
		t.Fatalf("certificate write outside the modules directory rejected: %v", err)
	}
}
