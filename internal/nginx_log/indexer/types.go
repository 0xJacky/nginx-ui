package indexer

import (
	"context"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/cgroup"
)

// IndexStatus represents different states of log indexing
type IndexStatus string

// Index status constants
const (
	IndexStatusNotIndexed IndexStatus = "not_indexed" // File not indexed
	IndexStatusQueued     IndexStatus = "queued"      // Waiting in queue
	IndexStatusIndexing   IndexStatus = "indexing"    // Currently being indexed
	IndexStatusIndexed    IndexStatus = "indexed"     // Successfully indexed
	IndexStatusError      IndexStatus = "error"       // Index failed with error
)

// IndexStatusDetails contains detailed status information
type IndexStatusDetails struct {
	Status        IndexStatus    `json:"status"`
	Message       string         `json:"message,omitempty"`
	ErrorMessage  string         `json:"error_message,omitempty"`
	ErrorTime     *time.Time     `json:"error_time,omitempty"`
	RetryCount    int            `json:"retry_count,omitempty"`
	QueuePosition int            `json:"queue_position,omitempty"`
	Progress      *IndexProgress `json:"progress,omitempty"`
}

// IndexProgress contains indexing progress information
type IndexProgress struct {
	Percent        float64 `json:"percent"`
	ProcessedLines int64   `json:"processed_lines"`
	TotalLines     int64   `json:"total_lines"`
	ProcessedBytes int64   `json:"processed_bytes"`
	TotalBytes     int64   `json:"total_bytes"`
	Speed          int64   `json:"speed"` // lines per second
	ETA            int64   `json:"eta"`   // estimated time to completion in seconds
}

// IndexerConfig holds configuration for the indexer
type Config struct {
	IndexPath            string        `json:"index_path"`
	ShardCount           int           `json:"shard_count"`
	WorkerCount          int           `json:"worker_count"`
	BatchSize            int           `json:"batch_size"`
	FlushInterval        time.Duration `json:"flush_interval"`
	MaxQueueSize         int           `json:"max_queue_size"`
	EnableCompression    bool          `json:"enable_compression"` // Deprecated: Scorch/Zap compression is always enabled
	MemoryQuota          int64         `json:"memory_quota"`       // Maximum estimated heap Bleve may hold for queued and in-flight batches; also caps each batch
	MaxSegmentSize       int64         `json:"max_segment_size"`   // Maximum Scorch in-memory merge input per persister worker
	OptimizeInterval     time.Duration `json:"optimize_interval"`  // Auto-optimization interval
	EnableMetrics        bool          `json:"enable_metrics"`
	FileGroupConcurrency int           `json:"file_group_concurrency"` // Max concurrent files within a log group (0 = use WorkerCount)
}

// Absolute ceilings for the derived defaults.
//
// Indexing throughput is bounded by Bleve/Scorch segment building and disk I/O
// long before it is bounded by parse parallelism, so scaling these linearly
// with the CPU count only multiplies peak memory. The caps keep a 64-core host
// from opening dozens of buffered batches at once.
const (
	maxDefaultWorkerCount          = 8
	maxDefaultFileGroupConcurrency = 4

	// minIndexMemoryQuota / maxIndexMemoryQuota bound the derived memory quota.
	minIndexMemoryQuota = int64(64 * 1024 * 1024)
	maxIndexMemoryQuota = int64(1024 * 1024 * 1024)

	// indexMemoryQuotaFraction is the share of the container memory budget the
	// indexer may retain for queued and in-flight batches.
	//
	// The resident cost is about twice the quota: with the default GOGC the
	// heap grows to double what is live before a collection finishes, and on
	// a fraction of a CPU the collector falls behind enough to use all of it.
	// An eighth therefore keeps indexing to roughly a quarter of the machine.
	indexMemoryQuotaFraction = 8
)

// availableCPUs reports the CPU budget used to size the indexer, and
// availableMemory the memory budget.
//
// They deliberately do not use runtime.GOMAXPROCS / total RAM directly: inside
// an LXC or Docker container the affinity mask still lists every host CPU while
// the cgroup bandwidth controller throttles the process to a fraction of one,
// so the host numbers overestimate the real budget by an order of magnitude.
//
// Both are variables so tests can simulate a constrained container.
var (
	availableCPUs   = cgroup.AvailableCPUs
	availableMemory = cgroup.AvailableMemory
)

// DefaultIndexerConfig returns default indexer configuration sized from the
// CPU and memory budget this process is actually allowed to use.
func DefaultIndexerConfig() *Config {
	cpus := availableCPUs()

	baseBatchSize := ParseBatchSize()

	// Derive conservative, CPU-aware defaults to avoid oversubscribing small machines.
	workerCount := clampInt(cpus, 2, maxDefaultWorkerCount)

	// Every file indexed at the same time holds its parse batches and a block
	// being built, about 80 MB at the largest batch size, so the memory budget
	// decides how many run at once, never more than half the usable CPUs.
	// One file indexes about a million lines a second, so a single one is
	// rarely the bottleneck.
	fileGroupConcurrency := clampInt(cpus/2, 1, maxDefaultFileGroupConcurrency)
	if available, ok := availableMemory(); !ok || available < 4<<30 {
		fileGroupConcurrency = 1
	} else {
		fileGroupConcurrency = min(fileGroupConcurrency, 2)
	}

	shardCount := 1
	if cpus >= 8 {
		shardCount = 2
	}

	return &Config{
		IndexPath:            "./log-index",
		ShardCount:           shardCount,
		WorkerCount:          workerCount,   // One worker per usable CPU, capped (min 2)
		BatchSize:            baseBatchSize, // Sized from the memory budget
		FlushInterval:        5 * time.Second,
		MaxQueueSize:         max(4, workerCount*2),
		EnableCompression:    true,
		MemoryQuota:          DefaultMemoryQuota(),
		MaxSegmentSize:       64 * 1024 * 1024, // 64MB
		OptimizeInterval:     30 * time.Minute,
		EnableMetrics:        true,
		FileGroupConcurrency: fileGroupConcurrency, // Default: up to 50% of usable CPUs, capped
	}
}

// ParseBatchSize is how many lines the parser hands over at once, sized from
// the memory budget the way the log analytics plugins size theirs: a parsed
// line costs about a kilobyte until its block is encoded, and every file being
// indexed holds one batch per parse worker.
func ParseBatchSize() int {
	available, ok := availableMemory()
	switch {
	case !ok || available <= 0:
		return 2000
	case available < 1<<30:
		return 1000
	case available < 4<<30:
		return 2000
	default:
		return 5000
	}
}

// TextScanParallelism is how many blocks a free-text query scans at once.
// Each holds a block's decompressed lines, about 15 MB at 64k lines.
func TextScanParallelism() int {
	available, ok := availableMemory()
	switch {
	case !ok || available < 2<<30:
		return 2
	case available < 8<<30:
		return 4
	default:
		return 8
	}
}

// DefaultMemoryQuota derives the indexer memory quota from the cgroup memory
// limit, falling back to the historical 1GB budget when no limit is visible.
//
// The quota is the backpressure valve for indexing: IndexDocuments blocks until
// the estimated size of a batch fits, so a quota that ignores a small container
// lets every concurrent parse pipeline queue its batch and pushes the process
// straight into the OOM killer.
func DefaultMemoryQuota() int64 {
	available, ok := availableMemory()
	if !ok || available <= 0 {
		return maxIndexMemoryQuota
	}

	quota := available / indexMemoryQuotaFraction
	if quota < minIndexMemoryQuota {
		quota = minIndexMemoryQuota
	}
	if quota > maxIndexMemoryQuota {
		quota = maxIndexMemoryQuota
	}
	return quota
}

func clampInt(value, minValue, maxValue int) int {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

// Document represents a document to be indexed
type Document struct {
	ID     string       `json:"id"`
	Fields *LogDocument `json:"fields"`
}

// LogDocument represents the structured data for a log entry
type LogDocument struct {
	Timestamp    int64    `json:"timestamp"`
	IP           string   `json:"ip"`
	RegionCode   string   `json:"region_code,omitempty"`
	Province     string   `json:"province,omitempty"`
	City         string   `json:"city,omitempty"`
	C1           string   `json:"c1,omitempty"`
	C2           string   `json:"c2,omitempty"`
	C3           string   `json:"c3,omitempty"`
	C4           string   `json:"c4,omitempty"`
	Method       string   `json:"method"`
	Path         string   `json:"path"`
	PathExact    string   `json:"path_exact"`
	Protocol     string   `json:"protocol,omitempty"`
	Status       int      `json:"status"`
	BytesSent    int64    `json:"bytes_sent"`
	Referer      string   `json:"referer,omitempty"`
	UserAgent    string   `json:"user_agent,omitempty"`
	Browser      string   `json:"browser,omitempty"`
	BrowserVer   string   `json:"browser_version,omitempty"`
	OS           string   `json:"os,omitempty"`
	OSVersion    string   `json:"os_version,omitempty"`
	DeviceType   string   `json:"device_type,omitempty"`
	RequestTime  float64  `json:"request_time,omitempty"`
	UpstreamTime *float64 `json:"upstream_time,omitempty"`
	// Upstream servers and their answers as nginx wrote them, one value per
	// server that was tried. Empty when the log format does not record them.
	UpstreamAddr   string `json:"upstream_addr,omitempty"`
	UpstreamStatus string `json:"upstream_status,omitempty"`
	UpstreamTimes  string `json:"upstream_times,omitempty"`
	UpstreamBytes  string `json:"upstream_bytes,omitempty"`
	FilePath       string `json:"file_path"`     // Actual physical file path (e.g., /var/log/nginx/access.log.1.gz)
	MainLogPath    string `json:"main_log_path"` // Main log group path (e.g., /var/log/nginx/access.log)
	Raw            string `json:"raw"`
	Level          string `json:"level,omitempty"` // Severity of an error log entry
}

// IndexJob represents a single indexing job
type IndexJob struct {
	Documents []*Document `json:"documents"`
	Priority  int         `json:"priority"`
	Callback  func(error) `json:"-"`
}

// IndexResult represents the result of an indexing operation
type IndexResult struct {
	Processed  int           `json:"processed"`
	Succeeded  int           `json:"succeeded"`
	Failed     int           `json:"failed"`
	Duration   time.Duration `json:"duration"`
	ErrorRate  float64       `json:"error_rate"`
	Throughput float64       `json:"throughput"` // Documents per second
}

// ShardInfo contains information about a single shard
type ShardInfo struct {
	ID            int    `json:"id"`
	Path          string `json:"path"`
	DocumentCount uint64 `json:"document_count"`
	Size          int64  `json:"size"`
	LastUpdated   int64  `json:"last_updated"`
}

// IndexStats provides comprehensive indexing statistics
type IndexStats struct {
	TotalDocuments    uint64             `json:"total_documents"`
	TotalSize         int64              `json:"total_size"`
	ShardCount        int                `json:"shard_count"`
	Shards            []*ShardInfo       `json:"shards"`
	IndexingRate      float64            `json:"indexing_rate"` // Docs per second
	MemoryUsage       int64              `json:"memory_usage"`  // Bytes
	QueueMemoryUsage  int64              `json:"queue_memory_usage"`
	QueueSize         int                `json:"queue_size"` // Pending jobs
	WorkerStats       []*WorkerStats     `json:"worker_stats"`
	LastOptimized     int64              `json:"last_optimized"` // Unix timestamp
	OptimizationStats *OptimizationStats `json:"optimization_stats,omitempty"`
}

// WorkerStats tracks individual worker performance
type WorkerStats struct {
	ID             int           `json:"id"`
	ProcessedJobs  int64         `json:"processed_jobs"`
	ProcessedDocs  int64         `json:"processed_docs"`
	ErrorCount     int64         `json:"error_count"`
	LastActive     int64         `json:"last_active"`
	AverageLatency time.Duration `json:"average_latency"`
	Status         string        `json:"status"` // idle, busy, error
}

// OptimizationStats tracks optimization operations
type OptimizationStats struct {
	LastRun        int64         `json:"last_run"`
	Duration       time.Duration `json:"duration"`
	SegmentsBefore int           `json:"segments_before"`
	SegmentsAfter  int           `json:"segments_after"`
	SizeReduction  int64         `json:"size_reduction"`
	Success        bool          `json:"success"`
}

// Indexer interface defines the contract for all indexer implementations
type Indexer interface {
	IndexDocument(ctx context.Context, doc *Document) error
	IndexDocuments(ctx context.Context, docs []*Document) error

	StartBatch() BatchWriterInterface
	FlushAll() error

	Optimize() error
	GetStats() *IndexStats
	GetShardInfo(shardID int) (*ShardInfo, error)

	Start(ctx context.Context) error
	Stop() error
	IsHealthy() bool

	GetConfig() *Config
	UpdateConfig(config *Config) error
}

// BatchWriterInterface provides efficient batch writing capabilities
type BatchWriterInterface interface {
	Add(doc *Document) error
	Flush() (*IndexResult, error)
	Size() int
	Reset()
}

// Priority levels for indexing jobs
const (
	PriorityLow      = 0
	PriorityNormal   = 50
	PriorityHigh     = 100
	PriorityCritical = 150
)

// Worker status constants
const (
	WorkerStatusIdle    = "idle"
	WorkerStatusBusy    = "busy"
	WorkerStatusError   = "error"
	WorkerStatusStopped = "stopped"
)

// Error types for indexer operations
var (
	ErrIndexerNotStarted  = "indexer not started"
	ErrIndexerStopped     = "indexer stopped"
	ErrShardNotFound      = "shard not found"
	ErrQueueFull          = "queue is full"
	ErrInvalidDocument    = "invalid document"
	ErrOptimizationFailed = "optimization failed"
)

// MetadataManager defines the interface for managing log index metadata
type MetadataManager interface {
	// SaveIndexMetadata saves metadata for a log group after indexing
	SaveIndexMetadata(basePath string, documentCount uint64, startTime time.Time, duration time.Duration, minTime *time.Time, maxTime *time.Time) error
	// DeleteIndexMetadataByGroup deletes all database records for a log group
	DeleteIndexMetadataByGroup(basePath string) error
	// DeleteAllIndexMetadata deletes all index metadata from the database
	DeleteAllIndexMetadata() error
	// GetFilePathsForGroup returns all physical file paths for a given log group
	GetFilePathsForGroup(basePath string) ([]string, error)
}

// GroupFileProvider defines the interface for getting file paths for a log group
type GroupFileProvider interface {
	// GetFilePathsForGroup returns all physical file paths for a given log group
	GetFilePathsForGroup(basePath string) ([]string, error)
}

// FlushableIndexer defines the interface for indexers that can be flushed
type FlushableIndexer interface {
	// FlushAll flushes all pending operations
	FlushAll() error
}

// RestartableIndexer defines the interface for indexers that can be restarted
type RestartableIndexer interface {
	// Start begins the indexer operation
	Start(context.Context) error
}
