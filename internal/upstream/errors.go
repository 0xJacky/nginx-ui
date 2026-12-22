package upstream

import "github.com/uozi-tech/cosy"

var (
	e                       = cosy.NewErrorScope("upstream")
	ErrInvalidProbeKind     = e.New(40030, "invalid probe kind: {0}")
	ErrInvalidProbeInterval = e.New(40031, "the check interval must be between {0} and {1} seconds")
	ErrInvalidProbeTimeout  = e.New(40032, "the check timeout must be between {0} and {1} seconds")
	ErrRedactedProbeConfig  = e.New(40033, "the check settings contain the redaction placeholder; send every value or leave the settings out")
)
