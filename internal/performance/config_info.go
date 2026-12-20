package performance

import (
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

type NginxConfigInfo struct {
	WorkerProcesses           int              `json:"worker_processes"`
	WorkerConnections         int              `json:"worker_connections"`
	ProcessMode               string           `json:"process_mode"`
	KeepaliveTimeout          string           `json:"keepalive_timeout"`
	Gzip                      string           `json:"gzip"`
	GzipMinLength             int              `json:"gzip_min_length"`
	GzipCompLevel             int              `json:"gzip_comp_level"`
	ClientMaxBodySize         string           `json:"client_max_body_size"` // with unit
	ServerNamesHashBucketSize string           `json:"server_names_hash_bucket_size"`
	ClientHeaderBufferSize    string           `json:"client_header_buffer_size"` // with unit
	ClientBodyBufferSize      string           `json:"client_body_buffer_size"`   // with unit
	ProxyCache                ProxyCacheConfig `json:"proxy_cache"`
}

// GetNginxWorkerConfigInfo Get Nginx config info of worker_processes and worker_connections
// and the http settings of the performance dialog. For a file that does not parse it returns
// the worker settings together with the error.
func GetNginxWorkerConfigInfo() (*NginxConfigInfo, error) {
	result := &NginxConfigInfo{
		WorkerProcesses:           1,
		WorkerConnections:         1024,
		ProcessMode:               "manual",
		KeepaliveTimeout:          "65s",
		Gzip:                      "off",
		GzipMinLength:             1,
		GzipCompLevel:             1,
		ClientMaxBodySize:         "1m",
		ServerNamesHashBucketSize: "32",
		ClientHeaderBufferSize:    "1k",
		ClientBodyBufferSize:      "8k",
		ProxyCache: ProxyCacheConfig{
			Enabled:     false,
			Path:        "/var/cache/nginx/proxy_cache",
			Levels:      "1:2",
			UseTempPath: "off",
			KeysZone:    "proxy_cache:10m",
			Inactive:    "60m",
			MaxSize:     "1g",
			// Purger:      "off",
		},
	}

	confPath := nginx.GetConfEntryPath()
	if confPath == "" {
		return nil, ErrNginxConfPathEmpty
	}

	// Read the current configuration
	content, err := os.ReadFile(confPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read nginx.conf: %w", err)
	}

	// worker_processes and worker_connections are matched with plain regexes
	// over the whole file, so a commented directive would be read as if it were
	// in effect. Whatever is read here is posted straight back by UpdatePerfOpt
	// when the dialog is saved, which would turn the commented value into a
	// live one.
	outputStr := stripComments(string(content))

	// Parse worker_processes
	wpRe := regexp.MustCompile(`worker_processes\s+(\d+|auto);`)
	if matches := wpRe.FindStringSubmatch(outputStr); len(matches) > 1 {
		if matches[1] == "auto" {
			result.WorkerProcesses = runtime.NumCPU()
			result.ProcessMode = "auto"
		} else {
			result.WorkerProcesses, _ = strconv.Atoi(matches[1])
			result.ProcessMode = "manual"
		}
	}

	// Parse worker_connections
	wcRe := regexp.MustCompile(`worker_connections\s+(\d+);`)
	if matches := wcRe.FindStringSubmatch(outputStr); len(matches) > 1 {
		result.WorkerConnections, _ = strconv.Atoi(matches[1])
	}

	conf, err := parser.ParseBytes(content, parser.Options{FilePath: confPath})
	if err != nil {
		return result, fmt.Errorf("failed to parse nginx.conf: %w", err)
	}
	readHTTPSettings(conf, result)

	return result, nil
}

// readHTTPSettings reads the settings updateNginxConfig writes to the http
// block from that same block. Most of them are also valid in a server or
// location, whose values must not be loaded: saving the dialog would apply
// them to every site.
func readHTTPSettings(conf *ast.Config, info *NginxConfigInfo) {
	for name, field := range map[string]*string{
		"keepalive_timeout":             &info.KeepaliveTimeout,
		"gzip":                          &info.Gzip,
		"client_max_body_size":          &info.ClientMaxBodySize,
		"server_names_hash_bucket_size": &info.ServerNamesHashBucketSize,
		"client_header_buffer_size":     &info.ClientHeaderBufferSize,
		"client_body_buffer_size":       &info.ClientBodyBufferSize,
	} {
		if directive := firstHTTPDirective(conf, name); directive != nil {
			*field = strings.Join(directive.ParamValues(), " ")
		}
	}

	for name, field := range map[string]*int{
		"gzip_min_length": &info.GzipMinLength,
		"gzip_comp_level": &info.GzipCompLevel,
	} {
		if directive := firstHTTPDirective(conf, name); directive != nil {
			if value, err := strconv.Atoi(strings.Join(directive.ParamValues(), " ")); err == nil {
				*field = value
			}
		}
	}

	if directive := firstHTTPDirective(conf, "proxy_cache_path"); directive != nil {
		readProxyCachePath(directive, &info.ProxyCache)
	}
}

// firstHTTPDirective returns the first directive called name directly in the
// http block, or nil when there is none.
func firstHTTPDirective(conf *ast.Config, name string) *ast.Directive {
	for _, http := range conf.DirectivesByName("http") {
		if directives := http.Block.DirectivesByName(name); len(directives) > 0 {
			return directives[0]
		}
	}
	return nil
}

// readProxyCachePath copies the arguments of a proxy_cache_path directive into
// cache. Settings the directive does not name keep their value.
func readProxyCachePath(directive *ast.Directive, cache *ProxyCacheConfig) {
	cache.Enabled = true

	for i, arg := range directive.ParamValues() {
		// The first argument is the path
		if i == 0 {
			cache.Path = arg
			continue
		}

		name, value, _ := strings.Cut(arg, "=")
		switch name {
		case "levels":
			cache.Levels = value
		case "use_temp_path":
			cache.UseTempPath = value
		case "keys_zone":
			cache.KeysZone = value
			cache.LoadedZone = zoneName(value)
		case "inactive":
			cache.Inactive = value
		case "max_size":
			cache.MaxSize = value
		case "min_free":
			cache.MinFree = value
		case "manager_files":
			cache.ManagerFiles = value
		case "manager_sleep":
			cache.ManagerSleep = value
		case "manager_threshold":
			cache.ManagerThreshold = value
		case "loader_files":
			cache.LoaderFiles = value
		case "loader_sleep":
			cache.LoaderSleep = value
		case "loader_threshold":
			cache.LoaderThreshold = value
		}
	}
}

// stripComments removes the comment text from nginx configuration content so
// the directive regexes cannot match a directive that is commented out. In
// nginx a `#` outside a quoted string starts a comment that runs to the end of
// the line, while a `#` inside quotes is a literal character. Line breaks are
// kept so the content stays line-aligned, and the quoting state is reset at
// every line: a configuration with an unbalanced quote then affects only its
// own line instead of everything that follows.
func stripComments(content string) string {
	var builder strings.Builder
	builder.Grow(len(content))

	inSingleQuote := false
	inDoubleQuote := false
	inComment := false

	for i := 0; i < len(content); i++ {
		c := content[i]

		switch c {
		case '\n':
			inSingleQuote = false
			inDoubleQuote = false
			inComment = false
		case '\'':
			if !inComment && !inDoubleQuote {
				inSingleQuote = !inSingleQuote
			}
		case '"':
			if !inComment && !inSingleQuote {
				inDoubleQuote = !inDoubleQuote
			}
		case '#':
			if !inSingleQuote && !inDoubleQuote {
				inComment = true
			}
		}

		if inComment && c != '\n' {
			continue
		}

		builder.WriteByte(c)
	}

	return builder.String()
}
