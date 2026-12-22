package settings

import "time"

const (
	defaultAnalyticHistoryDays = 7
	maxAnalyticHistoryDays     = 30
)

// Analytic configures the server charts of the dashboard.
type Analytic struct {
	// HistoryDays is how long the history is kept in the database. Zero turns
	// it off, so nothing is written.
	HistoryDays int `json:"history_days"`
	// NetworkInterfaces limits the network statistics to the named interfaces.
	// Empty counts every physical interface that has a public or private
	// address.
	NetworkInterfaces []string `json:"network_interfaces"`
}

var AnalyticSettings = &Analytic{
	HistoryDays: defaultAnalyticHistoryDays,
}

// GetHistoryDays returns the retention, clamped to the supported range.
func (a *Analytic) GetHistoryDays() int {
	return min(max(a.HistoryDays, 0), maxAnalyticHistoryDays)
}

// GetHistoryRetention returns how long the history is kept.
func (a *Analytic) GetHistoryRetention() time.Duration {
	return time.Duration(a.GetHistoryDays()) * 24 * time.Hour
}
