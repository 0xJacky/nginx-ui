package settings

import (
	"slices"
	"time"
)

const (
	defaultIngressReconcileIntervalMinutes = 5
	minIngressReconcileIntervalMinutes     = 1
)

// Ingress configures the declarative ingress controller.
type Ingress struct {
	// AllowedBackends lists the CIDRs ingress backend servers may point to.
	// An ingress is a remote-controlled proxy_pass, so this keeps a bad or
	// compromised controller from aiming nginx at arbitrary hosts. Empty, it
	// means the default, so read it through GetAllowedBackends.
	AllowedBackends []string `json:"allowed_backends" binding:"omitempty,dive,cidr" ini:",,allowshadow" protected:"true"`
	// ReconcileIntervalMinutes is how often generated files are compared with
	// the spec and rewritten when they drifted.
	ReconcileIntervalMinutes int `json:"reconcile_interval_minutes" binding:"omitempty,min=1"`
}

// defaultIngressAllowedBackends limits ingress backends to loopback.
var defaultIngressAllowedBackends = []string{"127.0.0.1/32", "::1/128"}

var IngressSettings = &Ingress{
	AllowedBackends:          slices.Clone(defaultIngressAllowedBackends),
	ReconcileIntervalMinutes: defaultIngressReconcileIntervalMinutes,
}

// GetReconcileInterval returns the drift reconcile interval.
func (s *Ingress) GetReconcileInterval() time.Duration {
	minutes := s.ReconcileIntervalMinutes
	if minutes < minIngressReconcileIntervalMinutes {
		minutes = defaultIngressReconcileIntervalMinutes
	}
	return time.Duration(minutes) * time.Minute
}

// GetAllowedBackends returns the CIDRs ingress backends may point to. An
// empty AllowedBackends, whether written as an empty key in app.ini or saved
// empty, means the default rather than no backend at all. The result is a
// copy.
func (s *Ingress) GetAllowedBackends() []string {
	if len(s.AllowedBackends) == 0 {
		return slices.Clone(defaultIngressAllowedBackends)
	}
	return slices.Clone(s.AllowedBackends)
}
