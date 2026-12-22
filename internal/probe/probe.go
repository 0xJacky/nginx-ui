// Package probe is the registry of the ways to check a target that come and go
// at runtime, such as the kinds of probe plugins. The site checks and the
// upstream server checks both run them.
package probe

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"sync"
	"time"
)

// KindHTTP is the built-in check: HTTP or gRPC for a site, a TCP or TLS connect
// for an upstream server. It is also what an empty probe_kind means, so
// everything configured before probe kinds existed keeps its behaviour.
const KindHTTP = "http"

// Outcomes a probe source reports.
const (
	Up       = "up"
	Down     = "down"
	Degraded = "degraded"
)

// ErrKindUnavailable is returned for a probe kind no source serves right
// now, for example because its plugin was disabled.
var ErrKindUnavailable = errors.New("probe kind is not available")

// Field is one field of the configuration form of a probe kind. Values
// travel as strings whatever the type.
type Field struct {
	Key string `json:"key"`
	// Type is text (default when empty), textarea, number, bool or list.
	Type        string `json:"type,omitempty"`
	DisplayName string `json:"display_name"`
	HelpText    string `json:"help_text,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Secret      bool   `json:"secret,omitempty"`
}

// Kind is a way of checking a target that a source offers next to the
// built-in check.
type Kind struct {
	// Kind is the value stored in the checked record.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// PluginID names the plugin behind the kind, when there is one.
	PluginID string  `json:"plugin_id,omitempty"`
	Fields   []Field `json:"fields"`
}

// Request is one check a source runs.
type Request struct {
	// Target is the URL to check: a site, the custom target of its health
	// check, or an upstream server.
	Target string
	Config map[string]string
	// Timeout is what the caller allows the check to take.
	Timeout time.Duration
}

// Outcome is the answer of a source.
type Outcome struct {
	// Status is Up, Down or Degraded.
	Status  string
	Latency time.Duration
	Message string
}

// Source offers probe kinds that come and go at runtime, such as the
// kinds of probe plugins.
type Source interface {
	// ProbeKinds lists the kinds the source serves right now.
	ProbeKinds() []Kind
	// Probe checks one target with a kind the source serves. An error means
	// the check could not run, an unhealthy target is a Down outcome.
	Probe(ctx context.Context, kind string, req Request) (Outcome, error)
}

var (
	sources      []*Source
	sourcesMutex sync.RWMutex
)

// RegisterSource adds a source of probe kinds and returns a func that removes
// it again.
func RegisterSource(source Source) (unregister func()) {
	sourcesMutex.Lock()
	defer sourcesMutex.Unlock()
	entry := &source
	sources = append(sources, entry)
	return func() {
		sourcesMutex.Lock()
		defer sourcesMutex.Unlock()
		sources = slices.DeleteFunc(sources, func(other *Source) bool { return other == entry })
	}
}

func registeredSources() []Source {
	sourcesMutex.RLock()
	defer sourcesMutex.RUnlock()
	registered := make([]Source, 0, len(sources))
	for _, source := range sources {
		registered = append(registered, *source)
	}
	return registered
}

// kindPattern bounds the probe kinds a record may store. Sources name
// their kinds within it, e.g. "plugin:tcp-banner".
var kindPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9:_-]{0,63}$`)

// IsBuiltinKind reports whether kind selects the built-in check.
func IsBuiltinKind(kind string) bool {
	return kind == "" || kind == KindHTTP
}

// IsValidKind reports whether kind is well formed. It does not require a
// source to serve the kind right now: a record keeps its kind while the plugin
// behind it is disabled, and a synchronized node may not run it at all.
func IsValidKind(kind string) bool {
	return IsBuiltinKind(kind) || kindPattern.MatchString(kind)
}

// Kinds lists the kinds every source offers, ordered by kind. The
// built-in check is not part of the list.
func Kinds() []Kind {
	kinds := []Kind{}
	seen := map[string]struct{}{}
	for _, source := range registeredSources() {
		for _, kind := range source.ProbeKinds() {
			if IsBuiltinKind(kind.Kind) {
				continue
			}
			if _, dup := seen[kind.Kind]; dup {
				continue
			}
			seen[kind.Kind] = struct{}{}
			if kind.Fields == nil {
				kind.Fields = []Field{}
			}
			kinds = append(kinds, kind)
		}
	}
	sort.Slice(kinds, func(i, j int) bool { return kinds[i].Kind < kinds[j].Kind })
	return kinds
}

// Run runs one check with the source that serves kind.
func Run(ctx context.Context, kind string, req Request) (Outcome, error) {
	for _, source := range registeredSources() {
		for _, offered := range source.ProbeKinds() {
			if offered.Kind == kind {
				return source.Probe(ctx, kind, req)
			}
		}
	}
	return Outcome{}, fmt.Errorf("%w: %s", ErrKindUnavailable, kind)
}
