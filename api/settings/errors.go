package settings

import "github.com/uozi-tech/cosy"

var (
	e                           = cosy.NewErrorScope("settings")
	ErrHTTP2RequiresHTTPS       = e.New(40001, "HTTP/2 requires HTTPS to be enabled")
	ErrHTTP3RequiresHTTPS       = e.New(40002, "HTTP/3 requires HTTPS to be enabled")
	ErrHTTP3OnUnixSocket        = e.New(40003, "HTTP/3 cannot be enabled while Nginx UI listens on a Unix socket")
	ErrUnknownSettingsSection   = e.New(40004, "Unknown settings section: {0}")
	ErrOpenAITokenRequired      = e.New(40005, "Enter the API token again to save a different endpoint, proxy or API type")
	ErrInvalidTrustedPublisher  = e.New(40006, "A trusted publisher is not in the expected format or is listed twice")
	ErrPluginTrustNeedsAdmin    = e.New(40008, "Only an administrator can change which plugins this node trusts or where it installs them from")
	ErrInvalidHTTPChallengePort = e.New(40009, "The HTTP challenge port must be a number between 1 and 65535")
)
