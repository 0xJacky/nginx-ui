package settings

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/uozi-tech/cosy/settings"
)

// Inspect configures traffic inspection: nginx sends every request of an
// inspected site, and every session of an inspected stream, to Nginx UI over
// syslog, and Nginx UI checks it for attacks and keeps it in a database of its
// own. Nothing is read from the access log files, so inspection works without
// log indexing and adds no file that grows on the disk of nginx.
type Inspect struct {
	Enabled bool `json:"enabled"`
	// ListenAddress is the UDP address the syslog receiver listens on. Nginx
	// sends to it, so it must be reachable from nginx and from nobody else.
	ListenAddress string `json:"listen_address" protected:"true"`
	// DatabasePath is the SQLite file of the inspection data. It is kept apart
	// from the main database so that it can be pruned, vacuumed and deleted
	// without touching the configuration Nginx UI keeps.
	DatabasePath string `json:"database_path" protected:"true"`
	// RetentionHours is how long single requests and sessions are kept.
	RetentionHours int `json:"retention_hours" binding:"omitempty,min=1"`
	// FindingRetentionDays is how long detections and the per-minute
	// summaries are kept. They are small, so they outlive the requests.
	FindingRetentionDays int `json:"finding_retention_days" binding:"omitempty,min=1"`
	// MaxDatabaseMB bounds the size of the database file. When it is
	// exceeded the oldest requests are removed first.
	MaxDatabaseMB int `json:"max_database_mb" binding:"omitempty,min=16"`
	// MaxEventsPerSecond is how many ordinary requests a second are stored.
	// Requests above it still count in the summaries and are still checked.
	// Requests with a finding above info or a 5xx status have a rate of their
	// own, ten times as high.
	MaxEventsPerSecond int `json:"max_events_per_second" binding:"omitempty,min=1"`
	// CaptureHeaders names the request headers the log format records, in
	// addition to the ones every event carries. Values of credential headers
	// are never stored.
	CaptureHeaders []string `json:"capture_headers" ini:",,allowshadow"`
	// CaptureRequestBody records $request_body. Nginx only fills it for
	// bodies it reads into memory, such as those of proxied requests up to
	// client_body_buffer_size.
	CaptureRequestBody bool `json:"capture_request_body"`
	// MaxBodyBytes bounds the part of a request body that is stored.
	MaxBodyBytes int `json:"max_body_bytes" binding:"omitempty,min=0"`
	// CountryLookup adds the country of the client to every event, from the
	// country database Nginx UI embeds.
	CountryLookup bool `json:"country_lookup"`
	// Mode is "observe", the default, which only records and scores, or
	// "enforce", which also blocks a client whose risk score reaches
	// AutoBlockScore. Blocks reach nginx through a blocklist source of the
	// inspection kind applied to sites.
	Mode string `json:"mode" binding:"omitempty,oneof=observe enforce"`
	// AutoBlockScore is the risk score at which a client is blocked in the
	// enforce mode. A critical finding adds 20, a high one 10.
	AutoBlockScore int `json:"auto_block_score" binding:"omitempty,min=1"`
	// AutoBlockMinutes is how long an automatic block lasts.
	AutoBlockMinutes int `json:"auto_block_minutes" binding:"omitempty,min=1"`
}

// Inspect defaults.
const (
	DefaultInspectListenAddress        = "127.0.0.1:51400"
	DefaultInspectRetentionHours       = 72
	DefaultInspectFindingRetentionDays = 30
	DefaultInspectMaxDatabaseMB        = 512
	DefaultInspectMaxEventsPerSecond   = 50
	DefaultInspectMaxBodyBytes         = 4096
	DefaultInspectAutoBlockScore       = 60
	DefaultInspectAutoBlockMinutes     = 60

	InspectModeObserve = "observe"
	InspectModeEnforce = "enforce"
)

var InspectSettings = &Inspect{
	ListenAddress:        DefaultInspectListenAddress,
	RetentionHours:       DefaultInspectRetentionHours,
	FindingRetentionDays: DefaultInspectFindingRetentionDays,
	MaxDatabaseMB:        DefaultInspectMaxDatabaseMB,
	MaxEventsPerSecond:   DefaultInspectMaxEventsPerSecond,
	MaxBodyBytes:         DefaultInspectMaxBodyBytes,
	Mode:                 InspectModeObserve,
	AutoBlockScore:       DefaultInspectAutoBlockScore,
	AutoBlockMinutes:     DefaultInspectAutoBlockMinutes,
	CountryLookup:        true,
}

// GetListenAddress returns the receiver address, the default when unset.
func (s *Inspect) GetListenAddress() string {
	if strings.TrimSpace(s.ListenAddress) == "" {
		return DefaultInspectListenAddress
	}
	return strings.TrimSpace(s.ListenAddress)
}

// GetDatabasePath returns the database file, inspect.db next to app.ini when
// unset.
func (s *Inspect) GetDatabasePath() string {
	if s.DatabasePath != "" {
		return s.DatabasePath
	}
	return filepath.Join(filepath.Dir(settings.ConfPath), "inspect.db")
}

// GetRetention returns how long requests and sessions are kept.
func (s *Inspect) GetRetention() time.Duration {
	if s.RetentionHours < 1 {
		return DefaultInspectRetentionHours * time.Hour
	}
	return time.Duration(s.RetentionHours) * time.Hour
}

// GetFindingRetention returns how long findings and summaries are kept.
func (s *Inspect) GetFindingRetention() time.Duration {
	days := s.FindingRetentionDays
	if days < 1 {
		days = DefaultInspectFindingRetentionDays
	}
	return time.Duration(days) * 24 * time.Hour
}

// GetMaxDatabaseBytes returns the size budget of the database file.
func (s *Inspect) GetMaxDatabaseBytes() int64 {
	mb := s.MaxDatabaseMB
	if mb < 16 {
		mb = DefaultInspectMaxDatabaseMB
	}
	return int64(mb) << 20
}

// GetMaxEventsPerSecond returns the storage rate of ordinary requests.
func (s *Inspect) GetMaxEventsPerSecond() int {
	if s.MaxEventsPerSecond < 1 {
		return DefaultInspectMaxEventsPerSecond
	}
	return s.MaxEventsPerSecond
}

// GetMaxBodyBytes returns how much of a request body is stored.
func (s *Inspect) GetMaxBodyBytes() int {
	if s.MaxBodyBytes < 0 {
		return 0
	}
	if s.MaxBodyBytes == 0 {
		return DefaultInspectMaxBodyBytes
	}
	return s.MaxBodyBytes
}

// IsEnforcing reports whether clients are blocked automatically.
func (s *Inspect) IsEnforcing() bool {
	return strings.EqualFold(strings.TrimSpace(s.Mode), InspectModeEnforce)
}

// GetAutoBlockScore returns the risk score at which a client is blocked.
func (s *Inspect) GetAutoBlockScore() float64 {
	if s.AutoBlockScore < 1 {
		return DefaultInspectAutoBlockScore
	}
	return float64(s.AutoBlockScore)
}

// GetAutoBlockDuration returns how long an automatic block lasts.
func (s *Inspect) GetAutoBlockDuration() time.Duration {
	if s.AutoBlockMinutes < 1 {
		return DefaultInspectAutoBlockMinutes * time.Minute
	}
	return time.Duration(s.AutoBlockMinutes) * time.Minute
}
