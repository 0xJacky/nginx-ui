package nginx

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/settings"
)

// The host facts the local restart depends on. They are variables so tests can
// describe another system.
var (
	lookPath = exec.LookPath
	// systemdRuntimeDir exists only while systemd is the running init system,
	// which is what sd_booted(3) checks.
	systemdRuntimeDir = "/run/systemd/system"
	procDir           = "/proc"
)

// unitQueryTimeout bounds the question which systemd unit runs nginx. The
// settings page asks it too, so a hung systemd must not block that page.
const unitQueryTimeout = 5 * time.Second

// hasStartStopDaemon reports whether the Debian tool the built-in restart uses
// is installed. RHEL-like systems do not have it.
func hasStartStopDaemon() bool {
	_, err := lookPath("start-stop-daemon")
	return err == nil
}

// restartWithoutStartStopDaemon restarts a local nginx through the systemd unit
// that manages it. Without such a unit it leaves nginx alone, because nothing
// is known to start it again.
func restartWithoutStartStopDaemon(ctx context.Context) (stdOut string, stdErr error) {
	service := findLocalSystemdService(ctx)
	if service == nil {
		if GetSbinPath() == "" && !IsRunning() {
			return execCommandContext(ctx, "nginx")
		}
		return "", ErrRestartCmdRequired
	}

	// systemctl stops nginx before it starts it, so a broken configuration
	// would leave nginx stopped.
	stdOut, stdErr = testConfigContext(ctx)
	if (&ControlResult{stdOut: stdOut, stdErr: stdErr}).IsError() {
		return stdOut, stdErr
	}

	runner := resolveRunner()
	name, args, err := service.restartCommand(runner)
	if err != nil {
		return "", err
	}
	return runner.Exec(ctx, name, args...)
}

// findLocalSystemdService returns the systemd unit that manages the nginx of
// this machine, or nil when there is none. A unit counts only if it starts the
// nginx binary Nginx UI controls and its main process is the master the PID file
// names, or neither runs. Restarting the unit of an nginx that something
// else started would start a second one, which fails on the used ports.
func findLocalSystemdService(ctx context.Context) *systemdService {
	runner := resolveRunner()
	if runner.GOOS() != "linux" {
		return nil
	}
	if info, err := os.Stat(systemdRuntimeDir); err != nil || !info.IsDir() {
		return nil
	}
	systemctl, err := lookPath("systemctl")
	if err != nil {
		return nil
	}

	unit := settings.DefaultHostSystemdUnitName
	masterPID := 0
	if IsRunning() {
		if masterPID = readPID(GetPIDPath()); masterPID == 0 {
			return nil
		}
		if owner := unitOfProcess(masterPID); owner != "" {
			unit = owner
		}
	}

	ctx, cancel := context.WithTimeout(ctx, unitQueryTimeout)
	defer cancel()
	out, err := runner.Exec(ctx, systemctl, "show", "--property=LoadState,MainPID,ExecStart", unit)
	if err != nil {
		return nil
	}
	state := parseUnitState(out)
	if !state.loaded || !state.startsBinary(GetSbinPath()) {
		return nil
	}
	// Both are 0 when nginx is stopped. A unit that runs while the PID file says
	// otherwise means the PID path is wrong. Nginx UI then takes every reload for
	// a start, and a restart here would drop connections on each saved change.
	if state.mainPID != masterPID {
		return nil
	}
	return &systemdService{systemctl: systemctl, unit: unit}
}

// unitState is the part of `systemctl show` that tells whether a unit manages
// nginx.
type unitState struct {
	loaded   bool
	mainPID  int
	binaries []string
}

// parseUnitState reads the Key=Value lines of `systemctl show`. ExecStart has
// one line per command, as in
// ExecStart={ path=/usr/sbin/nginx ; argv[]=/usr/sbin/nginx ; ... }.
func parseUnitState(out string) (state unitState) {
	for line := range strings.Lines(out) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "LoadState":
			state.loaded = value == "loaded"
		case "MainPID":
			state.mainPID, _ = strconv.Atoi(value)
		case "ExecStart":
			if _, rest, ok := strings.Cut(value, "path="); ok {
				binary, _, _ := strings.Cut(rest, " ;")
				state.binaries = append(state.binaries, strings.TrimSpace(binary))
			}
		}
	}
	return state
}

// startsBinary compares files instead of names, because /usr/sbin and the
// nginx binary itself can be symbolic links.
func (s unitState) startsBinary(sbin string) bool {
	want, err := os.Stat(sbin)
	if err != nil {
		return false
	}
	for _, binary := range s.binaries {
		if got, err := os.Stat(binary); err == nil && os.SameFile(want, got) {
			return true
		}
	}
	return false
}

// unitOfProcess returns the systemd service whose control group holds pid, or
// "" when the process does not belong to a service.
func unitOfProcess(pid int) string {
	content, err := os.ReadFile(filepath.Join(procDir, strconv.Itoa(pid), "cgroup"))
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(content)) {
		// hierarchy-ID:controller-list:cgroup-path. systemd tracks units in the
		// unified hierarchy (no controllers) or in the named one of cgroup v1.
		fields := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(fields) != 3 || (fields[1] != "" && fields[1] != "name=systemd") {
			continue
		}
		elements := strings.Split(fields[2], "/")
		for i := len(elements) - 1; i >= 0; i-- {
			if strings.HasSuffix(elements[i], ".service") {
				return elements[i]
			}
		}
	}
	return ""
}

// DefaultRestartCommand describes what an empty RestartCmd runs, for display.
// It is "" when a restart needs RestartCmd to be set.
func DefaultRestartCommand() string {
	if settings.NginxSettings.ControlMode() == settings.ControlModeLocal && !hasStartStopDaemon() {
		service := findLocalSystemdService(context.Background())
		if service == nil {
			return ""
		}
		name, args, err := service.restartCommand(resolveRunner())
		if err != nil {
			return ""
		}
		return strings.Join(append([]string{name}, args...), " ")
	}

	pidPath := GetPIDPath()
	if daemon := GetSbinPath(); daemon != "" {
		return "start-stop-daemon --start --quiet --pidfile " + pidPath + " --exec " + daemon
	}
	return "start-stop-daemon --stop --quiet --oknodo --retry=TERM/30/KILL/5 --pidfile " + pidPath + " && nginx"
}
