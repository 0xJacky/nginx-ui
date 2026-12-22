package nginx_log

import (
	"context"
	"net/http"
	"path/filepath"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/analytics"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/logformat"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

// UpstreamStatsRequest selects the traffic to sum up per upstream server.
type UpstreamStatsRequest struct {
	// LogPath is a main log path. All access logs are read when it is empty.
	LogPath   string `form:"log_path"`
	StartTime int64  `form:"start_time" binding:"omitempty,min=0"`
	EndTime   int64  `form:"end_time" binding:"omitempty,min=0"`
}

// UpstreamLog is an access log and whether it names the upstream servers.
type UpstreamLog struct {
	Path            string `json:"path"`
	Name            string `json:"name"`
	RecordsUpstream bool   `json:"records_upstream"`
}

// UpstreamStatsResponse is the traffic per upstream server, with what the
// user needs to know when there is none.
type UpstreamStatsResponse struct {
	IndexingEnabled bool          `json:"indexing_enabled"`
	Logs            []UpstreamLog `json:"logs"`
	// LogFormat is a log_format directive that records the upstream servers.
	LogFormat     string `json:"log_format"`
	LogFormatName string `json:"log_format_name"`
	*analytics.UpstreamStats
}

// GetUpstreamStats returns requests, errors, traffic and response times per
// upstream server.
func GetUpstreamStats(c *gin.Context) {
	var req UpstreamStatsRequest
	if err := c.ShouldBindQuery(&req); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}
	logPath, err := decodeAndValidateLogPath(req.LogPath)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if rejectErrorLog(c, logPath) {
		return
	}

	response := UpstreamStatsResponse{
		Logs:          upstreamLogs(),
		LogFormat:     logformat.UpstreamFormatDirective(),
		LogFormatName: logformat.UpstreamFormatName,
		UpstreamStats: &analytics.UpstreamStats{Servers: []*analytics.UpstreamServerStats{}},
	}
	service := nginx_log.GetAnalytics()
	if service == nil {
		c.JSON(http.StatusOK, response)
		return
	}
	response.IndexingEnabled = true

	query := &analytics.UpstreamQueryRequest{StartTime: req.StartTime, EndTime: req.EndTime}
	if logPath != "" {
		query.LogPaths = []string{logPath}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	response.UpstreamStats, err = service.GetUpstreamStats(ctx, query)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func upstreamLogs() []UpstreamLog {
	logs := nginx_log.GetAllLogPathsGrouped(func(log *nginx_log.NginxLogCache) bool { return log.Type == "access" })
	list := make([]UpstreamLog, 0, len(logs))
	for _, log := range logs {
		list = append(list, UpstreamLog{
			Path:            log.Path,
			Name:            filepath.Base(log.Path),
			RecordsUpstream: logformat.RecordsUpstream(log.Path),
		})
	}
	return list
}
