package settings

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestAnalyticSettingsFromTheEnvironment(t *testing.T) {
	t.Setenv("NGINX_UI_ANALYTIC_HISTORY_DAYS", "0")
	t.Setenv("NGINX_UI_ANALYTIC_NETWORK_INTERFACES", "eth0,wg0")
	target := &Analytic{HistoryDays: defaultAnalyticHistoryDays}
	parseEnv(target, "ANALYTIC_")
	assert.Zero(t, target.GetHistoryRetention())
	assert.Equal(t, []string{"eth0", "wg0"}, target.NetworkInterfaces)
}

func TestAnalyticHistoryDaysAreClamped(t *testing.T) {
	assert.Zero(t, (&Analytic{HistoryDays: -1}).GetHistoryDays())
	assert.Equal(t, 30*24*time.Hour, (&Analytic{HistoryDays: 400}).GetHistoryRetention())
}
