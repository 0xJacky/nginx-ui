package nginx

import "github.com/uozi-tech/cosy"

var (
	e                     = cosy.NewErrorScope("nginx")
	ErrNginx              = e.New(50000, "nginx error: {0}")
	ErrBlockIsNil         = e.New(50001, "block is nil")
	ErrReloadFailed       = e.New(50002, "reload nginx failed: {0}")
	ErrNginxTOutputEmpty  = e.New(50003, "nginx -T output is empty")
	ErrRestartCmdRequired = e.New(50004, "No default way to restart Nginx was found on this system. Set RestartCmd in the [nginx] section of app.ini")
)
