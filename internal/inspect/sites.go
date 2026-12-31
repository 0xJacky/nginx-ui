package inspect

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sort"
	"strings"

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
	// ErrSynced refuses files that are pushed to other nodes: their nginx
	// would need the log formats and a receiver of its own.
	ErrSynced = errors.New("inspect: files synced to other nodes or deployed remotely cannot be inspected from here")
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
	for _, file := range []string{HTTPFormatFile, StreamFile} {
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

// readInherited reads what the servers of the file at path, in the http or
// stream block, inherit from nginx.conf and the files it includes, as they are
// on disk now.
func readInherited(path, block string) (inheritedLogs, error) {
	entry := nginx.GetConfEntryPath()
	raw, err := nginx.ReadFile(entry)
	if err != nil {
		return inheritedLogs{}, err
	}
	var reader config.IncludeReader
	from := inheritance{read: func(pattern string) ([]includedFile, error) {
		read, err := reader.Read(pattern)
		files := make([]includedFile, 0, len(read))
		for _, file := range read {
			edited, sameErr := config.IsSameFile(file.Path, path)
			err = errors.Join(err, sameErr)
			files = append(files, includedFile{content: file.Content, edited: edited})
		}
		return files, err
	}}
	if block == "http" {
		from.defaultLog, from.compiled = nginx.GetCompiledAccessLogPath(), true
		if from.defaultLog == "" {
			from.defaultLog, from.compiled = nginx.GetAccessLogPath(), false
		}
	}
	found, err := Inherited(string(raw), block, from)
	if !config.SeesNginxConfig(entry) {
		// The files may not be the ones nginx reads.
		found.inEffect = nil
	}
	return found, err
}

// change is a site or stream file with inspection turned on or off, and what
// it is derived from, see site.DerivedFrom.
type change struct {
	content string
	changed bool
	// sourcePath and source are the configuration whose restricted statements
	// the new content may hold.
	sourcePath, source string
}

// transform reads a file and returns it with inspection turned on or off. The
// caller holds the apply lock from here to the save, so that what is read is
// not a configuration another save is about to take back.
//
// Turning it on adds the logs the servers inherit. Only those that are in
// effect already are the source: every other statement of the file is held to
// the rules of a save. Turning it off, and pointing it to another address,
// add no path, so there the file is its own source: a statement it holds, such
// as a copied log, must not keep inspection from being taken out.
func transform(ctx context.Context, path, block, format string, enable bool) (change, error) {
	raw, err := nginx.ReadFile(path)
	if err != nil {
		return change{}, err
	}
	c := change{sourcePath: path, source: string(raw)}
	if from, ok := ctx.Value(movedFrom{}).([]string); ok {
		c.content, c.changed, err = retarget(string(raw), from, SyslogTarget(SendAddress()))
		return c, err
	}
	var inherited inheritedLogs
	if enable {
		if inherited, err = readInherited(path, block); err != nil {
			return change{}, err
		}
		c.sourcePath, c.source = nginx.GetConfEntryPath(), strings.Join(inherited.inEffect, "\n")
	}
	c.content, c.changed, err = ApplyToContent(string(raw), AccessLogDirective(SendAddress(), format), inherited.lines, enable)
	return c, err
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
		if enable && synced(record.Namespace, record.SyncNodeIDs) {
			return ErrSynced
		}
	}
	if enable {
		if err := EnsureInstalled("http"); err != nil {
			return err
		}
	}

	// The editor saves under the same lock: holding it from the read to the
	// write keeps a concurrent save from being overwritten.
	release := config.LockApply()
	defer release()
	c, err := transform(ctx, path, "http", HTTPFormatName, enable)
	if err != nil || !c.changed {
		return err
	}
	if enable {
		// Before the write, so no file sends to an address nobody knows.
		rememberAddress(SendAddress())
	}
	return site.SaveLocked(ctx, name, c.content, true, record.NamespaceID, record.SyncNodeIDs, model.PostSyncActionReloadNginx,
		site.DerivedFrom(c.sourcePath, c.source))
}

// ApplyStream turns inspection on or off for every server of a stream, as
// ApplySite does for a site.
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
		if enable && synced(record.Namespace, record.SyncNodeIDs) {
			return ErrSynced
		}
	}
	if enable {
		if err := EnsureInstalled("stream"); err != nil {
			return err
		}
	}

	// See ApplySite.
	release := config.LockApply()
	defer release()
	c, err := transform(ctx, path, "stream", StreamFormatName, enable)
	if err != nil || !c.changed {
		return err
	}
	if enable {
		// Before the write, so no file sends to an address nobody knows.
		rememberAddress(SendAddress())
	}
	return stream.SaveLocked(ctx, name, c.content, true, record.SyncNodeIDs, model.PostSyncActionReloadNginx,
		stream.DerivedFrom(c.sourcePath, c.source))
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
