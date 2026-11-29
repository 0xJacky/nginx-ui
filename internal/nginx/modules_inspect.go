package nginx

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/settings"
)

// TargetFilesystemMatchesNginx reports whether the nginx target filesystem
// (ReadFile, Lstat, Readlink, ...) shows the paths nginx itself opens. That
// holds for a local nginx and for an SSH host reached over SFTP. In external
// container mode and in mounted SSH mode it shows nginx-ui's own machine,
// where only the shared configuration directory belongs to nginx: a path such
// as /usr/lib/nginx/modules names a different directory there, or none.
func TargetFilesystemMatchesNginx() bool {
	switch settings.NginxSettings.ControlMode() {
	case settings.ControlModeExternalContainer:
		return false
	case settings.ControlModeHostViaSSH:
		return settings.NginxSettings.HostAccessMode == settings.HostAccessModeSFTP
	default:
		return true
	}
}

// ModulesEntryKind is the type of one entry below the modules directory.
type ModulesEntryKind int

const (
	ModulesEntryOther ModulesEntryKind = iota
	ModulesEntryFile
	ModulesEntryDir
	ModulesEntrySymlink
)

// ModulesEntry is one file below the modules directory, as the machine that
// runs nginx sees it.
type ModulesEntry struct {
	Kind ModulesEntryKind
	UID  int
	Perm os.FileMode
	// Target is the resolved target of a symlink, "" when it dangles.
	Target string
}

// ModulesInspection is what the machine that runs nginx reports about its
// modules directory: the directory's real path, the real path of every alias
// that was asked about, and every entry up to maxModulesInspectionDepth
// levels below the directory, keyed by real path. The directory itself is
// one of the entries.
type ModulesInspection struct {
	Dir     string
	Aliases map[string]string
	Entries map[string]ModulesEntry
}

// ErrModulesDirNotInspected is returned when the target reports no modules
// directory, because it does not exist or cannot be read.
var ErrModulesDirNotInspected = errors.New("nginx modules directory could not be inspected")

const (
	maxModulesInspectionEntries = 4096
	modulesInspectionTimeout    = 15 * time.Second
)

// modulesInspectionScript runs on the nginx target with the modules
// directory as $1 and the aliases after it, set by targetScript. It only uses tools that GNU,
// BusyBox and macOS all provide: readlink -f, find and stat, trying GNU's
// "stat -c" before BSD's "stat -f". Every line it prints that the parser
// reads starts with a tag and a tab, so stray output is ignored.
const modulesInspectionScript = `m=$(readlink -f -- "$1" 2>/dev/null) || exit 0
[ -d "$m" ] || exit 0
printf 'M\t%s\n' "$m"
shift
for a do
	r=$(readlink -f -- "$a" 2>/dev/null) && printf 'A\t%s\t%s\n' "$a" "$r"
done
st() { stat -c '%u %a %F' -- "$1" 2>/dev/null || stat -f '%u %Lp %HT' -- "$1" 2>/dev/null; }
find "$m" -maxdepth 3 2>/dev/null | while IFS= read -r p; do
	s=$(st "$p") || continue
	t=
	if [ -L "$p" ]; then t=$(readlink -f -- "$p" 2>/dev/null); fi
	printf 'E\t%s\t%s\t%s\n' "$p" "$s" "$t"
done
`

// InspectModulesDir asks the machine that runs nginx about its modules
// directory, through the same runner every nginx command uses. It exists for
// the control modes where TargetFilesystemMatchesNginx is false.
//
// The directory and every alias must be absolute paths free of NUL, CR and
// line feed; otherwise nothing is asked and ErrTargetScriptArgument is
// returned.
func InspectModulesDir(dir string, aliases []string) (ModulesInspection, error) {
	return InspectModulesDirVia(runTargetScript, dir, aliases)
}

// InspectModulesDirVia is InspectModulesDir with the script runner given.
func InspectModulesDirVia(run ScriptFunc, dir string, aliases []string) (ModulesInspection, error) {
	ctx, cancel := context.WithTimeout(context.Background(), modulesInspectionTimeout)
	defer cancel()

	script, err := targetScript(modulesInspectionScript, append([]string{dir}, aliases...))
	if err != nil {
		return ModulesInspection{}, err
	}
	out, err := run(ctx, script)
	if err != nil {
		return ModulesInspection{}, err
	}
	return parseModulesInspection(out)
}

func parseModulesInspection(out string) (ModulesInspection, error) {
	inspection := ModulesInspection{Aliases: map[string]string{}, Entries: map[string]ModulesEntry{}}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
		switch {
		case fields[0] == "M" && len(fields) == 2 && inspection.Dir == "":
			inspection.Dir = fields[1]
		case fields[0] == "A" && len(fields) == 3:
			inspection.Aliases[fields[1]] = fields[2]
		case fields[0] == "E" && len(fields) == 4 && len(inspection.Entries) < maxModulesInspectionEntries:
			if entry, ok := parseModulesEntry(fields[2], fields[3]); ok {
				inspection.Entries[fields[1]] = entry
			}
		}
	}
	if inspection.Dir == "" {
		return ModulesInspection{}, ErrModulesDirNotInspected
	}
	return inspection, nil
}

// parseModulesEntry reads "<uid> <octal mode> <type>", where the type is
// GNU's %F ("regular file", "directory", "symbolic link", ...) or BSD's %HT
// ("Regular File", "Directory", "Symbolic Link", ...).
func parseModulesEntry(stat, target string) (ModulesEntry, bool) {
	parts := strings.SplitN(stat, " ", 3)
	if len(parts) != 3 {
		return ModulesEntry{}, false
	}
	uid, err := strconv.Atoi(parts[0])
	if err != nil {
		return ModulesEntry{}, false
	}
	perm, err := strconv.ParseUint(parts[1], 8, 32)
	if err != nil {
		return ModulesEntry{}, false
	}

	entry := ModulesEntry{UID: uid, Perm: os.FileMode(perm) & os.ModePerm, Target: target}
	switch kind := strings.ToLower(parts[2]); {
	case strings.HasPrefix(kind, "regular"):
		entry.Kind = ModulesEntryFile
	case kind == "directory":
		entry.Kind = ModulesEntryDir
	case kind == "symbolic link":
		entry.Kind = ModulesEntrySymlink
	}
	return entry, true
}
