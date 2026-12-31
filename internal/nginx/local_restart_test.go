package nginx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// localSystem is a fake machine that Nginx UI controls in local mode. Its nginx
// "runs" when the PID file names this test process, which certainly exists.
type localSystem struct {
	t        *testing.T
	dir      string
	goos     string
	programs map[string]bool
	replies  map[string]string
	failures map[string]error
	commands []string
	sbin     string
}

func (s *localSystem) Exec(_ context.Context, name string, args ...string) (string, error) {
	command := joinCommand(name, args)
	s.commands = append(s.commands, command)
	return s.replies[command], s.failures[command]
}

func (*localSystem) Stat(string) bool { return false }

func (s *localSystem) GOOS() string { return s.goos }

// changes lists the commands that are not questions.
func (s *localSystem) changes() []string {
	var changes []string
	for _, command := range s.commands {
		if !strings.HasPrefix(command, "/usr/bin/systemctl show ") {
			changes = append(changes, command)
		}
	}
	return changes
}

func (s *localSystem) write(path, content string) string {
	path = filepath.Join(s.dir, path)
	require.NoError(s.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(s.t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func (s *localSystem) startNginx(cgroup string) {
	pid := strconv.Itoa(os.Getpid())
	s.write("nginx.pid", pid+"\n")
	s.write("proc/"+pid+"/cgroup", cgroup)
}

func (s *localSystem) addUnit(unit, loadState string, mainPID int, binary string) {
	s.replies[showUnit(unit)] = "MainPID=" + strconv.Itoa(mainPID) + "\n" +
		"ExecStart={ path=" + binary + " ; argv[]=" + binary + " -g daemon on; ; ignore_errors=no ; start_time=[n/a] ; pid=0 }\n" +
		"LoadState=" + loadState + "\n"
}

func showUnit(unit string) string {
	return "/usr/bin/systemctl show --property=LoadState,MainPID,ExecStart " + unit
}

// newRHELSystem is a Linux machine with systemd and without start-stop-daemon,
// whose nginx is stopped and has no unit.
func newRHELSystem(t *testing.T) *localSystem {
	t.Helper()
	system := &localSystem{
		t:        t,
		dir:      t.TempDir(),
		goos:     "linux",
		programs: map[string]bool{"systemctl": true},
		replies:  map[string]string{},
		failures: map[string]error{},
	}
	system.sbin = system.write("sbin/nginx", "")
	require.NoError(t, os.MkdirAll(filepath.Join(system.dir, "systemd"), 0o755))

	originalSettings := *settings.NginxSettings
	originalRunner, originalLookPath := resolveRunner, lookPath
	originalSystemdDir, originalProcDir := systemdRuntimeDir, procDir
	t.Cleanup(func() {
		*settings.NginxSettings = originalSettings
		resolveRunner, lookPath = originalRunner, originalLookPath
		systemdRuntimeDir, procDir = originalSystemdDir, originalProcDir
	})

	*settings.NginxSettings = settings.Nginx{
		SbinPath: system.sbin,
		PIDPath:  filepath.Join(system.dir, "nginx.pid"),
	}
	resolveRunner = func() Runner { return system }
	lookPath = func(name string) (string, error) {
		if system.programs[name] {
			return "/usr/bin/" + name, nil
		}
		return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	systemdRuntimeDir = filepath.Join(system.dir, "systemd")
	procDir = filepath.Join(system.dir, "proc")
	return system
}

const unifiedNginxCgroup = "0::/system.slice/nginx.service\n"

func TestRestartUsesSystemdUnitWithoutStartStopDaemon(t *testing.T) {
	tests := []struct {
		name   string
		cgroup string
		unit   string
	}{
		{name: "cgroup v2", cgroup: unifiedNginxCgroup, unit: "nginx.service"},
		{name: "cgroup v1", cgroup: "11:memory:/system.slice/other.service\n1:name=systemd:/system.slice/nginx.service\n", unit: "nginx.service"},
		{name: "unit with another name", cgroup: "0::/system.slice/openresty.service\n", unit: "openresty.service"},
		{name: "unit with sub-cgroup", cgroup: "0::/system.slice/nginx-main.service/workers\n", unit: "nginx-main.service"},
		{name: "empty cgroup", cgroup: "", unit: "nginx.service"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := newRHELSystem(t)
			system.startNginx(tt.cgroup)
			system.addUnit(tt.unit, "loaded", os.Getpid(), system.sbin)

			_, err := restart()

			require.NoError(t, err)
			assert.Equal(t, []string{system.sbin + " -t", "/usr/bin/systemctl restart " + tt.unit}, system.changes())
			assert.Equal(t, "/usr/bin/systemctl restart "+tt.unit, DefaultRestartCommand())
		})
	}
}

func TestRestartStartsStoppedNginxThroughItsUnit(t *testing.T) {
	system := newRHELSystem(t)
	system.addUnit("nginx.service", "loaded", 0, system.sbin)

	_, err := restart()

	require.NoError(t, err)
	assert.Equal(t, []string{system.sbin + " -t", "/usr/bin/systemctl restart nginx.service"}, system.changes())
}

func TestRestartAcceptsUnitThatNamesTheBinaryThroughALink(t *testing.T) {
	system := newRHELSystem(t)
	link := filepath.Join(system.dir, "nginx-link")
	if err := os.Symlink(system.sbin, link); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}
	system.startNginx(unifiedNginxCgroup)
	system.addUnit("nginx.service", "loaded", os.Getpid(), link)

	_, err := restart()

	require.NoError(t, err)
	assert.Contains(t, system.commands, "/usr/bin/systemctl restart nginx.service")
}

// Without a unit that is known to start nginx again, nothing may run that could
// stop it, and the error has to name the setting.
func TestRestartLeavesNginxAloneWithoutUsableUnit(t *testing.T) {
	tests := []struct {
		name  string
		setup func(system *localSystem)
	}{
		{name: "started outside systemd", setup: func(s *localSystem) {
			s.startNginx("0::/user.slice/user-0.slice/session-3.scope\n")
			s.addUnit("nginx.service", "loaded", 0, s.sbin)
		}},
		{name: "started by Nginx UI", setup: func(s *localSystem) {
			s.startNginx("0::/system.slice/nginx-ui.service\n")
			s.addUnit("nginx-ui.service", "loaded", 4242, "/usr/local/bin/nginx-ui")
			s.addUnit("nginx.service", "loaded", 0, s.sbin)
		}},
		{name: "another nginx is the main process", setup: func(s *localSystem) {
			s.startNginx(unifiedNginxCgroup)
			s.addUnit("nginx.service", "loaded", os.Getpid()+1, s.sbin)
		}},
		{name: "unit runs although the PID file is missing", setup: func(s *localSystem) {
			s.addUnit("nginx.service", "loaded", 4242, s.sbin)
		}},
		{name: "stale PID file names another service", setup: func(s *localSystem) {
			s.startNginx("0::/system.slice/sshd.service\n")
			s.addUnit("sshd.service", "loaded", os.Getpid(), s.write("sbin/sshd", ""))
		}},
		{name: "unit was removed", setup: func(s *localSystem) {
			s.startNginx(unifiedNginxCgroup)
			s.addUnit("nginx.service", "not-found", os.Getpid(), s.sbin)
		}},
		{name: "unit is masked", setup: func(s *localSystem) {
			s.addUnit("nginx.service", "masked", 0, s.sbin)
		}},
		{name: "unit starts another binary", setup: func(s *localSystem) {
			s.addUnit("nginx.service", "loaded", 0, s.write("other/nginx", ""))
		}},
		{name: "no unit", setup: func(s *localSystem) {
			s.replies[showUnit("nginx.service")] = "MainPID=0\nLoadState=not-found\n"
		}},
		{name: "systemctl fails", setup: func(s *localSystem) {
			s.addUnit("nginx.service", "loaded", 0, s.sbin)
			s.failures[showUnit("nginx.service")] = errors.New("exit status 1")
		}},
		{name: "systemd does not run the machine", setup: func(s *localSystem) {
			s.addUnit("nginx.service", "loaded", 0, s.sbin)
			systemdRuntimeDir = filepath.Join(s.dir, "missing")
		}},
		{name: "no systemctl", setup: func(s *localSystem) {
			delete(s.programs, "systemctl")
		}},
		{name: "macOS", setup: func(s *localSystem) {
			s.goos = "darwin"
			s.addUnit("nginx.service", "loaded", 0, s.sbin)
		}},
		{name: "Windows", setup: func(s *localSystem) {
			s.goos = "windows"
			s.addUnit("nginx.service", "loaded", 0, s.sbin)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			system := newRHELSystem(t)
			tt.setup(system)

			_, err := restart()

			require.ErrorIs(t, err, ErrRestartCmdRequired)
			assert.Contains(t, err.Error(), "RestartCmd")
			assert.Empty(t, system.changes())
			assert.Empty(t, DefaultRestartCommand())
		})
	}
}

func TestRestartFindsUnitWhenCgroupCannotBeRead(t *testing.T) {
	system := newRHELSystem(t)
	system.startNginx(unifiedNginxCgroup)
	system.addUnit("nginx.service", "loaded", os.Getpid(), system.sbin)
	procDir = filepath.Join(system.dir, "missing")

	_, err := restart()

	require.NoError(t, err)
	assert.Contains(t, system.commands, "/usr/bin/systemctl restart nginx.service")
}

func TestRestartWithoutNginxInPath(t *testing.T) {
	previousPath := nginxSbinPathCache.get(func() string { return "" })
	t.Cleanup(func() { nginxSbinPathCache.set(previousPath) })

	t.Run("a stopped nginx is started by name", func(t *testing.T) {
		system := newRHELSystem(t)
		settings.NginxSettings.SbinPath = ""
		nginxSbinPathCache.set("")
		t.Setenv("PATH", t.TempDir())

		_, err := restart()

		require.NoError(t, err)
		assert.Equal(t, []string{"nginx"}, system.changes())
	})

	t.Run("a running nginx is left alone", func(t *testing.T) {
		system := newRHELSystem(t)
		settings.NginxSettings.SbinPath = ""
		nginxSbinPathCache.set("")
		t.Setenv("PATH", t.TempDir())
		system.startNginx(unifiedNginxCgroup)
		system.addUnit("nginx.service", "loaded", os.Getpid(), system.sbin)

		_, err := restart()

		require.ErrorIs(t, err, ErrRestartCmdRequired)
		assert.Empty(t, system.changes())
	})
}

func TestRestartKeepsNginxRunningWhenConfigurationIsBroken(t *testing.T) {
	system := newRHELSystem(t)
	system.startNginx(unifiedNginxCgroup)
	system.addUnit("nginx.service", "loaded", os.Getpid(), system.sbin)
	system.replies[system.sbin+" -t"] = "nginx: [emerg] unknown directive"
	system.failures[system.sbin+" -t"] = errors.New("exit status 1")

	out, err := restart()

	require.Error(t, err)
	assert.Contains(t, out, "unknown directive")
	assert.Equal(t, []string{system.sbin + " -t"}, system.changes())
}

func TestRestartReportsSystemctlFailure(t *testing.T) {
	system := newRHELSystem(t)
	system.startNginx(unifiedNginxCgroup)
	system.addUnit("nginx.service", "loaded", os.Getpid(), system.sbin)
	restartCommand := "/usr/bin/systemctl restart nginx.service"
	system.replies[restartCommand] = "Failed to restart nginx.service: Interactive authentication required."
	system.failures[restartCommand] = errors.New("exit status 1")

	out, err := restart()

	require.Error(t, err)
	assert.Contains(t, out, "Interactive authentication required")
}

func TestRestartCommandsThatDoNotChange(t *testing.T) {
	t.Run("custom command wins", func(t *testing.T) {
		system := newRHELSystem(t)
		system.addUnit("nginx.service", "loaded", 0, system.sbin)
		settings.NginxSettings.RestartCmd = "service nginx restart"

		_, err := restart()

		require.NoError(t, err)
		assert.Equal(t, []string{"/bin/sh -c service nginx restart"}, system.commands)
	})

	t.Run("start-stop-daemon is preferred over systemd", func(t *testing.T) {
		system := newRHELSystem(t)
		system.programs["start-stop-daemon"] = true
		system.startNginx(unifiedNginxCgroup)
		system.addUnit("nginx.service", "loaded", os.Getpid(), system.sbin)
		pidPath := settings.NginxSettings.PIDPath

		_, err := restart()

		require.NoError(t, err)
		start := "start-stop-daemon --start --quiet --pidfile " + pidPath + " --exec " + system.sbin
		assert.Equal(t, []string{
			"start-stop-daemon --stop --quiet --oknodo --retry=TERM/30/KILL/5 --pidfile " + pidPath,
			start,
		}, system.commands)
		assert.Equal(t, start, DefaultRestartCommand())
	})

	t.Run("external container does not look at this machine", func(t *testing.T) {
		system := newRHELSystem(t)
		settings.NginxSettings.ContainerName = "nginx"

		assert.Contains(t, DefaultRestartCommand(), "start-stop-daemon --start")
		_, err := restart()

		require.NoError(t, err)
		require.NotEmpty(t, system.commands)
		for _, command := range system.commands {
			assert.NotContains(t, command, "systemctl")
		}
		assert.Contains(t, system.commands[len(system.commands)-1], "start-stop-daemon --start")
	})

	t.Run("SSH host uses its configured unit", func(t *testing.T) {
		system := newRHELSystem(t)
		settings.NginxSettings.HostMode = settings.HostModeSSH
		settings.NginxSettings.HostSystemdUnitName = "openresty.service"

		_, err := restart()

		require.NoError(t, err)
		assert.Equal(t, []string{"/bin/systemctl restart openresty.service"}, system.commands)
	})
}

func TestRestartCmdRequiredKeepsItsErrorCode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/nginx/reload", nil)

	(&ControlResult{stdErr: ErrRestartCmdRequired}).Resp(c)

	assert.JSONEq(t, `{"scope":"nginx","code":50004,"message":"`+ErrRestartCmdRequired.Error()+`"}`, recorder.Body.String())

	resetControlStateForTest(t)
	operation, err := startRestart("5f0b3a55-3b3d-4a3b-9b6b-5a4c4f0a3a10", func() (string, error) {
		return "", ErrRestartCmdRequired
	})
	require.NoError(t, err)
	snapshot := waitForControlOperationState(t, operation.ID, ControlOperationFailed)
	encoded, err := json.Marshal(snapshot)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"error":{"scope":"nginx","code":50004,`)
}
