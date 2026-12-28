// Package inspect serves traffic inspection: the status of the pipeline, the
// directives nginx needs, and the drill-down queries over the inspection
// database. Every query takes the same filter parameters, see inspect.Filter.
package inspect

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	internalmcp "github.com/0xJacky/Nginx-UI/internal/mcp"
	"github.com/0xJacky/Nginx-UI/internal/middleware"
	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
)

var (
	e                = cosy.NewErrorScope("inspect")
	ErrNotRunning    = e.New(40401, "traffic inspection is not running, enable it in the inspect section of the settings")
	ErrEventNotFound = e.New(40402, "the event is not, or no longer, stored")
	ErrBadFilter     = e.New(40001, "invalid filter")
	ErrBadDimension  = e.New(40002, "unknown dimension")
	// A refusal with an error scope keeps the session of the web UI.
	ErrRequestDetail = cosy.WithHTTPStatus(e.New(40301, "paths and user agents of requests are only shown to administrators"), http.StatusForbidden)
)

// InitRouter registers the inspection routes.
func InitRouter(r *gin.RouterGroup) {
	g := r.Group("inspect")
	// Queries over the stored requests can scan the whole database.
	reads := g.Group("", limitQueryTime)
	reads.GET("status", GetStatus)
	g.GET("snippets", GetSnippets)
	g.GET("dimensions", GetDimensions)
	reads.GET("overview", GetOverview)
	reads.GET("timeseries", GetTimeseries)
	reads.GET("top", GetTop)
	reads.GET("series", GetSeries)
	reads.GET("events", GetEvents)
	reads.GET("findings", GetFindings)
	g.GET("export", GetExport)
	g.GET("clients", GetClients)
	g.GET("clients/:addr", GetClient)
	// A single event holds the request as it came in, headers and body,
	// like older log lines do.
	reads.GET("events/:id", GetEvent)
	g.POST("maintenance", middleware.RequireSecureSession(), middleware.RejectInDemo(), RunMaintenance)
	g.DELETE("data", middleware.RequireInteractiveUser(), middleware.RequireSecureSession(), middleware.RejectInDemo(), PurgeData)

	// Whether each site and stream is inspected, and turning it on and off.
	// Turning it on edits the files and nginx.conf, so it needs what the
	// blocklist needs to apply to sites.
	g.GET("sites", listStates("sites-available"))
	g.GET("streams", listStates("streams-available"))
	apply := g.Group("", middleware.RequireInteractiveUser(), middleware.RequireSecureSession(), middleware.RejectInDemo())
	apply.POST("sites", applyFiles(inspect.ApplySite))
	apply.POST("streams", applyFiles(inspect.ApplyStream))

	// Blocks of clients, served to nginx as a blocklist source kind.
	g.GET("blocks", ListBlocks)
	apply.POST("blocks", AddBlock)
	apply.DELETE("blocks/:id", RemoveBlock)
	// Addresses and networks that are never blocked.
	apply.POST("exceptions", AddException)
	apply.DELETE("exceptions/:id", RemoveException)
}

// queryTimeout is how long a query may take.
const queryTimeout = 30 * time.Second

func limitQueryTime(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), queryTimeout)
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	c.Next()
}

// service returns the running service or answers that there is none.
func service(c *gin.Context) *inspect.Service {
	svc := inspect.Current()
	if svc == nil || svc.Store == nil {
		cosy.ErrHandler(c, ErrNotRunning)
		return nil
	}
	return svc
}

func bindFilter(c *gin.Context) (inspect.Filter, bool) {
	var f inspect.Filter
	if err := c.ShouldBindQuery(&f); err != nil {
		cosy.ErrHandler(c, cosy.WrapErrorWithParams(ErrBadFilter, err.Error()))
		return f, false
	}
	return f, true
}

// readOnlyAllows refuses a caller without the write scope a query over the
// paths or user agents of requests, see inspect.ReadOnlyQuery; dimension is
// empty for one that groups by nothing. Read-only users carry the principal of such
// a token.
func readOnlyAllows(c *gin.Context, f inspect.Filter, dimension string) bool {
	if !internalmcp.IsReadOnlyServiceTokenRequest(c) {
		return true
	}
	if err := inspect.ReadOnlyQuery(f, dimension); err != nil {
		queryError(c, err)
		return false
	}
	return true
}

func queryError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, inspect.ErrBadFilter):
		cosy.ErrHandler(c, ErrBadFilter)
	case errors.Is(err, inspect.ErrRequestDetail):
		cosy.ErrHandler(c, ErrRequestDetail)
	case errors.Is(err, inspect.ErrNotFound):
		cosy.ErrHandler(c, ErrEventNotFound)
	default:
		cosy.ErrHandler(c, err)
	}
}

// StatusResponse is the state of inspection and of its database.
type StatusResponse struct {
	inspect.Status
	Usage *inspect.Usage `json:"usage,omitempty"`
}

// GetStatus reports whether inspection runs, what it received and how big
// its database is.
func GetStatus(c *gin.Context) {
	svc := inspect.Current()
	if svc == nil {
		c.JSON(http.StatusOK, StatusResponse{Status: inspect.Status{
			Enabled:       settings.InspectSettings.Enabled,
			ListenAddress: settings.InspectSettings.GetListenAddress(),
		}})
		return
	}
	resp := StatusResponse{Status: svc.Status()}
	if svc.Store != nil {
		usage := svc.Store.Usage(c.Request.Context())
		resp.Usage = &usage
	}
	c.JSON(http.StatusOK, resp)
}

// GetSnippets returns the log formats and access_log directives for the
// running nginx.
func GetSnippets(c *gin.Context) {
	c.JSON(http.StatusOK, inspect.CurrentSnippets(inspect.DetectCapabilities()))
}

// GetDimensions lists what /inspect/top can group by.
func GetDimensions(c *gin.Context) {
	dimensions := inspect.Dimensions()
	if internalmcp.IsReadOnlyServiceTokenRequest(c) {
		dimensions = inspect.ReadOnlyDimensions()
	}
	c.JSON(http.StatusOK, gin.H{"dimensions": dimensions})
}

// GetOverview sums up the traffic a filter selects.
func GetOverview(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	f, ok := bindFilter(c)
	if !ok {
		return
	}
	if !readOnlyAllows(c, f, "") {
		return
	}
	o, err := svc.Store.Overview(c.Request.Context(), f, time.Now())
	if err != nil {
		queryError(c, err)
		return
	}
	c.JSON(http.StatusOK, o)
}

// GetTimeseries returns the traffic a filter selects over time; bucket is in
// seconds and picked for the range when left out.
func GetTimeseries(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	f, ok := bindFilter(c)
	if !ok {
		return
	}
	if !readOnlyAllows(c, f, "") {
		return
	}
	points, bucket, err := svc.Store.Timeseries(c.Request.Context(), f, cast.ToInt64(c.Query("bucket")), time.Now())
	if err != nil {
		queryError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"bucket": bucket, "points": points})
}

// GetTop groups the traffic a filter selects by a dimension. Every row can
// be drilled into by setting the filter parameter of the same name. by ranks
// the rows: requests (the default), bytes, bytes_sent or bytes_received.
func GetTop(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	f, ok := bindFilter(c)
	if !ok {
		return
	}
	dimension := c.Query("dimension")
	if !slices.Contains(inspect.Dimensions(), dimension) {
		cosy.ErrHandler(c, ErrBadDimension)
		return
	}
	if !readOnlyAllows(c, f, dimension) {
		return
	}
	rows, err := svc.Store.TopBy(c.Request.Context(), f, dimension, c.DefaultQuery("by", "requests"), cast.ToInt(c.DefaultQuery("limit", "10")), time.Now())
	if err != nil {
		queryError(c, err)
		return
	}
	res := gin.H{"dimension": dimension, "rows": rows}
	// With total=1, the sums the rows are a share of, for an "Other" slice.
	if cast.ToBool(c.Query("total")) && !inspect.FindingsDimension(dimension) {
		total, err := svc.Store.TopTotals(c.Request.Context(), f, time.Now())
		if err != nil {
			queryError(c, err)
			return
		}
		res["total"] = total
	}
	c.JSON(http.StatusOK, res)
}

// GetSeries returns the traffic of the top values of a dimension over time:
// metric is "requests" or "bytes", limit how many values get their own
// series, and the rest is summed.
func GetSeries(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	f, ok := bindFilter(c)
	if !ok {
		return
	}
	dimension := c.Query("dimension")
	if !slices.Contains(inspect.Dimensions(), dimension) {
		cosy.ErrHandler(c, ErrBadDimension)
		return
	}
	if !readOnlyAllows(c, f, dimension) {
		return
	}
	series, err := svc.Store.SeriesBy(c.Request.Context(), f, dimension, c.DefaultQuery("metric", "requests"),
		cast.ToInt(c.DefaultQuery("limit", "6")), cast.ToInt64(c.Query("bucket")), time.Now())
	if err != nil {
		queryError(c, err)
		return
	}
	c.JSON(http.StatusOK, series)
}

// GetEvents lists stored events, newest first. before is the next cursor of
// the previous page. With sort (a column) and order ("asc" or "desc") the
// list is sorted instead and pages by offset, the next_offset of the previous
// page.
func GetEvents(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	f, ok := bindFilter(c)
	if !ok {
		return
	}
	var page *inspect.Page
	var err error
	limit := cast.ToInt(c.DefaultQuery("limit", "50"))
	if sortBy := c.Query("sort"); sortBy != "" {
		page, err = svc.Store.SortedEvents(c.Request.Context(), f, sortBy, c.Query("order") != "asc", cast.ToInt(c.Query("offset")), limit, time.Now())
	} else {
		page, err = svc.Store.Events(c.Request.Context(), f, cast.ToUint64(c.Query("before")), limit, time.Now())
	}
	if err != nil {
		queryError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

// exportTypes are the media types of the export formats.
var exportTypes = map[string]string{
	"csv":    "text/csv; charset=utf-8",
	"tsv":    "text/tab-separated-values; charset=utf-8",
	"json":   "application/json",
	"ndjson": "application/x-ndjson",
}

// exportTimeout is how long a download may take.
const exportTimeout = 10 * time.Minute

// GetExport downloads the stored requests, or with table=findings the
// findings, a filter matches: format is csv, tsv, json or ndjson, limit caps
// the rows at inspect.ExportMaxRows, and sort/order sort requests like
// GetEvents. The X-Export-Limit header names the cap that applied.
func GetExport(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	f, ok := bindFilter(c)
	if !ok {
		return
	}
	format := c.DefaultQuery("format", "csv")
	// Not "kind", which is the filter on the kind of request.
	kind := c.DefaultQuery("table", "events")
	mediaType, ok := exportTypes[format]
	sortBy := c.Query("sort")
	if !ok || (kind != "events" && kind != "findings") || (sortBy != "" && !inspect.EventSortable(sortBy)) {
		queryError(c, inspect.ErrBadFilter)
		return
	}
	limit := cast.ToInt(c.Query("limit"))
	if limit <= 0 {
		limit = inspect.ExportDefaultRows
	}
	limit = min(limit, inspect.ExportMaxRows)
	name := "nginx-ui-" + kind + "-" + time.Now().UTC().Format("20060102-150405") + "." + format
	c.Header("Content-Type", mediaType)
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("X-Export-Limit", cast.ToString(limit))
	c.Status(http.StatusOK)
	// A download holds a read of the database open, and SQLite can not
	// shorten its write-ahead log meanwhile: one that stalls is given up.
	ctx, cancel := context.WithTimeout(c.Request.Context(), exportTimeout)
	defer cancel()
	var err error
	if kind == "findings" {
		_, err = svc.Store.ExportFindings(ctx, c.Writer, format, f, limit, time.Now())
	} else {
		_, err = svc.Store.ExportEvents(ctx, c.Writer, format, f, sortBy, c.Query("order") != "asc", limit, time.Now())
	}
	if err != nil {
		// The headers are out; a cut-short body is all that can tell.
		_ = c.Error(err)
	}
}

// GetEvent returns one stored event with everything it carried and its
// findings.
func GetEvent(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	detail, err := svc.Store.Event(c.Request.Context(), cast.ToUint64(c.Param("id")))
	if err != nil {
		queryError(c, err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

// GetFindings lists findings, newest first.
func GetFindings(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	f, ok := bindFilter(c)
	if !ok {
		return
	}
	page, err := svc.Store.Findings(c.Request.Context(), f, cast.ToUint64(c.Query("before")), cast.ToInt(c.DefaultQuery("limit", "50")), time.Now())
	if err != nil {
		queryError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

// maxClients bounds the profiles one request returns.
const maxClients = 500

// GetClients returns the clients with the highest risk score now.
func GetClients(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	c.JSON(http.StatusOK, gin.H{"clients": svc.Detector.TopClients(min(max(cast.ToInt(c.DefaultQuery("limit", "50")), 1), maxClients), time.Now())})
}

// GetClient returns the profile of one client address.
func GetClient(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	p, ok := svc.Detector.Client(c.Param("addr"), time.Now())
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"message": "client not seen since inspection started"})
		return
	}
	c.JSON(http.StatusOK, p)
}

// RunMaintenance expires old rows and returns free space now.
func RunMaintenance(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	r := svc.Store.Maintain(c.Request.Context(), inspect.PolicyFromSettings(), time.Now())
	c.JSON(http.StatusOK, r)
}

// PurgeData deletes everything inspection stored.
func PurgeData(c *gin.Context) {
	svc := service(c)
	if svc == nil {
		return
	}
	if err := svc.Store.Purge(c.Request.Context()); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}
