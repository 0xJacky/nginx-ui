package performance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	ngxConfig "github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/dumper"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
	"github.com/uozi-tech/cosy/logger"
)

type ProxyCacheConfig struct {
	Enabled          bool   `json:"enabled"`
	Path             string `json:"path"`              // Cache file path
	Levels           string `json:"levels"`            // Cache directory levels
	UseTempPath      string `json:"use_temp_path"`     // Use temporary path (on/off)
	KeysZone         string `json:"keys_zone"`         // Shared memory zone name and size
	Inactive         string `json:"inactive"`          // Time after which inactive cache is removed
	MaxSize          string `json:"max_size"`          // Maximum size of cache
	MinFree          string `json:"min_free"`          // Minimum free space
	ManagerFiles     string `json:"manager_files"`     // Number of files processed by manager
	ManagerSleep     string `json:"manager_sleep"`     // Manager check interval
	ManagerThreshold string `json:"manager_threshold"` // Manager processing threshold
	LoaderFiles      string `json:"loader_files"`      // Number of files loaded at once
	LoaderSleep      string `json:"loader_sleep"`      // Loader check interval
	LoaderThreshold  string `json:"loader_threshold"`  // Loader processing threshold

	// LoadedZone is the zone name of the proxy_cache_path these settings were
	// read from, or that the dialog last wrote them to. The dialog posts it back,
	// also after the user changed the path or the zone, which tells the save
	// which directive is meant.
	LoadedZone string `json:"loaded_zone,omitempty"`

	// Additionally, the following parameters are available as part of nginx commercial subscription:
	// Purger           string `json:"purger"`            // Enable cache purger (on/off)
	// PurgerFiles      string `json:"purger_files"`      // Number of files processed by purger
	// PurgerSleep      string `json:"purger_sleep"`      // Purger check interval
	// PurgerThreshold  string `json:"purger_threshold"`  // Purger processing threshold
}

// PerfOpt represents Nginx performance optimization settings
type PerfOpt struct {
	WorkerProcesses           string           `json:"worker_processes"`              // auto or number
	WorkerConnections         string           `json:"worker_connections"`            // max connections
	KeepaliveTimeout          string           `json:"keepalive_timeout"`             // timeout in seconds
	Gzip                      string           `json:"gzip"`                          // on or off
	GzipMinLength             string           `json:"gzip_min_length"`               // min length to compress
	GzipCompLevel             string           `json:"gzip_comp_level"`               // compression level
	ClientMaxBodySize         string           `json:"client_max_body_size"`          // max body size (with unit: k, m, g)
	ServerNamesHashBucketSize string           `json:"server_names_hash_bucket_size"` // hash bucket size
	ClientHeaderBufferSize    string           `json:"client_header_buffer_size"`     // header buffer size (with unit: k, m, g)
	ClientBodyBufferSize      string           `json:"client_body_buffer_size"`       // body buffer size (with unit: k, m, g)
	ProxyCache                ProxyCacheConfig `json:"proxy_cache,omitzero"`          // proxy cache settings
}

// UpdatePerfOpt updates the Nginx performance optimization settings
func UpdatePerfOpt(opt *PerfOpt) error {
	confPath := nginx.GetConfEntryPath()
	if confPath == "" {
		return ErrNginxConfPathEmpty
	}

	// Read the current configuration
	content, err := os.ReadFile(confPath)
	if err != nil {
		return fmt.Errorf("failed to read nginx.conf: %w", err)
	}

	// Parse the configuration
	conf, err := parser.ParseBytes(content, parser.Options{FilePath: confPath})
	if err != nil {
		return fmt.Errorf("failed to parse nginx.conf: %w", err)
	}

	// Process the configuration and update performance settings
	updateNginxConfig(conf.Block, opt)

	// Dump the updated configuration
	updatedConf := dumper.DumpBlock(conf.Block, dumper.IndentedStyle)

	if err = ensureProxyCacheDir(confPath, updatedConf, &opt.ProxyCache); err != nil {
		return err
	}

	return ngxConfig.Save(context.Background(), confPath, updatedConf, nil)
}

// ensureProxyCacheDir creates the cache directory of cache once content, the
// configuration naming it, passes validation, which keeps proxy_cache_path
// inside the directories nginx may write to.
func ensureProxyCacheDir(confPath, content string, cache *ProxyCacheConfig) error {
	dir := proxyCacheDir(cache)
	if dir == "" {
		return nil
	}
	if err := ngxConfig.ValidateConfigFile(confPath, content); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		logger.Error("failed to create proxy cache path", err)
	}
	return nil
}

// proxyCacheDir returns the cache directory to create for cache, or "" when
// the directive is not written or the path is not a plain absolute path. A
// plain path reaches the configuration as one token, so the directory created
// is the one validation checked.
func proxyCacheDir(cache *ProxyCacheConfig) string {
	if !cache.Enabled || cache.KeysZone == "" || !filepath.IsAbs(cache.Path) {
		return ""
	}
	if strings.ContainsAny(cache.Path, "\"'\\;{}$#") ||
		strings.ContainsFunc(cache.Path, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return ""
	}
	return cache.Path
}

// updateNginxConfig updates the performance settings in the Nginx configuration
func updateNginxConfig(block *ast.Block, opt *PerfOpt) {
	if block == nil {
		return
	}

	// Update main context directives
	updateOrAddDirective(block, "worker_processes", opt.WorkerProcesses)

	// Look for events, http, and other blocks
	for _, directive := range block.Directives {
		if directive.Name == "events" && directive.Block != nil {
			// Update events block directives
			updateOrAddDirective(directive.Block, "worker_connections", opt.WorkerConnections)
		} else if directive.Name == "http" && directive.Block != nil {
			// Update http block directives
			httpBlock := directive.Block
			updateOrAddDirective(httpBlock, "keepalive_timeout", opt.KeepaliveTimeout)
			updateOrAddDirective(httpBlock, "gzip", opt.Gzip)
			updateOrAddDirective(httpBlock, "gzip_min_length", opt.GzipMinLength)
			updateOrAddDirective(httpBlock, "gzip_comp_level", opt.GzipCompLevel)
			updateOrAddDirective(httpBlock, "client_max_body_size", opt.ClientMaxBodySize)
			updateOrAddDirective(httpBlock, "server_names_hash_bucket_size", opt.ServerNamesHashBucketSize)
			updateOrAddDirective(httpBlock, "client_header_buffer_size", opt.ClientHeaderBufferSize)
			updateOrAddDirective(httpBlock, "client_body_buffer_size", opt.ClientBodyBufferSize)

			// Handle proxy_cache_path directive
			updateOrRemoveProxyCachePath(httpBlock, &opt.ProxyCache)
		}
	}
}

// updateOrAddDirective updates a directive if it exists, or adds it to the block if it doesn't.
// Every directive set here takes plain words, so whitespace in value separates
// arguments, as in "65 60" for keepalive_timeout. Arguments of an existing
// directive beyond those in value are kept.
func updateOrAddDirective(block *ast.Block, name string, value string) {
	args := strings.Fields(value)
	if len(args) == 0 {
		return
	}

	// Search for existing directive
	for _, directive := range block.Directives {
		if directive.Name == name {
			// Update existing directive
			for i, arg := range args {
				if !directive.SetParam(i, arg) {
					directive.AddParam(arg)
				}
			}
			return
		}
	}

	block.AddDirective(ast.NewDirective(name, args...))
}

// updateOrRemoveProxyCachePath adds, updates or removes the proxy_cache_path directive the settings
// were read from. Any other proxy_cache_path is left alone.
func updateOrRemoveProxyCachePath(block *ast.Block, proxyCache *ProxyCacheConfig) {
	index := proxyCachePathIndex(block, proxyCache)

	// If not enabled, remove the directive if it exists
	if !proxyCache.Enabled {
		if index >= 0 {
			block.Directives = slices.Delete(block.Directives, index, index+1)
		}
		return
	}

	// If enabled, build the proxy_cache_path directive with all parameters
	params := make([]string, 0)

	// The first parameter is the path (required)
	if proxyCache.Path != "" {
		params = append(params, proxyCache.Path)
	} else {
		// No path specified, can't add the directive
		return
	}

	// Add optional parameters
	if proxyCache.Levels != "" {
		params = append(params, "levels="+proxyCache.Levels)
	}

	if proxyCache.UseTempPath != "" {
		params = append(params, "use_temp_path="+proxyCache.UseTempPath)
	}

	if proxyCache.KeysZone != "" {
		params = append(params, "keys_zone="+proxyCache.KeysZone)
	} else {
		// keys_zone is required, can't add the directive without it
		return
	}

	if proxyCache.Inactive != "" {
		params = append(params, "inactive="+proxyCache.Inactive)
	}

	if proxyCache.MaxSize != "" {
		params = append(params, "max_size="+proxyCache.MaxSize)
	}

	if proxyCache.MinFree != "" {
		params = append(params, "min_free="+proxyCache.MinFree)
	}

	if proxyCache.ManagerFiles != "" {
		params = append(params, "manager_files="+proxyCache.ManagerFiles)
	}

	if proxyCache.ManagerSleep != "" {
		params = append(params, "manager_sleep="+proxyCache.ManagerSleep)
	}

	if proxyCache.ManagerThreshold != "" {
		params = append(params, "manager_threshold="+proxyCache.ManagerThreshold)
	}

	if proxyCache.LoaderFiles != "" {
		params = append(params, "loader_files="+proxyCache.LoaderFiles)
	}

	if proxyCache.LoaderSleep != "" {
		params = append(params, "loader_sleep="+proxyCache.LoaderSleep)
	}

	if proxyCache.LoaderThreshold != "" {
		params = append(params, "loader_threshold="+proxyCache.LoaderThreshold)
	}

	directive := ast.NewDirective("proxy_cache_path", params...)
	if index < 0 {
		block.AddDirective(directive)
		return
	}
	block.Directives[index].Parameters = directive.Parameters
}

// proxyCachePathIndex returns the position in block of the proxy_cache_path
// directive proxyCache describes, or -1 when there is none. When its zone is no
// longer in the file, for example because the dialog missed the answer to a
// save, the current path and zone name are tried next.
func proxyCachePathIndex(block *ast.Block, proxyCache *ProxyCacheConfig) int {
	first, current := -1, -1
	for i, directive := range block.Directives {
		if directive.Name != "proxy_cache_path" {
			continue
		}
		var existing ProxyCacheConfig
		readProxyCachePath(directive, &existing)

		if proxyCache.LoadedZone != "" && existing.LoadedZone == proxyCache.LoadedZone {
			return i
		}
		if current < 0 && (existing.Path == proxyCache.Path ||
			existing.LoadedZone != "" && existing.LoadedZone == zoneName(proxyCache.KeysZone)) {
			current = i
		}
		if first < 0 {
			first = i
		}
	}
	if current >= 0 {
		return current
	}

	// Settings without a loaded zone mean the first directive. Do not remove it
	// for settings that name another cache.
	if proxyCache.LoadedZone == "" && (proxyCache.Enabled || proxyCache.Path == "" && proxyCache.KeysZone == "") {
		return first
	}
	return -1
}

// zoneName returns the name in a keys_zone value such as "name:10m".
func zoneName(keysZone string) string {
	name, _, _ := strings.Cut(keysZone, ":")
	return name
}
