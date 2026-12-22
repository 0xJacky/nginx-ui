package sitecheck

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/probe"
	"github.com/0xJacky/Nginx-UI/model"
)

// The probe kinds live in the probe package, which the upstream server checks
// use as well.
type (
	ProbeField   = probe.Field
	ProbeKind    = probe.Kind
	ProbeRequest = probe.Request
	ProbeOutcome = probe.Outcome
	ProbeSource  = probe.Source
)

const (
	ProbeKindHTTP = probe.KindHTTP
	ProbeUp       = probe.Up
	ProbeDown     = probe.Down
	ProbeDegraded = probe.Degraded
)

var (
	ErrProbeKindUnavailable = probe.ErrKindUnavailable
	RegisterProbeSource     = probe.RegisterSource
	IsBuiltinProbeKind      = probe.IsBuiltinKind
	IsValidProbeKind        = probe.IsValidKind
	ProbeKinds              = probe.Kinds
	RunProbe                = probe.Run
)

// Failure categories of a probe source, reported in SiteInfo.ErrorType next
// to the ones in errorclass.go.
const (
	// ErrorTypeProbe means the probe reported the target down, or could not
	// run at all.
	ErrorTypeProbe = "probe"
	// ErrorTypeDegraded marks a target that answers but reported a problem.
	// The site stays online and it is not an alert failure.
	ErrorTypeDegraded = "degraded"
)

// probeResultOf maps what a source answered onto the site status. A check
// that could not run is an error, which the dashboard keeps apart from a
// target that is down.
func probeResultOf(outcome ProbeOutcome, err error) ProbeResult {
	result := ProbeResult{ResponseTime: outcome.Latency.Milliseconds()}
	if err != nil {
		result.Status = StatusError
		result.Error = err.Error()
		result.ErrorType = ErrorTypeProbe
		return result
	}

	message := strings.TrimSpace(outcome.Message)
	switch outcome.Status {
	case ProbeUp:
		result.Status = StatusOnline
	case ProbeDegraded:
		result.Status = StatusOnline
		result.ErrorType = ErrorTypeDegraded
		result.Error = message
		if result.Error == "" {
			result.Error = "the probe reported the target as degraded"
		}
	case ProbeDown:
		result.Status = StatusOffline
		result.ErrorType = ErrorTypeProbe
		result.Error = message
		if result.Error == "" {
			result.Error = "the probe reported the target as down"
		}
	default:
		result.Status = StatusError
		result.ErrorType = ErrorTypeProbe
		result.Error = fmt.Sprintf("the probe answered with the unknown status %q", outcome.Status)
	}
	return result
}

// defaultProbeTimeout applies when a site has no timeout of its own.
const defaultProbeTimeout = 10 * time.Second

// probeWithKind checks a site with a probe kind a source serves.
func probeWithKind(ctx context.Context, siteURL string, config *model.SiteConfig) ProbeResult {
	timeout := defaultProbeTimeout
	if config.Timeout > 0 {
		timeout = time.Duration(config.Timeout) * time.Second
	}
	outcome, err := RunProbe(ctx, config.ProbeKind, ProbeRequest{
		Target:  effectiveHealthCheckURL(siteURL, config.HealthCheckConfig),
		Config:  config.ProbeConfig,
		Timeout: timeout,
	})
	return probeResultOf(outcome, err)
}

// TestProbe runs one check with a probe kind without saving anything, for
// the health check test endpoint.
func TestProbe(ctx context.Context, kind, target string, config map[string]string, timeout time.Duration) ProbeResult {
	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	outcome, err := RunProbe(ctx, kind, ProbeRequest{Target: target, Config: config, Timeout: timeout})
	return probeResultOf(outcome, err)
}
