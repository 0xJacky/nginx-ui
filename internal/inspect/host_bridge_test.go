package inspect

import (
	"path/filepath"
	"testing"
)

// Host is applyHost for the tests of the inspect_test package. They call API
// packages that build on this one, which a test inside it cannot import.
type Host struct{ h *applyHost }

func NewHost(t *testing.T) Host {
	t.Helper()
	return Host{newApplyHost(t)}
}

func (h Host) Path(name string) string       { return filepath.Join(h.h.dir, name) }
func (h Host) Write(name, content string)    { h.h.t.Helper(); h.h.write(name, content) }
func (h Host) Read(name string) string       { h.h.t.Helper(); return h.h.read(name) }
func (h Host) NginxConf(http, stream string) { h.h.t.Helper(); h.h.nginxConf(http, stream) }
