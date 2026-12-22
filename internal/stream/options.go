package stream

import "github.com/0xJacky/Nginx-UI/internal/config"

// MutateOption adjusts a stream mutation. Options are additive, so a caller
// that passes none keeps the default behavior.
type MutateOption func(*mutateOptions)

type mutateOptions struct {
	allowRestrictedDirectives bool
	keepSyncNodes             bool
	applyState                *config.ApplyState
}

// AllowRestrictedDirectives keeps the restricted js_*, perl* and load_module
// statements in the saved configuration instead of rejecting them. Those
// statements load code into the Nginx worker, so only an API handler that
// verified the two-factor step-up may pass it; see
// middleware.RestrictedDirectiveSaveAllowed.
func AllowRestrictedDirectives(allow bool) MutateOption {
	return func(o *mutateOptions) {
		o.allowRestrictedDirectives = allow
	}
}

// KeepSyncNodes leaves the sync targets stored on the stream alone and ignores
// the ones given to Save. A change replicated from another node uses it when
// the sender sent no targets: they are this node's own setting, and clearing
// them would switch off the sync of nodes that list each other.
func KeepSyncNodes(keep bool) MutateOption {
	return func(o *mutateOptions) {
		o.keepSyncNodes = keep
	}
}

// ReportApplyState stores in state what became of the saved file in the running
// Nginx. It is only set when the save succeeds that far.
func ReportApplyState(state *config.ApplyState) MutateOption {
	return func(o *mutateOptions) {
		o.applyState = state
	}
}

func (o mutateOptions) reportApplyState(state config.ApplyState) {
	if o.applyState != nil {
		*o.applyState = state
	}
}

func resolveMutateOptions(opts []MutateOption) mutateOptions {
	var o mutateOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	return o
}
