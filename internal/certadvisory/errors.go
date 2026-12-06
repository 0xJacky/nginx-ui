package certadvisory

import "github.com/uozi-tech/cosy"

var (
	e                         = cosy.NewErrorScope("cert_advisory")
	ErrUnknownRule            = e.New(40001, "unknown certificate advisory: {0}")
	ErrIgnoreNeedsTarget      = e.New(40002, "ignoring every advisory needs a certificate")
	ErrNodeRuleNeedsNoCert    = e.New(40003, "{0} applies to the node, ignore it without a certificate")
	ErrNoAutomaticFix         = e.New(40004, "{0} has no automatic fix")
	ErrFindingNotFound        = e.New(40401, "the certificate has no {0} advisory")
	ErrDatabaseNotInitialized = e.New(50001, "database is not initialized")
)
