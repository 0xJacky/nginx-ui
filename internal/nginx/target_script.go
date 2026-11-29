package nginx

import (
	"context"
	"errors"
	"strings"
)

// ScriptFunc runs a POSIX sh script on the machine that runs nginx and
// returns its combined output.
type ScriptFunc func(ctx context.Context, script string) (string, error)

// scriptRunner is a Runner that can run a POSIX sh script without putting it
// on a command line any other shell parses.
type scriptRunner interface {
	RunScript(ctx context.Context, script string) (string, error)
}

// ErrTargetScriptUnsupported is returned when the active runner cannot run a
// script on the target.
var ErrTargetScriptUnsupported = errors.New("the nginx target cannot run scripts")

// ErrTargetScriptArgument is returned for an argument that cannot be passed
// to a target script unambiguously.
var ErrTargetScriptArgument = errors.New("argument cannot be passed to the nginx target")

// runTargetScript runs script through the runner of the current control
// mode. A runner that cannot run scripts fails, rather than falling back to
// a command line some shell would have to parse.
func runTargetScript(ctx context.Context, script string) (string, error) {
	runner, ok := resolveRunner().(scriptRunner)
	if !ok {
		return "", ErrTargetScriptUnsupported
	}
	return runner.RunScript(ctx, script)
}

// targetScriptArgumentsEnd closes the here-document that carries a script's
// arguments. Every argument starts with "/", so none can be read as it.
const targetScriptArgumentsEnd = "NGINX_UI_ARGUMENTS_END"

// targetScript prepends to body a prologue that sets the positional
// parameters to args, one per line of a quoted here-document, read with
// `IFS= read -r`. Nothing in a quoted here-document is expanded, so the
// arguments are data for that read alone and never shell syntax: not for
// the /bin/sh that runs the script, and not for the login shell sshd starts
// it from, since the script itself reaches the target on stdin.
//
// Each argument must be an absolute path free of NUL, CR and line feed; any
// other is refused with ErrTargetScriptArgument.
func targetScript(body string, args []string) (string, error) {
	var b strings.Builder
	b.WriteString("set --\nwhile IFS= read -r a; do set -- \"$@\" \"$a\"; done <<'" + targetScriptArgumentsEnd + "'\n")
	for _, arg := range args {
		if !isTargetScriptArgument(arg) {
			return "", ErrTargetScriptArgument
		}
		b.WriteString(arg)
		b.WriteByte('\n')
	}
	b.WriteString(targetScriptArgumentsEnd + "\n")
	b.WriteString(body)
	return b.String(), nil
}

// isTargetScriptArgument reports an argument targetScript can carry: an
// absolute path without NUL, CR or line feed.
func isTargetScriptArgument(arg string) bool {
	return strings.HasPrefix(arg, "/") && !strings.ContainsAny(arg, "\x00\r\n")
}
