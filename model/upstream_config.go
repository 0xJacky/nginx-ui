package model

type UpstreamConfig struct {
	Model
	Socket  string `json:"socket" gorm:"uniqueIndex"` // host:port address
	Enabled bool   `json:"enabled"`
	// ProbeKind selects how the server is checked. Empty is the built-in TCP or
	// TLS connect, "plugin:<code>" a probe plugin kind.
	ProbeKind string `json:"probe_kind,omitempty"`
	// ProbeConfig holds the form values of a plugin probe kind. They may
	// contain credentials, so they are encrypted at rest.
	ProbeConfig map[string]string `gorm:"serializer:json[aes]" json:"probe_config,omitempty"`
	// ProbeInterval and ProbeTimeout are seconds; 0 selects the default.
	ProbeInterval int `json:"probe_interval,omitempty"`
	ProbeTimeout  int `json:"probe_timeout,omitempty"`
}
