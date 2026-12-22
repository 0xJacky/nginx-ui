package analytic

import "github.com/uozi-tech/cosy"

var (
	e                      = cosy.NewErrorScope("analytic")
	ErrNodeAnalyticsFailed = e.New(54001, "node analytics failed: {0}")
	ErrUnknownHistoryRange = e.New(40001, "unknown time range")
)
