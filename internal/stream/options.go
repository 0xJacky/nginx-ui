package stream

import (
	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/inspect/inherit"
)

// MutateOption adjusts a stream mutation. Options are additive, so a caller
// that passes none keeps the default behavior.
type MutateOption func(*mutateOptions)

type mutateOptions struct {
	allowRestrictedDirectives bool
	refuseDataDirServe        bool
	source                    *derivedSource
	ownEdit                   bool
	keepSyncNodes             bool
	applyState                *config.ApplyState
}

// derivedSource is the configuration a generated one is derived from.
type derivedSource struct {
	path    string
	content []byte
}

// DerivedFrom marks the saved configuration as one Nginx UI generated: a
// restricted statement that the source holds passes without the step-up, see
// config.ValidateDerivedConfigFile. Only code that takes content from the disk
// of the server may pass it, never a request.
func DerivedFrom(path string, content string) MutateOption {
	return func(o *mutateOptions) {
		o.source = &derivedSource{path: path, content: []byte(content)}
	}
}

// OwnEdit marks the saved configuration as the file on disk with a change Nginx
// UI made to it that is not about its logs, such as an added include. A log that
// traffic inspection copied into the file may stay, see inherit.ValidateEdit.
// Only code that made the change itself may pass it, never a request with
// content.
func OwnEdit() MutateOption {
	return func(o *mutateOptions) {
		o.ownEdit = true
	}
}

// validate checks the content of a stream before it is written to path.
func (o mutateOptions) validate(path, content string) error {
	if o.refuseDataDirServe {
		if o.source != nil {
			if err := config.ValidateDerivedConfigFile(path, []byte(content), o.source.path, o.source.content); err != nil {
				return err
			}
			return config.ValidateConfigDataDirServe(path, []byte(content))
		}
		if o.ownEdit {
			if err := inherit.ValidateEdit(path, "stream", content); err != nil {
				return err
			}
			return config.ValidateConfigDataDirServe(path, []byte(content))
		}
		return config.ValidateConfigFileForServiceToken(path, content)
	}
	if o.source != nil && !o.allowRestrictedDirectives {
		return config.ValidateDerivedConfigFile(path, []byte(content), o.source.path, o.source.content)
	}
	if o.ownEdit && !o.allowRestrictedDirectives {
		return inherit.ValidateEdit(path, "stream", content)
	}
	return config.ValidateConfigFileWithRestricted(path, content, o.allowRestrictedDirectives)
}

// RefuseDataDirServe refuses root and alias statements that can serve Nginx
// UI's data directory. Set for service token callers.
func RefuseDataDirServe(refuse bool) MutateOption {
	return func(o *mutateOptions) {
		o.refuseDataDirServe = refuse
	}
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
