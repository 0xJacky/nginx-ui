package dns

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Record represents a DNS record managed through a provider.
type Record struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Content  string `json:"content"`
	TTL      int    `json:"ttl"`
	Line     string `json:"line,omitempty"`
	Priority *int   `json:"priority,omitempty"`
	Weight   *int   `json:"weight,omitempty"`
	Proxied  *bool  `json:"proxied,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

// RecordLine describes a provider-specific DNS resolution line.
type RecordLine struct {
	Code        string `json:"code"`
	Name        string `json:"name,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	FatherCode  string `json:"father_code,omitempty"`
}

// RecordFilter allows narrowing down provider queries.
type RecordFilter struct {
	Type string
	Name string
}

// RecordInput represents the payload required to create or update a DNS record.
type RecordInput struct {
	Type     string  `json:"type"`
	Name     string  `json:"name"`
	Content  string  `json:"content"`
	TTL      int     `json:"ttl"`
	Line     *string `json:"line,omitempty"`
	Priority *int    `json:"priority,omitempty"`
	Weight   *int    `json:"weight,omitempty"`
	Proxied  *bool   `json:"proxied,omitempty"`
	Comment  string  `json:"comment,omitempty"`
}

// Credential holds the secrets and metadata bound to a DNS provider.
type Credential struct {
	ID         uint64
	Name       string
	Provider   string
	Code       string
	PluginID   string
	Values     map[string]string
	Additional map[string]string
}

// Provider describes the CRUD contract every DNS vendor must implement.
type Provider interface {
	ListRecords(ctx context.Context, domain string, filter RecordFilter) ([]Record, error)
	CreateRecord(ctx context.Context, domain string, input RecordInput) (Record, error)
	UpdateRecord(ctx context.Context, domain string, recordID string, input RecordInput) (Record, error)
	DeleteRecord(ctx context.Context, domain string, recordID string) error
}

// RecordLineProvider is implemented by providers that expose selectable DNS resolution lines.
type RecordLineProvider interface {
	ListRecordLines(ctx context.Context, domain string) ([]RecordLine, error)
}

// Factory constructs a provider using the given credential.
type Factory func(*Credential) (Provider, error)

var (
	registryMu sync.RWMutex
	registry   = map[string]Factory{}
	sources    []ProviderSource

	// ErrProviderNotRegistered indicates that the requested provider is not available.
	ErrProviderNotRegistered = errors.New("dns provider not registered")
)

// ProviderSource resolves dynamically available providers.
type ProviderSource interface {
	NewProvider(code string, credential *Credential) (Provider, error)
}

// RegisterSource registers a dynamic provider source.
func RegisterSource(source ProviderSource) {
	registryMu.Lock()
	defer registryMu.Unlock()
	sources = append(sources, source)
}

// HasBuiltinProvider reports whether a provider code has a registered factory.
func HasBuiltinProvider(code string) bool {
	registryMu.RLock()
	defer registryMu.RUnlock()
	_, ok := registry[strings.ToLower(code)]
	return ok
}

// RegisterProvider registers a provider factory for a given provider code.
func RegisterProvider(code string, factory Factory) {
	registryMu.Lock()
	defer registryMu.Unlock()

	key := strings.ToLower(code)
	registry[key] = factory
}

// NewProvider returns an initialized provider for the given credential code.
func NewProvider(code string, credential *Credential) (Provider, error) {
	registryMu.RLock()
	factory, ok := registry[strings.ToLower(code)]
	registeredSources := append([]ProviderSource(nil), sources...)
	registryMu.RUnlock()

	if ok {
		return factory(credential)
	}
	for _, source := range registeredSources {
		provider, err := source.NewProvider(code, credential)
		if err == nil {
			return provider, nil
		}
		if !errors.Is(err, ErrProviderNotRegistered) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrProviderNotRegistered, code)
}
