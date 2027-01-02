package middleware

import "github.com/uozi-tech/cosy"

var (
	e                        = cosy.NewErrorScope("middleware")
	ErrInvalidRequestFormat  = e.New(40000, "invalid request format")
	ErrDecryptionFailed      = e.New(40001, "decryption failed")
	ErrFormParseFailed       = e.New(40002, "form parse failed")
	ErrProxyPathNotCanonical = e.New(40003, "this request path cannot be forwarded to a remote node because it is not in canonical form")
	ErrDisabledInDemo        = e.New(40300, "this action is disabled in demo mode")
	ErrRemoteFeedHasSecrets  = e.New(40301, "this remote node feed carries stored secrets and requires a token with write scope")
	ErrProxyGuardNotEnforced = e.New(40302, "this route cannot be forwarded to a remote node because the node proxy does not enforce its authorization guard")
	ErrProxyNodeDisabled     = e.New(40303, "this request cannot be forwarded to the remote node because the node is disabled")
	// The web UI signs out on a 403 without an error scope only, so a refusal
	// for a read-only user has to be a cosy error.
	ErrReadOnlyUser = e.New(40305, "your account is read-only")
	// The remote node predates the exchange that lets it withhold the files
	// its own configuration marks as secret.
	ErrProxyNodeCannotWithholdSecretFiles = e.New(40304, "configuration files on this remote node are hidden from read-only service tokens until the node is upgraded")
	// A service token calls a plugin only on the node that issued the token.
	ErrProxyPluginServiceToken = e.New(40306, "service tokens are not accepted for the HTTP endpoints of a plugin on a remote node. Call that node directly with one of its own service tokens")
	// Traffic inspection: paths and user agents of requests need api:write.
	ErrProxyReadOnlyRequestDetail = e.New(40307, "paths and user agents of requests are only shown to administrators")
	// The remote node predates the exchange that lets it leave its credentials
	// out of the backups of a task that a service token creates or changes.
	ErrProxyNodeCannotWithholdBackupCredentials = e.New(40308, "service tokens can create or change backup tasks on this remote node only after the node is upgraded")
	// The remote node predates the check that prevents service tokens from
	// configuring Nginx to serve the Nginx UI data directory.
	ErrProxyNodeCannotProtectDataDir = e.New(40309, "service tokens can change or activate configuration on this remote node only after the node is upgraded")
	// The remote node predates the exchange that lets it withhold Nginx UI data
	// files from relayed service-token log streams.
	ErrProxyNodeCannotWithholdDataFiles = e.New(40310, "service tokens can follow logs on this remote node only after the node is upgraded")
)
