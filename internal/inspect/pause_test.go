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
	oldSite, oldStream, oldList := applySite, applyStream, listStates
	t.Cleanup(func() {
		*settings.InspectSettings = previous
		applySite, applyStream, listStates = oldSite, oldStream, oldList
	})
	settings.InspectSettings.DatabasePath = filepath.Join(t.TempDir(), "inspect.db")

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
