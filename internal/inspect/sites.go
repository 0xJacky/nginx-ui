package inspect

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sort"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/clustersync"
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy/logger"
	"gorm.io/gorm"
)

// Apply errors.
var (
	// ErrNotListening refuses to inspect a file while nothing receives what
	// nginx would send.
	ErrNotListening   = errors.New("inspect: traffic inspection is not running, see its status")
	ErrNoStreamModule = errors.New("inspect: nginx has no stream module")
)

// SendAddress is where nginx sends to: the listen address, with a loopback
// host when the receiver listens on every address.
func SendAddress() string {
	address := settings.InspectSettings.GetListenAddress()
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return address
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		return net.JoinHostPort("127.0.0.1", port)
	}
	return address
}

// formatFile returns the format file of a block and its content for the
// running nginx and the current settings.
func formatFile(block string) (string, string, error) {
	caps := DetectCapabilities()
	cfg := settings.InspectSettings
	switch block {
	case "stream":
		if !caps.Stream {
			return "", "", ErrNoStreamModule
		}
		return StreamFile, StreamFormat(caps), nil
	default:
		return HTTPFormatFile, HTTPFormat(caps, FormatOptions{Headers: cfg.CaptureHeaders, RequestBody: cfg.CaptureRequestBody}), nil
	}
}

// formatContent is the file that holds a log format.
func formatContent(format string) []byte {
	return []byte(config.GeneratedHeader + "\n# Traffic inspection, see the inspect section of the settings.\n" + format + "\n")
}

// EnsureInstalled writes the log format of a block, http or stream, and
// includes it in nginx.conf. Each step is tested and put back when nginx
// rejects it.
func EnsureInstalled(block string) error {
	file, format, err := formatFile(block)
	if err != nil {
		return err
	}
	var w config.GeneratedWriter
	if _, err := w.Apply(filepath.Join(nginx.GetConfPath(), file), formatContent(format)); err != nil {
		return err
	}
	_, err = w.Edit(nginx.GetConfEntryPath(), func(current string) (string, error) {
		updated, _, err := InstallIncludes(current, block, file)
		return updated, err
	})
	return err
}

func inheritedFile(block string) string {
	if block == "stream" {
		return StreamInheritedFile
	}
	return HTTPInheritedFile
}

func ensureInheritedFile(block string) error {
	logs, err := inheritedLogs(block)
	if err != nil {
		return err
	}
	content := config.GeneratedHeader + "\n" + strings.Join(logs, "\n") + "\n"
	var w config.GeneratedWriter
	_, err = w.Apply(filepath.Join(nginx.GetConfPath(), inheritedFile(block)), []byte(content))
	return err
}

// uninstall takes the log formats and their includes out of the nginx
// configuration once no site or stream is inspected any more. A log a person
// wrote elsewhere can still name a format: nginx then refuses the change, the
// file is put back and everything stays.
func uninstall() error {
	if !installed() {
		return nil
	}
	var w config.GeneratedWriter
	// Not errors.As: when putting the file back failed as well, that is joined to
	// the refusal and has to be reported.
	inUse := func(err error) bool {
		if _, refused := err.(*config.TestError); !refused {
			return false
		}
		logger.Info("inspect: the log formats stay in the nginx configuration:", err)
		return true
	}
	_, err := w.Edit(nginx.GetConfEntryPath(), func(current string) (string, error) {
		updated, _, err := RemoveIncludes(current)
		return updated, err
	})
	if err != nil {
		if inUse(err) {
			return nil
		}
		return err
	}
	for _, file := range []string{HTTPFormatFile, StreamFile, HTTPInheritedFile, StreamInheritedFile} {
		if _, err := w.Remove(filepath.Join(nginx.GetConfPath(), file)); err != nil && !inUse(err) {
			return err
		}
	}
	// Fails when a person put a file of their own there, which stays.
	_ = nginx.Remove(nginx.GetConfPath(DirName))
	return nil
}

// RefreshFormats writes the log formats that are installed again, so that a
// change of the captured headers or body reaches nginx. A block whose format
// was never installed is left alone.
func RefreshFormats() error {
	var errs []error
	for _, block := range []string{"http", "stream"} {
		file, format, err := formatFile(block)
		if err != nil {
			continue
		}
		path := filepath.Join(nginx.GetConfPath(), file)
		if _, err := nginx.ReadFile(path); err != nil {
			continue
		}
		var w config.GeneratedWriter
		if _, err := w.Apply(path, formatContent(format)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// listening reports whether the receiver runs.
var listening = func() bool {
	svc := Current()
	return svc != nil && svc.Store != nil
}

// movedFrom is the context key of the syslog targets an inspected file is moved
// away from, see Retarget.
type movedFrom struct{}

// installed reports whether a log format was ever written. Without one no site
// or stream can be inspected, since nginx refuses a log that names an unknown
// format.
func installed() bool {
	for _, file := range []string{HTTPFormatFile, StreamFile} {
		if exists, err := nginx.Exists(filepath.Join(nginx.GetConfPath(), file)); exists || err != nil {
			return true
		}
	}
	return false
}

// inheritedLogs reads what servers of a block inherit from nginx.conf.
func inheritedLogs(block string) ([]string, error) {
	raw, err := nginx.ReadFile(nginx.GetConfEntryPath())
	if err != nil {
		return nil, err
	}
	confDir := nginx.GetConfPath()
	read := func(pattern string) []string {
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(confDir, pattern)
		}
		matches, _ := nginx.Glob(pattern)
		var contents []string
		for _, m := range matches {
			if b, err := nginx.ReadFile(m); err == nil {
				contents = append(contents, string(b))
			}
		}
		return contents
	}
	return Inherited(string(raw), block, read, nginx.GetAccessLogPath())
}

// transform reads a file and returns it with inspection turned on or off.
func transform(ctx context.Context, path, block, format string, enable, replicated bool) (string, bool, error) {
	raw, err := nginx.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	if from, ok := ctx.Value(movedFrom{}).([]string); ok {
		return retarget(string(raw), from, SyslogTarget(SendAddress()))
	}
	var inherited []string
	if enable {
		if replicated {
			inherited = []string{IncludeDirective(inheritedFile(block))}
		} else if inherited, err = inheritedLogs(block); err != nil {
			return "", false, err
		}
	}
	return ApplyToContent(string(raw), AccessLogDirective(SendAddress(), format), inherited, enable)
}

// synced reports whether a site or stream is pushed to other nodes, by its
// own sync nodes or its namespace, or deployed only to remote nodes.
func synced(ns *model.Namespace, nodes []uint64) bool {
	return len(nodes) > 0 || ns.IsRemoteDeploy() || ns != nil && len(ns.SyncNodeIds) > 0
}

// ApplySite turns inspection on or off for every server of a site. The site
// is saved like the editor saves it: tested, put back on failure, reloaded.
func ApplySite(ctx context.Context, name string, enable bool) error {
	if enable && !settings.InspectSettings.Enabled {
		return ErrDisabled
	}
	if enable && !listening() {
		return ErrNotListening
	}
	path, err := site.ResolveAvailablePath(name)
	if err != nil {
		return err
	}
	if err := site.CheckManaged(name); err != nil {
		return err
	}
	var record model.Site
	if db := model.UseDB(); db != nil {
		err := db.Preload("Namespace").Where("path = ?", path).First(&record).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	if enable {
		if synced(record.Namespace, record.SyncNodeIDs) {
			nodes := site.GetSyncNodes(name)
			if len(nodes) == 0 {
				return errors.New("inspect: no enabled sync nodes are available")
			}
			directive := AccessLogDirective(SendAddress(), HTTPFormatName)
			for _, node := range nodes {
				if err := clustersync.PrepareInspection(ctx, node, directive); err != nil {
					return err
				}
				if !record.Namespace.IsRemoteDeploy() {
					if err := ensureInheritedFile("http"); err != nil {
						return err
					}
				}
			}
		}
		if !record.Namespace.IsRemoteDeploy() {
			if err := EnsureInstalled("http"); err != nil {
				return err
			}
		}
	}

	// The editor saves under the same lock: holding it from the read to the
	// write keeps a concurrent save from being overwritten.
	release := config.LockApply()
	defer release()
	updated, changed, err := transform(ctx, path, "http", HTTPFormatName, enable, synced(record.Namespace, record.SyncNodeIDs))
	if err != nil || !changed {
		return err
	}
	if enable {
		// Before the write, so no file sends to an address nobody knows.
		rememberAddress(SendAddress())
	}
	return site.SaveLocked(ctx, name, updated, true, record.NamespaceID, record.SyncNodeIDs, model.PostSyncActionReloadNginx)
}

// ApplyStream turns inspection on or off for every server of a stream.
// stream.Save takes the apply lock itself, so a save from the editor between
// the read and the write here would be overwritten; both are quick.
func ApplyStream(ctx context.Context, name string, enable bool) error {
	if enable && !settings.InspectSettings.Enabled {
		return ErrDisabled
	}
	if enable && !listening() {
		return ErrNotListening
	}
	path, err := stream.ResolveAvailablePath(name)
	if err != nil {
		return err
	}
	var record model.Stream
	if db := model.UseDB(); db != nil {
		err := db.Preload("Namespace").Where("path = ?", path).First(&record).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	if enable {
		if synced(record.Namespace, record.SyncNodeIDs) {
			nodes := stream.GetSyncNodes(name)
			if len(nodes) == 0 {
				return errors.New("inspect: no enabled sync nodes are available")
			}
			directive := AccessLogDirective(SendAddress(), StreamFormatName)
			for _, node := range nodes {
				if err := clustersync.PrepareInspection(ctx, node, directive); err != nil {
					return err
				}
				if !record.Namespace.IsRemoteDeploy() {
					if err := ensureInheritedFile("stream"); err != nil {
						return err
					}
				}
			}
		}
		if !record.Namespace.IsRemoteDeploy() {
			if err := EnsureInstalled("stream"); err != nil {
				return err
			}
		}
	}
	updated, changed, err := transform(ctx, path, "stream", StreamFormatName, enable, synced(record.Namespace, record.SyncNodeIDs))
	if err != nil || !changed {
		return err
	}
	if enable {
		// Before the write, so no file sends to an address nobody knows.
		rememberAddress(SendAddress())
	}
	return stream.Save(ctx, name, updated, true, record.SyncNodeIDs, model.PostSyncActionReloadNginx)
}

// FileState is whether the servers of a site or stream are inspected.
type FileState struct {
	Name string `json:"name"`
	// Inspected is "all", "some" or "none" of its server blocks.
	Inspected string `json:"inspected"`
	Error     string `json:"error,omitempty"`
	// targets are where the inspection logs of its servers send to.
	targets []string
}

// States lists the files of sites-available or streams-available.
func States(dir string) ([]FileState, error) {
	base := nginx.GetConfPath(dir)
	entries, err := nginx.ReadDir(base)
	if err != nil {
		return nil, err
	}
	states := []FileState{}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		state := FileState{Name: entry.Name(), Inspected: "none"}
		raw, err := nginx.ReadFile(filepath.Join(base, entry.Name()))
		if err == nil {
			var all, any bool
			all, any, err = Inspected(string(raw))
			switch {
			case all:
				state.Inspected = "all"
			case any:
				state.Inspected = "some"
			}
			if any {
				state.targets = inspectTargets(string(raw))
			}
		}
		if err != nil {
			state.Error = err.Error()
		}
		states = append(states, state)
	}
	sort.Slice(states, func(i, j int) bool { return states[i].Name < states[j].Name })
	return states, nil
}
