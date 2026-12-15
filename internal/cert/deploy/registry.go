// Package deploy pushes issued certificates to external targets, such as a
// CDN or a load balancer, through the target kinds cert.deploy plugins offer.
// It keeps the target kind registry, reads the certificate for a push and
// runs the pushes with retries.
package deploy

import (
	"context"
	"regexp"
	"sync"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/plugin"
	"github.com/uozi-tech/cosy"
)

// KindField is one field of the configuration form of a target kind. Values
// travel as strings whatever the type.
type KindField struct {
	Key string `json:"key"`
	// Type is text (default when empty), textarea, number, bool or list.
	Type        string `json:"type,omitempty"`
	DisplayName string `json:"display_name"`
	HelpText    string `json:"help_text,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Secret      bool   `json:"secret,omitempty"`
}

// TargetKind is a kind of external target a source can push certificates to.
type TargetKind struct {
	// Kind is the value stored in model.CertDeployTarget.Kind.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// PluginID names the plugin behind the kind, when there is one.
	PluginID string      `json:"plugin_id,omitempty"`
	Fields   []KindField `json:"fields"`
}

// Certificate is what a push carries.
type Certificate struct {
	Name    string
	Domains []string
	// CertificatePEM is the leaf certificate.
	CertificatePEM string
	// PrivateKeyPEM is the private key of the leaf.
	PrivateKeyPEM string
	// ChainPEM holds the intermediates, starting with the issuer of the leaf.
	ChainPEM string
	NotAfter time.Time
}

// Source offers target kinds that come and go at runtime, such as the kinds
// of cert.deploy plugins.
type Source interface {
	// Kinds lists the target kinds the source serves right now, in display
	// order.
	Kinds() []TargetKind
	// Validate checks a configuration without contacting the target, against
	// the certificate the target serves when cert is not nil. It returns nil
	// when it has no opinion.
	Validate(ctx context.Context, kind string, config map[string]string, cert *CertificateContext) error
	// Push pushes a certificate to a target and returns what the target
	// reported. A dry run changes nothing.
	Push(ctx context.Context, kind string, config map[string]string, cert Certificate, dryRun bool) (string, error)
}

var (
	sources      []Source
	sourcesMutex sync.RWMutex
)

// RegisterSource adds a source of target kinds.
func RegisterSource(source Source) {
	sourcesMutex.Lock()
	defer sourcesMutex.Unlock()
	sources = append(sources, source)
}

func registeredSources() []Source {
	sourcesMutex.RLock()
	defer sourcesMutex.RUnlock()
	return append([]Source(nil), sources...)
}

// kindPattern bounds the kinds a target may store, e.g. "plugin:mycdn".
var kindPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9:_-]{0,63}$`)

// IsValidKind reports whether kind is well formed. It does not require a
// source to serve it right now: a target keeps its kind while the plugin
// behind it is disabled.
func IsValidKind(kind string) bool {
	return kindPattern.MatchString(kind)
}

// Kinds lists the target kinds every source offers, in display order: sources
// in registration order, and within a source the order it lists its kinds in.
// A kind several sources offer is listed once, as the first source serves it.
func Kinds() []TargetKind {
	return kindsOf(registeredSources())
}

// kindsOf merges the kinds of the sources in display order, keeping the first
// entry of a kind several sources offer.
func kindsOf(sources []Source) []TargetKind {
	kinds := []TargetKind{}
	seen := map[string]struct{}{}
	for _, source := range sources {
		for _, kind := range source.Kinds() {
			if _, dup := seen[kind.Kind]; dup {
				continue
			}
			seen[kind.Kind] = struct{}{}
			if kind.Fields == nil {
				kind.Fields = []KindField{}
			}
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

// KindOf returns the kind a source serves right now, and whether one does.
func KindOf(kind string) (TargetKind, bool) {
	for _, offered := range Kinds() {
		if offered.Kind == kind {
			return offered, true
		}
	}
	return TargetKind{}, false
}

// sourceFor returns the source that serves a kind right now and the kind it
// describes.
func sourceFor(kind string) (Source, TargetKind, error) {
	for _, source := range registeredSources() {
		for _, offered := range source.Kinds() {
			if offered.Kind == kind {
				return source, offered, nil
			}
		}
	}
	return nil, TargetKind{}, cosy.WrapErrorWithParams(plugin.ErrDeployKindUnavailable, kind)
}

// IsServed reports whether a source serves kind right now.
func IsServed(kind string) bool {
	_, _, err := sourceFor(kind)
	return err == nil
}

// ValidateConfig checks a target configuration before it is stored: the kind
// is served, every required field is filled in, and the source accepts the
// values against cert, when it is not nil.
func ValidateConfig(ctx context.Context, kind string, config map[string]string, cert *CertificateContext) error {
	if !IsValidKind(kind) {
		return cosy.WrapErrorWithParams(plugin.ErrDeployKindUnavailable, kind)
	}
	source, offered, err := sourceFor(kind)
	if err != nil {
		return err
	}
	for _, field := range offered.Fields {
		if field.Required && plugin.ConfigurationValueMissing(field.Type, config[field.Key]) {
			// A dedicated code carries only the field key, so the localized
			// template never embeds hard-coded English detail text.
			return cosy.WrapErrorWithParams(plugin.ErrDeployFieldRequired, field.Key)

		}
	}
	return source.Validate(ctx, kind, config, cert)
}

// Push pushes a certificate to a target of a kind through the source that
// serves the kind right now.
func Push(ctx context.Context, kind string, config map[string]string, cert Certificate, dryRun bool) (string, error) {
	source, _, err := sourceFor(kind)
	if err != nil {
		return "", err
	}
	return source.Push(ctx, kind, config, cert, dryRun)
}
