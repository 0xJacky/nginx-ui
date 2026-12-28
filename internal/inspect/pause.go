package inspect

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy/logger"
)

// ErrDisabled refuses to turn inspection on for a site or stream while
// inspection is off: nginx would send to a port nobody listens on, and log an
// error for every request.
var ErrDisabled = errors.New("inspect: inspection is turned off in the settings")

// paused lists the sites and streams whose inspection was taken out when
// inspection was turned off, so that turning it on again puts it back.
type paused struct {
	Sites   []string `json:"sites"`
	Streams []string `json:"streams"`
}

// applyFunc turns inspection on or off for one site or stream.
type applyFunc func(ctx context.Context, name string, enable bool) error

// Seams for tests.
var (
	applySite          applyFunc = ApplySite
	applyStream        applyFunc = ApplyStream
	listStates                   = States
	purgeExpiredBlocks           = PurgeExpiredBlocks
	uninstallFormats             = uninstall
)

// switching keeps a pause and a resume from running at the same time, as two
// quick changes of the settings would.
var switching sync.Mutex

// pausedPath is the file next to the inspection database that holds the list.
func pausedPath() string {
	return filepath.Join(filepath.Dir(settings.InspectSettings.GetDatabasePath()), "inspect-paused.json")
}

// inspectedNames lists the files of a directory that have inspected servers.
func inspectedNames(dir string) []string {
	return namesOf(dir, func(st FileState) bool { return st.Inspected != "none" })
}

func namesOf(dir string, want func(FileState) bool) []string {
	states, err := listStates(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, st := range states {
		if want(st) {
			names = append(names, st.Name)
		}
	}
	return names
}

// addressPath is the file next to the inspection database that lists the
// addresses inspected files were made to send to.
func addressPath() string {
	return filepath.Join(filepath.Dir(settings.InspectSettings.GetDatabasePath()), "inspect-address")
}

var addressMu sync.Mutex

func readAddresses() []string {
	raw, err := os.ReadFile(addressPath())
	if err != nil {
		return nil
	}
	return strings.Fields(string(raw))
}

// rememberAddress notes that a file was made to send to address.
func rememberAddress(address string) {
	addressMu.Lock()
	defer addressMu.Unlock()
	known := readAddresses()
	if slices.Contains(known, address) {
		return
	}
	if err := writeAddresses(append(known, address)); err != nil {
		logger.Warn("inspect: remember the listen address:", err)
	}
}

func writeAddresses(addresses []string) error {
	return writeAside(addressPath(), []byte(strings.Join(addresses, "\n")+"\n"))
}

// writeAside writes a file under another name and renames it, so that a stop
// never leaves half of it.
func writeAside(path string, content []byte) error {
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, content, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

// Retarget points the inspected sites and streams to the address the receiver
// listens on now. ListenAddress can only be changed in app.ini, so this runs
// on start: they would send to the old address for good otherwise. Only logs
// that send to an address Nginx UI wrote are moved, since a person can have
// pointed others elsewhere, such as to the name of a container.
func Retarget(ctx context.Context) error {
	switching.Lock()
	defer switching.Unlock()
	now := SendAddress()
	addressMu.Lock()
	known := readAddresses()
	addressMu.Unlock()
	var from []string
	for _, address := range known {
		if address != now {
			from = append(from, SyslogTarget(address))
		}
	}
	if len(from) == 0 {
		return nil
	}
	stale := func(st FileState) bool {
		return slices.ContainsFunc(st.targets, func(target string) bool { return slices.Contains(from, target) })
	}
	moving := context.WithValue(ctx, movedFrom{}, from)
	var errs []error
	for _, name := range namesOf("sites-available", stale) {
		errs = append(errs, applySite(moving, name, true))
	}
	for _, name := range namesOf("streams-available", stale) {
		errs = append(errs, applyStream(moving, name, true))
	}
	if err := errors.Join(errs...); err != nil {
		// The old addresses stay known, so the next start tries again.
		return err
	}
	addressMu.Lock()
	defer addressMu.Unlock()
	return writeAddresses([]string{now})
}

// Pause takes the inspection log out of every site and stream, because
// nothing receives it while inspection is off, and remembers which ones had
// it for Resume. It adds to a list left by an earlier pause. The log formats
// go too, so that nothing of inspection stays in the nginx configuration.
func Pause(ctx context.Context) error {
	switching.Lock()
	defer switching.Unlock()
	return pause(ctx)
}

func pause(ctx context.Context) error {
	sites, streams := inspectedNames("sites-available"), inspectedNames("streams-available")
	if len(sites) == 0 && len(streams) == 0 {
		return uninstallFormats()
	}
	list := readPaused()
	remember := func(names []string, into *[]string) {
		for _, name := range names {
			if !slices.Contains(*into, name) {
				*into = append(*into, name)
			}
		}
	}
	remember(sites, &list.Sites)
	remember(streams, &list.Streams)
	var errs []error
	// The list is written first: a stop halfway would lose the ones taken out
	// already. One that can not be taken out stays on it, which does no harm:
	// Resume leaves a site alone that is still inspected.
	if err := writePaused(list); err != nil {
		logger.Errorf("inspect: these are not remembered, turn their inspection on by hand later: sites %q, streams %q", sites, streams)
		errs = append(errs, err)
	}
	for _, name := range sites {
		errs = append(errs, applySite(ctx, name, false))
	}
	for _, name := range streams {
		errs = append(errs, applyStream(ctx, name, false))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return uninstallFormats()
}

// Resume puts the inspection log back into the sites and streams Pause took
// it out of. A file that was deleted or renamed since is skipped.
func Resume(ctx context.Context) error {
	switching.Lock()
	defer switching.Unlock()
	return resume(ctx)
}

func resume(ctx context.Context) error {
	list := readPaused()
	if len(list.Sites) == 0 && len(list.Streams) == 0 {
		return nil
	}
	var errs []error
	// The ones that fail stay on the list, so that the next start or the
	// next time inspection is turned on tries them again.
	put := func(names []string, apply applyFunc) []string {
		var failed []string
		for _, name := range names {
			if err := apply(ctx, name, true); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
				failed = append(failed, name)
			}
		}
		return failed
	}
	left := paused{Sites: put(list.Sites, applySite), Streams: put(list.Streams, applyStream)}
	if len(left.Sites) > 0 || len(left.Streams) > 0 {
		if err := writePaused(left); err != nil {
			errs = append(errs, err)
		}
	} else if err := os.Remove(pausedPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// EnabledChanged follows inspection being turned on or off in the settings.
// It does nothing when the settings changed again meanwhile: the later change
// follows with a call of its own.
func EnabledChanged(ctx context.Context, enabled bool) {
	switching.Lock()
	defer switching.Unlock()
	if settings.InspectSettings.Enabled != enabled {
		return
	}
	run, verb := pause, "remove"
	if enabled {
		run, verb = resume, "restore"
	}
	if err := run(ctx); err != nil {
		logger.Errorf("inspect: %s the inspection log of sites and streams: %v", verb, err)
	}
}

func readPaused() paused {
	var list paused
	if raw, err := os.ReadFile(pausedPath()); err == nil {
		if err := json.Unmarshal(raw, &list); err != nil {
			logger.Warn("inspect: read the list of paused sites:", err)
		}
	}
	return list
}

func writePaused(list paused) error {
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(pausedPath()), 0o755); err != nil {
		return err
	}
	return writeAside(pausedPath(), raw)
}
