package inspect

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
)

func TestPauseAndResume(t *testing.T) {
	previous := *settings.InspectSettings
	oldSite, oldStream, oldList, oldUninstall := applySite, applyStream, listStates, uninstallFormats
	t.Cleanup(func() {
		*settings.InspectSettings = previous
		applySite, applyStream, listStates, uninstallFormats = oldSite, oldStream, oldList, oldUninstall
	})
	settings.InspectSettings.DatabasePath = filepath.Join(t.TempDir(), "inspect.db")
	uninstalled := 0
	uninstallFormats = func() error { uninstalled++; return nil }

	inspected := map[string]map[string]bool{
		"sites-available":   {"a.conf": true, "b.conf": true, "c.conf": false},
		"streams-available": {"s.conf": true},
	}
	listStates = func(dir string) ([]FileState, error) {
		var out []FileState
		for name, on := range inspected[dir] {
			state := "none"
			if on {
				state = "all"
			}
			out = append(out, FileState{Name: name, Inspected: state})
		}
		return out, nil
	}
	fake := func(dir string) applyFunc {
		return func(_ context.Context, name string, enable bool) error {
			if _, ok := inspected[dir][name]; !ok {
				return os.ErrNotExist
			}
			inspected[dir][name] = enable
			return nil
		}
	}
	applySite, applyStream = fake("sites-available"), fake("streams-available")

	ctx := context.Background()
	if err := Pause(ctx); err != nil {
		t.Fatal(err)
	}
	for dir, files := range inspected {
		for name, on := range files {
			if on {
				t.Fatalf("%s/%s still inspected", dir, name)
			}
		}
	}
	if uninstalled != 1 {
		t.Fatalf("the log formats are removed once, got %d", uninstalled)
	}
	list := readPaused()
	slices.Sort(list.Sites)
	if !slices.Equal(list.Sites, []string{"a.conf", "b.conf"}) || !slices.Equal(list.Streams, []string{"s.conf"}) {
		t.Fatalf("paused = %+v", list)
	}

	// A site deleted while paused is skipped.
	delete(inspected["sites-available"], "b.conf")
	if err := Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if !inspected["sites-available"]["a.conf"] || inspected["sites-available"]["c.conf"] || !inspected["streams-available"]["s.conf"] {
		t.Fatalf("resumed = %+v", inspected)
	}
	if _, err := os.Stat(pausedPath()); !os.IsNotExist(err) {
		t.Fatal("the list is removed once resumed")
	}
	// Nothing to pause leaves no list behind.
	for _, files := range inspected {
		for name := range files {
			files[name] = false
		}
	}
	if err := Pause(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pausedPath()); !os.IsNotExist(err) {
		t.Fatal("no list without inspected files")
	}

	// A site that fails to resume stays on the list for the next try.
	inspected["sites-available"]["a.conf"] = true
	inspected["streams-available"]["s.conf"] = true
	if err := Pause(ctx); err != nil {
		t.Fatal(err)
	}
	working := applyStream
	applyStream = func(context.Context, string, bool) error { return errors.New("nginx -t failed") }
	if err := Resume(ctx); err == nil {
		t.Fatal("the failed stream is reported")
	}
	if list := readPaused(); len(list.Sites) != 0 || !slices.Equal(list.Streams, []string{"s.conf"}) {
		t.Fatalf("left = %+v", list)
	}
	applyStream = working
	if err := Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if !inspected["streams-available"]["s.conf"] {
		t.Fatal("the stream is resumed on the next try")
	}
	if _, err := os.Stat(pausedPath()); !os.IsNotExist(err) {
		t.Fatal("the list is removed once all resumed")
	}
}

func TestApplyRefusesWhileInspectionIsOff(t *testing.T) {
	previous := *settings.InspectSettings
	t.Cleanup(func() { *settings.InspectSettings = previous })
	settings.InspectSettings.Enabled = false
	ctx := context.Background()
	if err := ApplySite(ctx, "a.conf", true); err != ErrDisabled {
		t.Fatalf("site: %v", err)
	}
	if err := ApplyStream(ctx, "s.conf", true); err != ErrDisabled {
		t.Fatalf("stream: %v", err)
	}
}

func TestSynced(t *testing.T) {
	for _, c := range []struct {
		name  string
		ns    *model.Namespace
		nodes []uint64
		want  bool
	}{
		{"local", nil, nil, false},
		{"own nodes", nil, []uint64{1}, true},
		{"namespace nodes", &model.Namespace{SyncNodeIds: []uint64{2}}, nil, true},
		{"remote deploy", &model.Namespace{DeployMode: model.DeployModeRemote}, nil, true},
		{"plain namespace", &model.Namespace{}, nil, false},
	} {
		if got := synced(c.ns, c.nodes); got != c.want {
			t.Errorf("%s: synced = %v", c.name, got)
		}
	}
}

func TestPauseRemembersBeforeItTakesOut(t *testing.T) {
	previous := *settings.InspectSettings
	oldSite, oldList := applySite, listStates
	t.Cleanup(func() {
		*settings.InspectSettings = previous
		applySite, listStates = oldSite, oldList
	})
	settings.InspectSettings.DatabasePath = filepath.Join(t.TempDir(), "inspect.db")
	listStates = func(dir string) ([]FileState, error) {
		if dir != "sites-available" {
			return nil, nil
		}
		return []FileState{{Name: "a.conf", Inspected: "all"}, {Name: "b.conf", Inspected: "some"}}, nil
	}
	calls := 0
	applySite = func(context.Context, string, bool) error {
		calls++
		// Nginx UI could stop here.
		if list := readPaused(); !slices.Equal(list.Sites, []string{"a.conf", "b.conf"}) {
			t.Fatalf("not remembered yet: %+v", list)
		}
		return nil
	}

	// A change that was undone meanwhile does nothing.
	settings.InspectSettings.Enabled = true
	EnabledChanged(context.Background(), false)
	if calls != 0 {
		t.Fatal("paused although inspection is on again")
	}
	settings.InspectSettings.Enabled = false
	EnabledChanged(context.Background(), false)
	if calls != 2 {
		t.Fatalf("%d sites paused", calls)
	}
}

func TestRetargetFollowsTheListenAddress(t *testing.T) {
	previous := *settings.InspectSettings
	oldSite, oldStream, oldList := applySite, applyStream, listStates
	t.Cleanup(func() {
		*settings.InspectSettings = previous
		applySite, applyStream, listStates = oldSite, oldStream, oldList
	})
	cfg := settings.InspectSettings
	cfg.DatabasePath = filepath.Join(t.TempDir(), "inspect.db")
	cfg.ListenAddress = "127.0.0.1:5000"
	listStates = func(dir string) ([]FileState, error) {
		return []FileState{
			{Name: dir + "/old", targets: []string{SyslogTarget("127.0.0.1:5000")}},
			{Name: dir + "/by-hand", targets: []string{SyslogTarget("nginx-ui:5000")}},
			{Name: dir + "/none"},
		}, nil
	}
	var moved []string
	var failure error
	record := func(ctx context.Context, name string, _ bool) error {
		if from, _ := ctx.Value(movedFrom{}).([]string); !slices.Contains(from, SyslogTarget("127.0.0.1:5000")) {
			t.Errorf("%s is moved from %v", name, from)
		}
		moved = append(moved, name)
		return failure
	}
	applySite, applyStream = record, record
	run := func() []string {
		moved = nil
		_ = Retarget(context.Background())
		return moved
	}

	// Turning a site on writes the address, with no start in between.
	rememberAddress(SendAddress())
	if got := run(); len(got) != 0 {
		t.Fatalf("moved without a change: %v", got)
	}
	// A change that could not reach every file is followed by another.
	rememberAddress("127.0.0.1:6000")
	cfg.ListenAddress = "127.0.0.1:51400"
	want := []string{"sites-available/old", "streams-available/old"}
	failure = errors.New("nginx -t failed")
	if got := run(); !slices.Equal(got, want) {
		t.Fatalf("moved = %v", got)
	}
	failure = nil
	if got := run(); !slices.Equal(got, want) {
		t.Fatalf("a failure is not tried again: %v", got)
	}
	if got := run(); len(got) != 0 {
		t.Fatalf("moved again: %v", got)
	}
}

func TestApplyNeedsTheReceiver(t *testing.T) {
	previous, old := *settings.InspectSettings, listening
	t.Cleanup(func() { *settings.InspectSettings, listening = previous, old })
	settings.InspectSettings.Enabled = true
	listening = func() bool { return false }
	if err := ApplySite(context.Background(), "a.conf", true); err != ErrNotListening {
		t.Fatalf("site: %v", err)
	}
	if err := ApplyStream(context.Background(), "s.conf", true); err != ErrNotListening {
		t.Fatalf("stream: %v", err)
	}
}

// The formats stay while a site still names them.
func TestPauseKeepsTheFormatsWhenASiteFails(t *testing.T) {
	previous := *settings.InspectSettings
	oldSite, oldList, oldUninstall := applySite, listStates, uninstallFormats
	t.Cleanup(func() {
		*settings.InspectSettings = previous
		applySite, listStates, uninstallFormats = oldSite, oldList, oldUninstall
	})
	settings.InspectSettings.DatabasePath = filepath.Join(t.TempDir(), "inspect.db")
	listStates = func(dir string) ([]FileState, error) {
		if dir == "sites-available" {
			return []FileState{{Name: "a.conf", Inspected: "all"}}, nil
		}
		return nil, nil
	}
	applySite = func(context.Context, string, bool) error { return errors.New("nginx -t failed") }
	uninstallFormats = func() error { t.Fatal("removed formats in use"); return nil }
	if err := Pause(context.Background()); err == nil {
		t.Fatal("the failure is reported")
	}
}
