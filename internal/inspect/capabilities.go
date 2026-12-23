package inspect

import (
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/settings"
)

// DetectCapabilities asks the running nginx which optional variables it has.
func DetectCapabilities() Capabilities {
	alpn, ok := nginx.CoreVersionAtLeast(1, 21, 4)
	return Capabilities{
		HTTPSSL:          nginx.IsModuleLoaded("http_ssl"),
		ALPN:             alpn && ok,
		Stream:           nginx.IsModuleLoaded("stream"),
		StreamSSL:        nginx.IsModuleLoaded("stream_ssl"),
		StreamSSLPreread: nginx.IsModuleLoaded("stream_ssl_preread"),
	}
}

// Snippets are the directives inspection needs in the nginx configuration.
type Snippets struct {
	Capabilities Capabilities `json:"capabilities"`
	// HTTPFormat goes into the http block once.
	HTTPFormat string `json:"http_format"`
	// HTTPAccessLog goes into each server block to inspect.
	HTTPAccessLog string `json:"http_access_log"`
	// StreamFormat goes into the stream block once, empty without the
	// stream module.
	StreamFormat string `json:"stream_format"`
	// StreamAccessLog goes into each stream server block to inspect.
	StreamAccessLog string `json:"stream_access_log"`
}

// CurrentSnippets renders the directives for the running nginx and the
// current settings.
func CurrentSnippets(caps Capabilities) Snippets {
	cfg := settings.InspectSettings
	address := cfg.GetListenAddress()
	s := Snippets{
		Capabilities: caps,
		HTTPFormat: HTTPFormat(caps, FormatOptions{
			Headers:     cfg.CaptureHeaders,
			RequestBody: cfg.CaptureRequestBody,
		}),
		HTTPAccessLog: AccessLogDirective(address, HTTPFormatName),
		StreamFormat:  StreamFormat(caps),
	}
	if s.StreamFormat != "" {
		s.StreamAccessLog = AccessLogDirective(address, StreamFormatName)
	}
	return s
}
