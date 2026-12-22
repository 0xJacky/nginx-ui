package sitecheck

import "github.com/uozi-tech/cosy"

var (
	e                     = cosy.NewErrorScope("sitecheck")
	ErrInvalidMonitorURL  = e.New(40001, "invalid monitor URL: {0}")
	ErrInvalidMonitorName = e.New(40002, "the monitor name must be a single line of at most 100 characters")
	ErrMonitorNotFound    = e.New(40401, "monitor not found")
)
