package nginx

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// targetScriptArguments reads back the arguments targetScript put into
// script.
func targetScriptArguments(t *testing.T, script string) []string {
	t.Helper()
	open := "<<'" + targetScriptArgumentsEnd + "'\n"
	start := strings.Index(script, open)
	if start < 0 {
		t.Fatalf("script carries no arguments:\n%s", script)
	}
	body := script[start+len(open):]
	end := strings.Index(body, targetScriptArgumentsEnd+"\n")
	if end < 0 {
		t.Fatalf("script arguments are not closed:\n%s", script)
	}
	if end == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(body[:end], "\n"), "\n")
}

// Whatever POSIX shell /bin/sh is on the target, the arguments come back
// byte for byte, and nothing in them runs.
func TestTargetScriptCarriesArgumentsAsData(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("target scripts run on a POSIX shell")
	}
	marker := t.TempDir() + "/pwned"
	args := []string{
		"/plain",
		"/" + targetScriptArgumentsEnd,
		"/x;touch " + marker + ";#",
		"/$(touch " + marker + ")",
		"/`touch " + marker + "`",
		`/a'b"c\d`,
		`/a\`,
		"/b;touch " + marker + " #",
		"/!touch " + marker,
		"/ lead and trail ",
		"/tab\there",
		"/*?[",
		"/-n",
	}
	script, err := targetScript(`for p do printf '[%s]\n' "$p"; done`+"\n", args)
	if err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	for _, arg := range args {
		want.WriteString("[" + arg + "]\n")
	}

	for _, shell := range []string{"sh", "dash", "bash", "ksh", "busybox"} {
		t.Run(shell, func(t *testing.T) {
			path, err := exec.LookPath(shell)
			if err != nil {
				t.Skipf("%s is not installed", shell)
			}
			argv := []string{"-s"}
			if shell == "busybox" {
				argv = []string{"sh", "-s"}
			}
			cmd := exec.Command(path, argv...)
			cmd.Stdin = strings.NewReader(script)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			if string(out) != want.String() {
				t.Fatalf("arguments came back as\n%s\nwant\n%s", out, want.String())
			}
			if _, err := os.Lstat(marker); err == nil {
				t.Fatal("an argument was run as a command")
			}
		})
	}
}

// An argument the here-document could not carry unambiguously is refused
// before anything is sent.
func TestTargetScriptRefusesAmbiguousArguments(t *testing.T) {
	for _, arg := range []string{
		"",
		"relative",
		targetScriptArgumentsEnd,
		"/a\nb",
		"/a\rb",
		"/a\x00b",
	} {
		if _, err := targetScript("", []string{"/ok", arg}); !errors.Is(err, ErrTargetScriptArgument) {
			t.Errorf("targetScript accepted %q: %v", arg, err)
		}
	}
}

// A runner that cannot run scripts fails the report instead of having a
// command line carry the script.
func TestRunTargetScriptNeedsAScriptRunner(t *testing.T) {
	originalResolve := resolveRunner
	t.Cleanup(func() { resolveRunner = originalResolve })
	runner := &countingVRunner{}
	resolveRunner = func() Runner { return runner }

	if _, err := runTargetScript(context.Background(), "true\n"); !errors.Is(err, ErrTargetScriptUnsupported) {
		t.Fatalf("err = %v, want ErrTargetScriptUnsupported", err)
	}
	if runner.calls.Load() != 0 {
		t.Fatal("the script went to Exec")
	}
}

// Every runner of a control mode runs scripts.
func TestControlModeRunnersRunScripts(t *testing.T) {
	for _, runner := range []Runner{&localRunner{}, &dockerRunner{}, &sshRunner{}} {
		if _, ok := runner.(scriptRunner); !ok {
			t.Errorf("%T cannot run target scripts", runner)
		}
	}
	if !slices.Equal(sshScriptCommand, []string{"/bin/sh", "-s"}) {
		t.Fatalf("sshScriptCommand = %q", sshScriptCommand)
	}
}
