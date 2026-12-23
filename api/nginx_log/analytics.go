package nginx_log

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log/parser"

	"github.com/0xJacky/Nginx-UI/internal/nginx_log/logstore"

	"github.com/0xJacky/Nginx-UI/api/audit"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/analytics"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/searcher"
	"github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	nginxLogUtils "github.com/0xJacky/Nginx-UI/internal/nginx_log/utils"
	nginxSettings "github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

type GeoRegionItem struct {
	Code    string  `json:"code"`
	Value   int     `json:"value"`
	Percent float64 `json:"percent"`
}

type GeoDataItem struct {
	Name    string  `json:"name"`
	Value   int     `json:"value"`
	Percent float64 `json:"percent"`
}

type ChinaCityMapResponse struct {
	Data           []GeoDataItem `json:"data"`
	TopData        []GeoDataItem `json:"top_data,omitempty"`
	CustomMMDBMode bool          `json:"custom_mmdb_mode"`
}

// decodeAndValidateLogPath normalizes user input before it can be used in any
// path-related operation.
func decodeAndValidateLogPath(rawPath string) (string, error) {
	if rawPath == "" {
		return "", nil
	}

	decodedPath, _ := helper.DecodePathParam(rawPath)
	normalizedPath := filepath.Clean(decodedPath)
	if !nginxLogUtils.IsValidLogPath(normalizedPath) {
		return "", fmt.Errorf("log path is not under whitelist")
	}

	return normalizedPath, nil
}

// AnalyticsRequest represents the request for log analytics
type AnalyticsRequest struct {
	Path      string `json:"path" form:"path"`
	StartTime int64  `json:"start_time" form:"start_time"`
	EndTime   int64  `json:"end_time" form:"end_time"`
	Limit     int    `json:"limit" form:"limit"`
}

// AdvancedSearchRequest represents the request for advanced log search
type AdvancedSearchRequest struct {
	Query     string `json:"query" form:"query"`
	LogPath   string `json:"log_path" form:"log_path"`
	StartTime int64  `json:"start_time" form:"start_time"`
	EndTime   int64  `json:"end_time" form:"end_time"`
	IP        string `json:"ip" form:"ip"`
	Method    string `json:"method" form:"method"`
	Status    []int  `json:"status" form:"status"`
	Path      string `json:"path" form:"path"`
	UserAgent string `json:"user_agent" form:"user_agent"`
	Referer   string `json:"referer" form:"referer"`
	Browser   string `json:"browser" form:"browser"`
	OS        string `json:"os" form:"os"`
	Device    string `json:"device" form:"device"`
	// Level filters error log entries by severity, comma separated.
	Level     string `json:"level" form:"level"`
	Limit     int    `json:"limit" form:"limit"`
	Offset    int    `json:"offset" form:"offset"`
	SortBy    string `json:"sort_by" form:"sort_by"`
	SortOrder string `json:"sort_order" form:"sort_order"`
}

// SummaryStats Structures to match the frontend's expectations for the search response
type SummaryStats struct {
	UV              int     `json:"uv"`
	PV              int     `json:"pv"`
	TotalTraffic    int64   `json:"total_traffic"`
	UniquePages     int     `json:"unique_pages"`
	AvgTrafficPerPV float64 `json:"avg_traffic_per_pv"`

	// TrafficApproximate reports that the traffic figures were extrapolated
	// because the match set was larger than the stats scan budget.
	TrafficApproximate bool `json:"traffic_approximate"`
}

type AdvancedSearchResponseAPI struct {
	Entries []map[string]interface{} `json:"entries"`
	Total   uint64                   `json:"total"`
	Took    int64                    `json:"took"` // Milliseconds
	Query   string                   `json:"query"`
	Summary SummaryStats             `json:"summary"`
	// QueryWarnings lists parts of the query that looked like a filter but
	// were searched as text.
	QueryWarnings []logstore.SyntaxWarning `json:"query_warnings,omitempty"`
}

// PreflightResponse represents the response for preflight query

// GetLogAnalytics provides comprehensive log analytics
func GetLogAnalytics(c *gin.Context) {
	var req AnalyticsRequest
	if !cosy.BindAndValid(c, &req) {
		return
	}

	// Get modern analytics service
	analyticsService := nginx_log.GetAnalytics()
	if analyticsService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernAnalyticsNotAvailable)
		return
	}

	if req.Path != "" {
		decodedPath, err := decodeAndValidateLogPath(req.Path)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		req.Path = decodedPath
	}

	// Validate log path
	if err := analyticsService.ValidateLogPath(req.Path); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// Build search request for log entries statistics
	searchReq := &searcher.SearchRequest{
		Limit:         req.Limit,
		UseCache:      true,
		IncludeStats:  true,
		IncludeFacets: true,
		FacetFields:   []string{"path", "ip", "user_agent", "status", "method"},
	}

	if req.StartTime > 0 {
		searchReq.StartTime = &req.StartTime
	}
	if req.EndTime > 0 {
		searchReq.EndTime = &req.EndTime
	}

	// Get log entries statistics
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	stats, err := analyticsService.GetLogEntriesStats(ctx, searchReq)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	c.JSON(http.StatusOK, stats)
}

// GetLogPreflight returns the preflight status for log indexing
func GetLogPreflight(c *gin.Context) {
	// Get optional log path parameter. Decoded before use: the value may arrive
	// base64url-encoded so that a WAF does not read it as a traversal attempt.
	logPath, _ := helper.DecodePathParam(c.Query("log_path"))

	// Create preflight service and perform check
	preflightService := nginx_log.NewPreflight()
	internalResponse, err := preflightService.CheckLogPreflight(logPath)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// Convert internal response to API response
	response := PreflightResponse{
		Available:   internalResponse.Available,
		IndexStatus: internalResponse.IndexStatus,
		Message:     internalResponse.Message,
	}

	if internalResponse.TimeRange != nil {
		response.TimeRange = &TimeRange{
			Start: internalResponse.TimeRange.Start,
			End:   internalResponse.TimeRange.End,
		}
	}

	if internalResponse.FileInfo != nil {
		response.FileInfo = &FileInfo{
			Exists:       internalResponse.FileInfo.Exists,
			Readable:     internalResponse.FileInfo.Readable,
			Size:         internalResponse.FileInfo.Size,
			LastModified: internalResponse.FileInfo.LastModified,
		}
	}

	c.JSON(http.StatusOK, response)
}

// splitCommaSeparated splits a comma-joined filter value (as produced by the
// frontend multi-select inputs) into a slice of trimmed, non-empty values.
func splitCommaSeparated(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func toOptionalString(value interface{}) string {
	s, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(s)
}

func isChineseLanguageRequest(c *gin.Context) bool {
	if c == nil {
		return false
	}

	for _, header := range []string{"Accept-Language", "X-Language", "X-Locale"} {
		value := strings.ToLower(strings.TrimSpace(c.GetHeader(header)))
		if value == "" {
			continue
		}
		if strings.HasPrefix(value, "zh") || strings.Contains(value, "zh-") || strings.Contains(value, "zh_") {
			return true
		}
	}

	return false
}

func displayCountryName(regionCode string, countryNameZH string, useChineseName bool) string {
	code := strings.TrimSpace(regionCode)
	if !useChineseName {
		return code
	}

	if cnName := strings.TrimSpace(countryNameZH); cnName != "" {
		return cnName
	}

	if code == "CN" {
		return "中国"
	}

	return code
}

func buildStructuredIPLocationLabel(entry map[string]interface{}, useChineseName bool) string {
	baseParts := make([]string, 0, 3)
	if regionCode := displayCountryName(
		toOptionalString(entry["region_code"]),
		toOptionalString(entry["country_name_zh"]),
		useChineseName,
	); regionCode != "" {
		baseParts = append(baseParts, regionCode)
	}
	if province := toOptionalString(entry["province"]); province != "" {
		baseParts = append(baseParts, province)
	}
	if city := toOptionalString(entry["city"]); city != "" {
		baseParts = append(baseParts, city)
	}

	customParts := make([]string, 0, 4)
	for _, key := range []string{"c1", "c2", "c3", "c4"} {
		if value := toOptionalString(entry[key]); value != "" {
			customParts = append(customParts, value)
		}
	}

	baseLabel := strings.Join(baseParts, " · ")
	if len(customParts) == 0 {
		return baseLabel
	}

	customLabel := strings.Join(customParts, " · ")
	if baseLabel == "" {
		return customLabel
	}

	return baseLabel + " · " + customLabel
}

func enrichEntryWithIPLocationLabel(entry map[string]interface{}, useChineseName bool) map[string]interface{} {
	if entry == nil {
		return entry
	}

	entry["ip_location_label"] = buildStructuredIPLocationLabel(entry, useChineseName)
	return entry
}

// AdvancedSearchLogs provides advanced search capabilities for logs
func AdvancedSearchLogs(c *gin.Context) {
	var req AdvancedSearchRequest
	if !cosy.BindAndValid(c, &req) {
		return
	}

	searcherService := nginx_log.GetSearcher()
	if searcherService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernSearcherNotAvailable)
		return
	}

	analyticsService := nginx_log.GetAnalytics()
	if analyticsService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernAnalyticsNotAvailable)
		return
	}

	rawLogPath := req.LogPath
	safeLogPath := ""

	if rawLogPath != "" {
		decodedPath, err := decodeAndValidateLogPath(rawLogPath)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		safeLogPath = decodedPath
	}

	// Use default access log path if LogPath is empty
	if safeLogPath == "" {
		defaultLogPath := nginx.GetAccessLogPath()
		if defaultLogPath != "" {
			safeLogPath = defaultLogPath
			logger.Debugf("Using default access log path for search: %s", safeLogPath)
		}
	}

	// Validate log path if provided
	if safeLogPath != "" {
		if err := analyticsService.ValidateLogPath(safeLogPath); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	// Build search request
	searchReq := &searcher.SearchRequest{
		Query:               req.Query,
		Limit:               req.Limit,
		Offset:              req.Offset,
		SortBy:              req.SortBy,
		SortOrder:           req.SortOrder,
		UseCache:            true,
		Timeout:             60 * time.Second, // Add timeout for large facet operations
		IncludeHighlighting: true,
		IncludeFacets:       true,                         // Re-enable facets for accurate summary stats
		FacetFields:         []string{"ip", "path_exact"}, // For UV and Unique Pages
		FacetSize:           10000,                        // Balanced: large enough for most cases, but not excessive
		IncludeStats:        true,                         // Traffic totals for the whole match set, not just this page
	}

	// If no sorting is specified, default to sorting by timestamp descending.
	if searchReq.SortBy == "" {
		searchReq.SortBy = "timestamp"
		searchReq.SortOrder = "desc"
	}

	// Expand the base log path to all physical files in the group using filesystem globbing.
	if safeLogPath != "" {
		// lgtm[go/path-injection]
		logPaths, err := nginx_log.ExpandLogGroupPath(safeLogPath)
		if err != nil {
			logger.Warnf("Could not expand log group path %s: %v", safeLogPath, err)
			// Fallback to using the raw path when expansion fails
			searchReq.LogPaths = []string{safeLogPath}
		} else if len(logPaths) == 0 {
			// ExpandLogGroupPath succeeded but returned empty slice (file doesn't exist on filesystem)
			// Still search for historical indexed data using the requested path
			logger.Debugf("Log file %s does not exist on filesystem, but searching for historical indexed data", safeLogPath)
			searchReq.LogPaths = []string{safeLogPath}
		} else {
			searchReq.LogPaths = logPaths
		}
		logger.Debugf("Search request LogPaths: %v", searchReq.LogPaths)
	}

	// Add time filters
	if req.StartTime > 0 {
		searchReq.StartTime = &req.StartTime
	}
	if req.EndTime > 0 {
		searchReq.EndTime = &req.EndTime
	}
	// If no time range is provided, default to searching all time.
	if searchReq.StartTime == nil && searchReq.EndTime == nil {
		var startTime int64 = 0 // Unix epoch
		now := time.Now().Unix()
		searchReq.StartTime = &startTime
		searchReq.EndTime = &now
	}

	// Add field filters
	if req.IP != "" {
		searchReq.IPAddresses = []string{req.IP}
	}
	if req.Method != "" {
		searchReq.Methods = []string{req.Method}
	}
	if req.Path != "" {
		searchReq.Paths = []string{req.Path}
	}
	if req.UserAgent != "" {
		searchReq.UserAgents = []string{req.UserAgent}
	}
	if req.Referer != "" {
		searchReq.Referers = []string{req.Referer}
	}
	if req.Browser != "" {
		searchReq.Browsers = splitCommaSeparated(req.Browser)
	}
	if req.OS != "" {
		searchReq.OSs = splitCommaSeparated(req.OS)
	}
	if req.Level != "" {
		searchReq.Levels = splitCommaSeparated(strings.ToLower(req.Level))
	}
	if req.Device != "" {
		searchReq.Devices = splitCommaSeparated(req.Device)
	}
	if len(req.Status) > 0 {
		searchReq.StatusCodes = req.Status
	}

	// Execute search with timeout
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Minute)
	defer cancel()

	result, err := searcherService.Search(ctx, searchReq)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	useChineseName := isChineseLanguageRequest(c)

	// --- Transform the searcher result to the API response structure ---

	// 1. Extract entries from hits
	entries := make([]map[string]interface{}, len(result.Hits))
	for i, hit := range result.Hits {
		entries[i] = enrichErrorLogEntry(enrichEntryWithIPLocationLabel(hit.Fields, useChineseName))
	}

	// 2. Calculate summary stats from the overall results using Counter for accuracy
	pv := int(result.TotalHits)
	var uv, uniquePages int
	var facetUV, facetUniquePages int

	// First get facet values as fallback
	if result.Facets != nil {
		if ipFacet, ok := result.Facets["ip"]; ok {
			facetUV = ipFacet.Total // .Total on a facet gives the count of unique terms
			uv = facetUV
		}
		if pathFacet, ok := result.Facets["path_exact"]; ok {
			facetUniquePages = pathFacet.Total
			uniquePages = facetUniquePages
		}
	}

	// Override with Counter results for better accuracy
	if analyticsService != nil {
		// Get cardinality counts for UV (unique IPs)
		if uvResult := getCardinalityCount(ctx, "ip", searchReq); uvResult > 0 {
			uv = uvResult
			logger.Debugf("🔢 Search endpoint - UV from Counter: %d (vs facet: %d)", uvResult, facetUV)
		}

		// Get cardinality counts for Unique Pages (unique paths)
		if upResult := getCardinalityCount(ctx, "path_exact", searchReq); upResult > 0 {
			uniquePages = upResult
			logger.Debugf("🔢 Search endpoint - Unique Pages from Counter: %d (vs facet: %d)", upResult, facetUniquePages)
		}
	}

	// Traffic totals come from the stats aggregation, which scans the whole
	// match set (or a bounded prefix of it, in which case it says so) rather
	// than extrapolating from the current page.
	var totalTraffic int64
	var avgTraffic float64
	var trafficApproximate bool
	if result.Stats != nil {
		totalTraffic = result.Stats.TotalBytes
		avgTraffic = result.Stats.AvgBytes
		trafficApproximate = result.Stats.Approximate
	}

	summary := SummaryStats{
		UV:                 uv,
		PV:                 pv,
		TotalTraffic:       totalTraffic,
		UniquePages:        uniquePages,
		AvgTrafficPerPV:    avgTraffic,
		TrafficApproximate: trafficApproximate,
	}

	// 3. Assemble the final response
	apiResponse := AdvancedSearchResponseAPI{
		Entries: entries,
		Total:   result.TotalHits,
		Took:    result.Duration.Milliseconds(),
		Query:   req.Query,
		Summary: summary,

		QueryWarnings: result.QueryWarnings,
	}

	c.JSON(http.StatusOK, apiResponse)
}

// GetLogEntries returns the indexed entries of one log, the default access log
// unless path names another. Values of credential parameters are redacted for
// every caller: a node that relays the request does not tell whether its own
// caller may only read.
func GetLogEntries(c *gin.Context) {
	var req struct {
		Path  string `json:"path" form:"path"`
		Limit int    `json:"limit" form:"limit"`
		Tail  bool   `json:"tail" form:"tail"` // Get latest entries
	}

	if err := c.ShouldBindQuery(&req); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	logPath, err := decodeAndValidateLogPath(req.Path)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if logPath == "" {
		logPath = nginx.GetAccessLogPath()
	}
	if logPath == "" {
		cosy.ErrHandler(c, nginx_log.ErrAccessLogPathIsEmpty)
		return
	}

	searcherService := nginx_log.GetSearcher()
	if searcherService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernSearcherNotAvailable)
		return
	}

	analyticsService := nginx_log.GetAnalytics()
	if analyticsService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernAnalyticsNotAvailable)
		return
	}

	// Validate log path
	if err := analyticsService.ValidateLogPath(logPath); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// Set default limit
	if req.Limit == 0 {
		req.Limit = 100
	}

	// Build search request
	searchReq := &searcher.SearchRequest{
		LogPaths: []string{logPath},
		// A log stands for its rotated files too, a rotated file for itself.
		UseMainLogPath: utils.MainLogPathFromFile(logPath) == logPath,

		Limit:     req.Limit,
		UseCache:  false, // Don't cache simple entry requests
		SortBy:    "timestamp",
		SortOrder: "desc", // Latest first by default
	}

	if req.Tail {
		searchReq.SortOrder = "desc" // Latest entries first
	} else {
		searchReq.SortOrder = "asc" // Oldest entries first
	}

	// Execute search
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	result, err := searcherService.Search(ctx, searchReq)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	useChineseName := isChineseLanguageRequest(c)

	// Convert search hits to simple entries format
	var entries []map[string]interface{}
	for _, hit := range result.Hits {
		entries = append(entries, redactEntry(enrichEntryWithIPLocationLabel(hit.Fields, useChineseName)))
	}

	c.JSON(http.StatusOK, AnalyticsResponse{
		Entries: entries,
		Count:   len(entries),
	})
}

// redactEntry replaces the values of credential parameters in every text field
// of an entry: the raw line, the path and the Referer hold the same request.
func redactEntry(entry map[string]interface{}) map[string]interface{} {
	for field, value := range entry {
		if text, ok := value.(string); ok {
			entry[field] = audit.RedactLogLine(text)
		}
	}
	return entry
}

// DashboardRequest represents the request for dashboard analytics
type DashboardRequest struct {
	LogPath   string `json:"log_path" form:"log_path"`
	StartDate string `json:"start_date" form:"start_date"` // Format: 2006-01-02
	EndDate   string `json:"end_date" form:"end_date"`     // Format: 2006-01-02
	// Timezone is the IANA zone the dates are local to. Empty reads them as UTC.
	Timezone string `json:"timezone" form:"timezone"`
}

func bindDashboardRequest(c *gin.Context) (DashboardRequest, bool) {
	var payload DashboardRequest
	if !cosy.BindAndValid(c, &payload) {
		return DashboardRequest{}, false
	}

	return payload, true
}

// HourlyStats represents hourly UV/PV statistics
type HourlyStats struct {
	Hour      int   `json:"hour"`      // 0-23
	UV        int   `json:"uv"`        // Unique visitors (unique IPs)
	PV        int   `json:"pv"`        // Page views (total requests)
	Timestamp int64 `json:"timestamp"` // Unix timestamp for the hour
}

// DailyStats represents daily access statistics
type DailyStats struct {
	Date      string `json:"date"`      // YYYY-MM-DD format
	UV        int    `json:"uv"`        // Unique visitors
	PV        int    `json:"pv"`        // Page views
	Timestamp int64  `json:"timestamp"` // Unix timestamp for the day
}

// URLStats represents URL access statistics
type URLStats struct {
	URL     string  `json:"url"`
	Visits  int     `json:"visits"`
	Percent float64 `json:"percent"`
}

// BrowserStats represents browser statistics
type BrowserStats struct {
	Browser string  `json:"browser"`
	Count   int     `json:"count"`
	Percent float64 `json:"percent"`
}

// OSStats represents operating system statistics
type OSStats struct {
	OS      string  `json:"os"`
	Count   int     `json:"count"`
	Percent float64 `json:"percent"`
}

// DeviceStats represents device type statistics
type DeviceStats struct {
	Device  string  `json:"device"`
	Count   int     `json:"count"`
	Percent float64 `json:"percent"`
}

// DashboardResponse represents the dashboard analytics response
type DashboardResponse struct {
	HourlyStats      []HourlyStats  `json:"hourly_stats"`      // 24-hour UV/PV data
	DailyStats       []DailyStats   `json:"daily_stats"`       // Monthly trend data
	TopURLs          []URLStats     `json:"top_urls"`          // TOP 10 URLs
	Browsers         []BrowserStats `json:"browsers"`          // Browser statistics
	OperatingSystems []OSStats      `json:"operating_systems"` // OS statistics
	Devices          []DeviceStats  `json:"devices"`           // Device statistics
	Summary          struct {
		TotalUV         int     `json:"total_uv"`          // Total unique visitors
		TotalPV         int     `json:"total_pv"`          // Total page views
		TotalTraffic    int64   `json:"total_traffic"`     // Total bytes sent
		AvgDailyUV      float64 `json:"avg_daily_uv"`      // Average daily UV
		AvgDailyPV      float64 `json:"avg_daily_pv"`      // Average daily PV
		PeakHour        int     `json:"peak_hour"`         // Peak traffic hour (0-23)
		PeakHourTraffic int     `json:"peak_hour_traffic"` // Peak hour PV count
		AvgQPS          float64 `json:"avg_qps"`           // Requests per second across the range
		PeakQPS         float64 `json:"peak_qps"`          // Busiest minute expressed per second
	} `json:"summary"`
}

// GetDashboardAnalytics provides comprehensive dashboard analytics from modern analytics service
func GetDashboardAnalytics(c *gin.Context) {
	// Parse JSON body for POST request
	// The previous direct binding path was flagged by security scans as
	// "Uncontrolled data used in path expression".
	// Use cosy.BindAndValid for consistent bind+validation handling before
	// path-related fields are normalized and whitelist-validated.
	req, ok := bindDashboardRequest(c)
	if !ok {
		return
	}

	logger.Debugf("Dashboard API received log_path: '%s', start_date: '%s', end_date: '%s', timezone: '%s'", req.LogPath, req.StartDate, req.EndDate, req.Timezone)

	analyticsService := nginx_log.GetAnalytics()
	if analyticsService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernAnalyticsNotAvailable)
		return
	}

	rawLogPath := req.LogPath
	safeLogPath := ""

	if rawLogPath != "" {
		decodedPath, err := decodeAndValidateLogPath(rawLogPath)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		safeLogPath = decodedPath
	}

	// Use default access log path if LogPath is empty
	if safeLogPath == "" {
		defaultLogPath := nginx.GetAccessLogPath()
		if defaultLogPath != "" {
			safeLogPath = defaultLogPath
			logger.Debugf("Using default access log path: %s", safeLogPath)
		}
	}

	// Validate log path if provided
	if safeLogPath != "" {
		if err := analyticsService.ValidateLogPath(safeLogPath); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	if rejectErrorLog(c, safeLogPath) {
		return
	}

	window, err := resolveDashboardRange(req, time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
		return
	}
	startTime, endTime := window.Start, window.End

	// Get dashboard analytics with timeout
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	logger.Debugf("Dashboard request for log_path: %s, parsed start_time: %v, end_time: %v", safeLogPath, startTime, endTime)

	// Use main_log_path field for efficient log group queries instead of expanding file paths
	// This provides much better performance by using indexed field filtering
	logger.Debugf("Dashboard querying log group with main_log_path: %s", safeLogPath)

	// Build dashboard query request
	// lgtm[go/path-injection]
	dashboardReq := &analytics.DashboardQueryRequest{
		LogPath:   safeLogPath,
		LogPaths:  []string{safeLogPath}, // Use single main log path
		StartTime: startTime.Unix(),
		EndTime:   endTime.Unix(),
		Location:  window.Location,
	}
	logger.Debugf("Query parameters - LogPath='%s', StartTime=%v, EndTime=%v",
		dashboardReq.LogPath, dashboardReq.StartTime, dashboardReq.EndTime)

	// Get analytics from modern analytics service
	result, err := analyticsService.GetDashboardAnalytics(ctx, dashboardReq)

	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	logger.Debugf("Successfully retrieved dashboard analytics")

	// Debug: Log summary of results
	if result != nil {
		logger.Debugf("Results summary - TotalUV=%d, TotalPV=%d, HourlyStats=%d, DailyStats=%d, TopURLs=%d",
			result.Summary.TotalUV, result.Summary.TotalPV,
			len(result.HourlyStats), len(result.DailyStats), len(result.TopURLs))
	} else {
		logger.Debugf("Analytics result is nil")
	}

	c.JSON(http.StatusOK, result)
}

// GetWorldMapData provides geographic data for world map visualization
func GetWorldMapData(c *gin.Context) {
	var req AnalyticsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	logger.Debugf("=== DEBUG GetWorldMapData START ===")
	logger.Debugf("WorldMapData request - Path: '%s', StartTime: %d, EndTime: %d, Limit: %d",
		req.Path, req.StartTime, req.EndTime, req.Limit)

	analyticsService := nginx_log.GetAnalytics()
	if analyticsService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernAnalyticsNotAvailable)
		return
	}

	rawLogPath := req.Path
	safeLogPath := ""

	if rawLogPath != "" {
		decodedPath, err := decodeAndValidateLogPath(rawLogPath)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		safeLogPath = decodedPath
	}

	// Use default access log path if Path is empty
	if safeLogPath == "" {
		defaultLogPath := nginx.GetAccessLogPath()
		if defaultLogPath != "" {
			safeLogPath = defaultLogPath
			logger.Debugf("Using default access log path for world map: %s", safeLogPath)
		}
	}

	// Validate log path if provided
	if safeLogPath != "" {
		if err := analyticsService.ValidateLogPath(safeLogPath); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	if rejectErrorLog(c, safeLogPath) {
		return
	}

	// Use main_log_path field for efficient log group queries instead of expanding file paths
	logger.Debugf("WorldMapData - Using main_log_path field for log group: %s", safeLogPath)

	// Get world map data with timeout
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	geoReq := &analytics.GeoQueryRequest{
		StartTime:      req.StartTime,
		EndTime:        req.EndTime,
		LogPath:        safeLogPath,
		LogPaths:       []string{safeLogPath}, // Use single main log path
		UseMainLogPath: true,                  // Use main_log_path field for efficient queries
		Limit:          req.Limit,
	}
	logger.Debugf("WorldMapData - GeoQueryRequest: %+v", geoReq)

	data, err := analyticsService.GetGeoDistribution(ctx, geoReq)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	logger.Debugf("WorldMapData - GetGeoDistribution returned data with %d countries", len(data.Countries))
	for code, count := range data.Countries {
		if code == "CN" {
			logger.Debugf("WorldMapData - CN country count: %d", count)
		}
		logger.Debugf("WorldMapData - Country: '%s', Count: %d", code, count)
	}

	// Transform map to slice for frontend chart compatibility, calculate percentages, and sort.
	chartData := make([]GeoRegionItem, 0, len(data.Countries))
	totalValue := 0
	for _, value := range data.Countries {
		totalValue += value
	}
	logger.Debugf("WorldMapData - Total value calculated: %d", totalValue)

	for code, value := range data.Countries {
		percent := 0.0
		if totalValue > 0 {
			percent = (float64(value) / float64(totalValue)) * 100
		}
		chartData = append(chartData, GeoRegionItem{Code: code, Value: value, Percent: percent})
	}

	// Sort by value descending
	sort.Slice(chartData, func(i, j int) bool {
		return chartData[i].Value > chartData[j].Value
	})

	logger.Debugf("WorldMapData - Final response data contains %d items with total value %d", len(chartData), totalValue)
	for i, item := range chartData {
		if item.Code == "CN" {
			logger.Debugf("WorldMapData - FOUND CN - [%d] Code: '%s', Value: %d, Percent: %.2f%%", i, item.Code, item.Value, item.Percent)
		}
		logger.Debugf("WorldMapData - [%d] Code: '%s', Value: %d, Percent: %.2f%%", i, item.Code, item.Value, item.Percent)
	}
	logger.Debugf("=== DEBUG GetWorldMapData END ===")

	c.JSON(http.StatusOK, GeoRegionResponse{
		Data: chartData,
	})
}

// GetChinaMapData provides geographic data for China map visualization
func GetChinaMapData(c *gin.Context) {
	var req AnalyticsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	logger.Debugf("=== DEBUG GetChinaMapData START ===")
	logger.Debugf("ChinaMapData request - Path: '%s', StartTime: %d, EndTime: %d, Limit: %d",
		req.Path, req.StartTime, req.EndTime, req.Limit)

	analyticsService := nginx_log.GetAnalytics()
	if analyticsService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernAnalyticsNotAvailable)
		return
	}

	rawLogPath := req.Path
	safeLogPath := ""

	if rawLogPath != "" {
		decodedPath, err := decodeAndValidateLogPath(rawLogPath)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		safeLogPath = decodedPath
	}

	// Use default access log path if Path is empty
	if safeLogPath == "" {
		defaultLogPath := nginx.GetAccessLogPath()
		if defaultLogPath != "" {
			safeLogPath = defaultLogPath
			logger.Debugf("Using default access log path for China map: %s", safeLogPath)
		}
	}

	// Validate log path if provided
	if safeLogPath != "" {
		if err := analyticsService.ValidateLogPath(safeLogPath); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	if rejectErrorLog(c, safeLogPath) {
		return
	}

	// Use main_log_path field for efficient log group queries instead of expanding file paths
	logger.Debugf("ChinaMapData - Using main_log_path field for log group: %s", safeLogPath)

	// Get China map data with timeout
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	geoReq := &analytics.GeoQueryRequest{
		StartTime:      req.StartTime,
		EndTime:        req.EndTime,
		LogPath:        safeLogPath,
		LogPaths:       []string{safeLogPath}, // Use single main log path
		UseMainLogPath: true,                  // Use main_log_path field for efficient queries
		Limit:          req.Limit,
	}
	logger.Debugf("ChinaMapData - GeoQueryRequest: %+v", geoReq)

	// Get distribution specifically for China (country code "CN")
	logger.Debugf("ChinaMapData - About to call GetGeoDistributionByCountry with country code 'CN'")
	data, err := analyticsService.GetGeoDistributionByCountry(ctx, geoReq, "CN")
	if err != nil {
		logger.Debugf("ChinaMapData - GetGeoDistributionByCountry returned error: %v", err)
		cosy.ErrHandler(c, err)
		return
	}

	logger.Debugf("ChinaMapData - GetGeoDistributionByCountry returned data with %d provinces", len(data.Countries))
	for name, count := range data.Countries {
		logger.Debugf("ChinaMapData - Province: '%s', Count: %d", name, count)
	}

	// Transform map to slice for frontend chart compatibility, calculate percentages, and sort.
	chartData := make([]GeoDataItem, 0, len(data.Countries))
	totalValue := 0
	for _, value := range data.Countries {
		totalValue += value
	}
	logger.Debugf("ChinaMapData - Total value calculated: %d", totalValue)

	for name, value := range data.Countries {
		percent := 0.0
		if totalValue > 0 {
			percent = (float64(value) / float64(totalValue)) * 100
		}
		chartData = append(chartData, GeoDataItem{Name: name, Value: value, Percent: percent})
	}

	// Sort by value descending
	sort.Slice(chartData, func(i, j int) bool {
		return chartData[i].Value > chartData[j].Value
	})

	logger.Debugf("ChinaMapData - Final response data contains %d items with total value %d", len(chartData), totalValue)
	for i, item := range chartData {
		logger.Debugf("ChinaMapData - [%d] Name: '%s', Value: %d, Percent: %.2f%%", i, item.Name, item.Value, item.Percent)
	}
	logger.Debugf("=== DEBUG GetChinaMapData END ===")

	c.JSON(http.StatusOK, GeoDataResponse{
		Data: chartData,
	})
}

// ChinaCityMapRequest represents the request for city-level data within a China province
type ChinaCityMapRequest struct {
	AnalyticsRequest
	Province string `json:"province" binding:"required"`
}

func bindChinaCityMapRequest(c *gin.Context) (ChinaCityMapRequest, bool) {
	var payload ChinaCityMapRequest
	if !cosy.BindAndValid(c, &payload) {
		return ChinaCityMapRequest{}, false
	}

	return payload, true
}

func isCustomMMDBEnabled() bool {
	return strings.TrimSpace(nginxSettings.NginxLogSettings.IndexCustomMMDB) != ""
}

func buildCityCustomLabel(city string, fields map[string]interface{}) string {
	base := strings.TrimSpace(city)
	if base == "" {
		return ""
	}

	customParts := make([]string, 0, 4)
	for _, key := range []string{"c1", "c2", "c3", "c4"} {
		if value := toOptionalString(fields[key]); value != "" {
			customParts = append(customParts, value)
		}
	}

	if len(customParts) == 0 {
		return base
	}

	return base + " · " + strings.Join(customParts, " · ")
}

func buildCustomMMDBCityTopData(
	ctx context.Context,
	searcherService searcher.SearcherInterface,
	geoReq *analytics.GeoQueryRequest,
	province string,
) ([]GeoDataItem, error) {
	if searcherService == nil || geoReq == nil {
		return nil, nil
	}

	const pageSize = 1000
	const maxPages = 200

	labelCounts := make(map[string]int)
	var searchAfter []string

	for range maxPages {
		searchReq := &searcher.SearchRequest{
			StartTime:      &geoReq.StartTime,
			EndTime:        &geoReq.EndTime,
			LogPaths:       geoReq.LogPaths,
			UseMainLogPath: geoReq.UseMainLogPath,
			Countries:      []string{"CN"},
			Provinces:      []string{province},
			Limit:          pageSize,
			SortBy:         "timestamp",
			SortOrder:      "desc",
			SearchAfter:    searchAfter,
			UseCache:       true,
		}

		result, err := searcherService.Search(ctx, searchReq)
		if err != nil {
			return nil, err
		}

		if len(result.Hits) == 0 {
			break
		}

		for _, hit := range result.Hits {
			city := toOptionalString(hit.Fields["city"])
			if city == "" {
				continue
			}

			label := buildCityCustomLabel(city, hit.Fields)
			if label == "" {
				continue
			}

			labelCounts[label]++
		}

		lastSort := result.Hits[len(result.Hits)-1].Sort
		if len(lastSort) == 0 {
			break
		}

		searchAfter = append([]string(nil), lastSort...)
		if len(result.Hits) < pageSize {
			break
		}
	}

	if len(labelCounts) == 0 {
		return nil, nil
	}

	total := 0
	topData := make([]GeoDataItem, 0, len(labelCounts))
	for label, count := range labelCounts {
		total += count
		topData = append(topData, GeoDataItem{Name: label, Value: count})
	}

	sort.Slice(topData, func(i, j int) bool {
		if topData[i].Value == topData[j].Value {
			return topData[i].Name < topData[j].Name
		}
		return topData[i].Value > topData[j].Value
	})

	if len(topData) > 10 {
		topData = topData[:10]
	}

	for i := range topData {
		if total > 0 {
			topData[i].Percent = (float64(topData[i].Value) / float64(total)) * 100
		}
	}

	return topData, nil
}

// GetChinaCityMapData provides city-level geographic data for a China province
func GetChinaCityMapData(c *gin.Context) {
	req, ok := bindChinaCityMapRequest(c)
	if !ok {
		return
	}

	analyticsService := nginx_log.GetAnalytics()
	if analyticsService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernAnalyticsNotAvailable)
		return
	}
	searcherService := nginx_log.GetSearcher()
	if searcherService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernSearcherNotAvailable)
		return
	}

	rawLogPath := req.Path
	safeLogPath := ""

	if rawLogPath != "" {
		decodedPath, err := decodeAndValidateLogPath(rawLogPath)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		safeLogPath = decodedPath
	}

	if safeLogPath == "" {
		defaultLogPath := nginx.GetAccessLogPath()
		if defaultLogPath != "" {
			safeLogPath = defaultLogPath
		}
	}

	if safeLogPath != "" {
		if err := analyticsService.ValidateLogPath(safeLogPath); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	if rejectErrorLog(c, safeLogPath) {
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	geoReq := &analytics.GeoQueryRequest{
		StartTime:      req.StartTime,
		EndTime:        req.EndTime,
		LogPath:        safeLogPath,
		LogPaths:       []string{safeLogPath},
		UseMainLogPath: true,
		Limit:          req.Limit,
	}

	data, err := analyticsService.GetGeoDistributionByProvince(ctx, geoReq, "CN", req.Province)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	chartData := make([]GeoDataItem, 0, len(data.Countries))
	totalValue := 0
	for _, value := range data.Countries {
		totalValue += value
	}

	for name, value := range data.Countries {
		percent := 0.0
		if totalValue > 0 {
			percent = (float64(value) / float64(totalValue)) * 100
		}
		chartData = append(chartData, GeoDataItem{Name: name, Value: value, Percent: percent})
	}

	sort.Slice(chartData, func(i, j int) bool {
		return chartData[i].Value > chartData[j].Value
	})

	var topData []GeoDataItem
	if isCustomMMDBEnabled() {
		topData, err = buildCustomMMDBCityTopData(ctx, searcherService, geoReq, req.Province)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	c.JSON(http.StatusOK, ChinaCityMapResponse{
		Data:           chartData,
		TopData:        topData,
		CustomMMDBMode: isCustomMMDBEnabled(),
	})
}

// GetGeoStats provides geographic statistics
func GetGeoStats(c *gin.Context) {
	var req AnalyticsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ErrorResponse{Error: "Invalid JSON request body: " + err.Error()})
		return
	}

	analyticsService := nginx_log.GetAnalytics()
	if analyticsService == nil {
		cosy.ErrHandler(c, nginx_log.ErrModernAnalyticsNotAvailable)
		return
	}

	rawLogPath := req.Path
	safeLogPath := ""

	if rawLogPath != "" {
		decodedPath, err := decodeAndValidateLogPath(rawLogPath)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		safeLogPath = decodedPath
	}

	// Use default access log path if Path is empty
	if safeLogPath == "" {
		defaultLogPath := nginx.GetAccessLogPath()
		if defaultLogPath != "" {
			safeLogPath = defaultLogPath
			logger.Debugf("Using default access log path for geo stats: %s", safeLogPath)
		}
	}

	// Validate log path if provided
	if safeLogPath != "" {
		if err := analyticsService.ValidateLogPath(safeLogPath); err != nil {
			cosy.ErrHandler(c, err)
			return
		}
	}

	if rejectErrorLog(c, safeLogPath) {
		return
	}

	// Use main_log_path field for efficient log group queries instead of expanding file paths
	logger.Debugf("GeoStats - Using main_log_path field for log group: %s", safeLogPath)

	// Set default limit if not provided
	if req.Limit == 0 {
		req.Limit = 20
	}

	// Get geographic statistics with timeout
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	geoReq := &analytics.GeoQueryRequest{
		StartTime:      req.StartTime,
		EndTime:        req.EndTime,
		LogPath:        safeLogPath,
		LogPaths:       []string{safeLogPath}, // Use single main log path
		UseMainLogPath: true,                  // Use main_log_path field for efficient queries
		Limit:          req.Limit,
	}

	stats, err := analyticsService.GetTopCountries(ctx, geoReq)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}

	// Convert to []interface{} for JSON serialization
	statsInterface := make([]interface{}, len(stats))
	for i, stat := range stats {
		statsInterface[i] = stat
	}

	c.JSON(http.StatusOK, GeoStatsResponse{
		Stats: statsInterface,
	})
}

// getCardinalityCount counts the distinct values of field among the rows the
// search request selects. Every filter of the request applies, so the unique
// visitor and page counts match the rows the search returned.
func getCardinalityCount(ctx context.Context, field string, searchReq *searcher.SearchRequest) int {
	searcherService := nginx_log.GetSearcher()
	if searcherService == nil {
		logger.Debugf("getCardinalityCount: searcher not available for field %s", field)
		return 0
	}

	count, err := searcherService.Cardinality(ctx, field, searchReq)
	if err != nil {
		logger.Debugf("getCardinalityCount: counting %s failed: %v", field, err)
		return 0
	}
	return int(count)
}

// rejectErrorLog answers 400 for an error log, which has no traffic to chart.
// It reports whether it answered.
func rejectErrorLog(c *gin.Context, logPath string) bool {
	if logPath == "" || !nginx_log.IsErrorLogGroup(utils.MainLogPathFromFile(logPath)) {
		return false
	}
	c.JSON(http.StatusBadRequest, ErrorResponse{Error: "The dashboard and maps are not available for error logs"})
	return true
}

// enrichErrorLogEntry adds the parts of an error log entry the index does not
// keep, re-read from its raw line: message, process, connection, server,
// upstream, host and request.
func enrichErrorLogEntry(entry map[string]interface{}) map[string]interface{} {
	level, _ := entry["level"].(string)
	raw, _ := entry["raw"].(string)
	if level == "" || raw == "" {
		return entry
	}
	parsed, ok := parser.ParseErrorLine(raw)
	if !ok {
		return entry
	}
	entry["message"] = parsed.Message
	entry["pid"] = parsed.PID
	entry["connection"] = parsed.Connection
	entry["server"] = parsed.Server
	entry["upstream"] = parsed.Upstream
	entry["host"] = parsed.Host
	entry["request"] = parsed.Request
	return entry
}
