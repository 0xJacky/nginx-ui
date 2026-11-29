//go:build !windows

package config

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// An include matching a FIFO is refused without opening it, which would
// wait for a writer forever, in every path that reads include targets.
func TestIncludeOfFIFOIsRefusedPromptly(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		if err := os.MkdirAll(filepath.Join(confDir, "conf.d"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(filepath.Join(confDir, "conf.d", "pipe.conf"), 0o644); err != nil {
			t.Skipf("mkfifo: %v", err)
		}
		nginxConf := filepath.Join(confDir, "nginx.conf")

		for name, content := range map[string]string{
			"glob":    "events {}\nhttp { include conf.d/*.conf; }\n",
			"literal": "events {}\nhttp { include " + filepath.Join(confDir, "conf.d", "pipe.conf") + "; }\n",
		} {
			t.Run(name, func(t *testing.T) {
				results := validateIncludeEverywhere(t, nginxConf, content)
				requireRefused(t, results.plain, ErrConfigIncludeNotRegularFile)
				requireRefused(t, results.stepUp, ErrConfigIncludeNotRegularFile)
				if results.complete {
					t.Fatal("restricted directive scan reported a walk over a FIFO as complete")
				}
			})
		}
	})
}
