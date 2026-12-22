package upstream

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/probe"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

const (
	// A plugin probe may log in to a database or call an API, so it runs less
	// often than the built-in connect, which can sweep every few seconds.
	DefaultProbeInterval = 60 * time.Second
	DefaultProbeTimeout  = 5 * time.Second

	maxConcurrentProbes = 5
)

// probeRun is the schedule of the plugin probe of one socket.
type probeRun struct {
	running bool
	nextAt  time.Time
}

var probeSlots = make(chan struct{}, maxConcurrentProbes)

// getProbeConfigs returns the enabled sockets that are checked with a plugin
// probe kind. getDisabledSockets fills the cache it reads.
func (s *Service) getProbeConfigs() map[string]model.UpstreamConfig {
	// A demo instance answers for every socket itself.
	if prober != nil {
		return nil
	}
	s.disabledSocketsCacheMutex.RLock()
	defer s.disabledSocketsCacheMutex.RUnlock()
	return s.probeConfigs
}

// startDueProbes runs the plugin probes that are due. They report on their own:
// a slow plugin never delays the results of the built-in checks.
func (s *Service) startDueProbes(targets map[string]ProxyTarget, configs map[string]model.UpstreamConfig) {
	now := time.Now()

	s.targetsMutex.Lock()
	defer s.targetsMutex.Unlock()
	for socket := range s.probeRuns {
		if _, stillProbed := targets[socket]; !stillProbed {
			delete(s.probeRuns, socket)
		}
	}
	for socket, target := range targets {
		run := s.probeRuns[socket]
		if run == nil {
			run = &probeRun{}
			s.probeRuns[socket] = run
		}
		if run.running || now.Before(run.nextAt) {
			continue
		}
		config := configs[socket]
		run.running = true
		run.nextAt = now.Add(secondsOr(config.ProbeInterval, DefaultProbeInterval))
		go s.runProbe(run, socket, ProbeTarget(target), config)
	}
}

func (s *Service) runProbe(run *probeRun, socket, target string, config model.UpstreamConfig) {
	probeSlots <- struct{}{}
	defer func() { <-probeSlots }()

	start := time.Now()
	outcome, err := probeOnce(target, config)
	status := probeStatus(config.ProbeKind, outcome, err)
	if status.Online && status.Latency == 0 {
		status.Latency = float32(time.Since(start)) / float32(time.Millisecond)
	}

	s.targetsMutex.Lock()
	defer s.targetsMutex.Unlock()
	run.running = false
	// The server was removed or its check was changed while the probe ran.
	if s.probeRuns[socket] != run {
		return
	}
	s.availabilityMap[socket] = status
}

func probeOnce(target string, config model.UpstreamConfig) (outcome probe.Outcome, err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("Recovered from panic during the upstream probe %s: %v", config.ProbeKind, r)
			err = probe.ErrKindUnavailable
		}
	}()
	return probe.Run(context.Background(), config.ProbeKind, probe.Request{
		Target:  target,
		Config:  config.ProbeConfig,
		Timeout: secondsOr(config.ProbeTimeout, DefaultProbeTimeout),
	})
}

// probeStatus maps what a probe answered onto the status of a server.
func probeStatus(kind string, outcome probe.Outcome, err error) *Status {
	status := &Status{
		ProbeKind: kind,
		Latency:   float32(outcome.Latency) / float32(time.Millisecond),
		Message:   strings.TrimSpace(outcome.Message),
	}
	switch {
	case err != nil:
		status.CheckFailed = true
		status.Message = err.Error()
	case outcome.Status == probe.Up, outcome.Status == probe.Degraded:
		status.Online = true
	case outcome.Status != probe.Down:
		status.CheckFailed = true
		status.Message = "the probe answered with the unknown status " + outcome.Status
	}
	return status
}

// ProbeTarget is the URL a plugin probe kind gets for a server: the scheme of
// the pass directive, or tcp when none is known, and its address. A unix socket
// keeps the spelling of nginx.
func ProbeTarget(target ProxyTarget) string {
	address := formatSocketAddress(target.Host, target.Port)
	if strings.HasPrefix(address, "unix:") {
		return address
	}
	scheme := target.Scheme
	if scheme == "" {
		scheme = "tcp"
	}
	return scheme + "://" + address
}

// ProbeConfigChanged applies a changed check right away instead of at the next
// time the previous one was due.
func (s *Service) ProbeConfigChanged(socket string) {
	s.InvalidateDisabledSocketsCache()
	s.targetsMutex.Lock()
	delete(s.probeRuns, socket)
	delete(s.availabilityMap, socket)
	s.targetsMutex.Unlock()
	go s.PerformAvailabilityTest()
}

func secondsOr(seconds int, fallback time.Duration) time.Duration {
	if seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

// ProbeSettings is how a server is checked instead of with the built-in
// connect.
type ProbeSettings struct {
	// Kind is a plugin probe kind. Empty goes back to the built-in connect.
	Kind string `json:"kind"`
	// Config holds the values of the form of the kind. Left out, the stored
	// values are kept as long as the kind stays the same.
	Config map[string]string `json:"config"`
	// Interval and Timeout are seconds; 0 selects the default.
	Interval int `json:"interval"`
	Timeout  int `json:"timeout"`
}

const (
	minProbeInterval, maxProbeInterval = 10, 3600
	minProbeTimeout, maxProbeTimeout   = 1, 60
)

// Apply validates the settings and stores them in a socket configuration.
func (p *ProbeSettings) Apply(config *model.UpstreamConfig) error {
	if !probe.IsValidKind(p.Kind) {
		return cosy.WrapErrorWithParams(ErrInvalidProbeKind, p.Kind)
	}
	if probe.IsBuiltinKind(p.Kind) {
		config.ProbeKind, config.ProbeConfig, config.ProbeInterval, config.ProbeTimeout = "", nil, 0, 0
		return nil
	}
	if p.Interval != 0 && (p.Interval < minProbeInterval || p.Interval > maxProbeInterval) {
		return cosy.WrapErrorWithParams(ErrInvalidProbeInterval, strconv.Itoa(minProbeInterval), strconv.Itoa(maxProbeInterval))
	}
	if p.Timeout != 0 && (p.Timeout < minProbeTimeout || p.Timeout > maxProbeTimeout) {
		return cosy.WrapErrorWithParams(ErrInvalidProbeTimeout, strconv.Itoa(minProbeTimeout), strconv.Itoa(maxProbeTimeout))
	}
	for _, value := range p.Config {
		if value == settings.RedactedSensitiveValue {
			return ErrRedactedProbeConfig
		}
	}
	if p.Config != nil || p.Kind != config.ProbeKind {
		config.ProbeConfig = p.Config
	}
	config.ProbeKind, config.ProbeInterval, config.ProbeTimeout = p.Kind, p.Interval, p.Timeout
	return nil
}
