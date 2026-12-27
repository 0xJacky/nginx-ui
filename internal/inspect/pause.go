package inspect

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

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
)

// pausedPath is the file next to the inspection database that holds the list.
func pausedPath() string {
	return filepath.Join(filepath.Dir(settings.InspectSettings.GetDatabasePath()), "inspect-paused.json")
}

// inspectedNames lists the files of a directory that have inspected servers.
func inspectedNames(dir string) []string {
	states, err := listStates(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, st := range states {
		if st.Inspected != "none" {
			names = append(names, st.Name)
		}
	}
	return names
}

// Pause takes the inspection log out of every site and stream, because
// nothing receives it while inspection is off, and remembers which ones had
// it for Resume. It adds to a list left by an earlier pause.
func Pause(ctx context.Context) error {
	sites, streams := inspectedNames("sites-available"), inspectedNames("streams-available")
	if len(sites) == 0 && len(streams) == 0 {
		return nil
	}
	list := readPaused()
	var errs []error
	take := func(names []string, apply applyFunc, into *[]string) {
		for _, name := range names {
			if err := apply(ctx, name, false); err != nil {
				errs = append(errs, err)
				continue
			}
			if !slices.Contains(*into, name) {
				*into = append(*into, name)
			}
		}
	}
	take(sites, applySite, &list.Sites)
	take(streams, applyStream, &list.Streams)
	if err := writePaused(list); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// Resume puts the inspection log back into the sites and streams Pause took
// it out of. A file that was deleted or renamed since is skipped.
func Resume(ctx context.Context) error {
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
// It runs after the receiver was started or stopped.
func EnabledChanged(ctx context.Context, enabled bool) {
	run, verb := Pause, "remove"
	if enabled {
		run, verb = Resume, "restore"
	}
	if err := run(ctx); err != nil {
		logger.Errorf("inspect: %s the inspection log of sites and streams: %v", verb, err)
	}
}

func readPaused() paused {
	var list paused
	if raw, err := os.ReadFile(pausedPath()); err == nil {
		_ = json.Unmarshal(raw, &list)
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
	return os.WriteFile(pausedPath(), raw, 0o600)
}
