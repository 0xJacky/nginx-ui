package nginx

import (
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/elliotchance/orderedmap/v3"
)

const (
	ModuleStream = "stream"
)

type Module struct {
	Name    string `json:"name"`
	Params  string `json:"params,omitempty"`
	Dynamic bool   `json:"dynamic"`
	Loaded  bool   `json:"loaded"`
}

// pidFileState identifies the nginx process a module list was read from.
type pidFileState struct {
	path    string
	modTime int64
	size    int64
}

// modulesCache is replaced as a whole and never changed in place, so a list
// that was handed out stays safe to read.
var (
	modulesCache     = orderedmap.NewOrderedMap[string, *Module]()
	modulesPIDFile   pidFileState
	modulesCacheLock sync.RWMutex
)

func setModulesCache(modules *orderedmap.OrderedMap[string, *Module], pidFile pidFileState) {
	modulesCacheLock.Lock()
	defer modulesCacheLock.Unlock()
	modulesCache, modulesPIDFile = modules, pidFile
}

func clearModulesCache() {
	setModulesCache(orderedmap.NewOrderedMap[string, *Module](), pidFileState{})
}

// ClearModulesCache makes the next lookup ask nginx again which modules it is
// built with and which ones its configuration loads.
func ClearModulesCache() {
	nginxTOutputCache.set("")
	clearModulesCache()
}

// readPIDFile reports false when the PID file is missing or belongs to a
// container or SSH target, where the module list cannot be tied to a process.
func readPIDFile() (pidFileState, bool) {
	path := GetPIDPath()
	info, err := os.Stat(path)
	if err != nil {
		return pidFileState{}, false
	}
	return pidFileState{path: path, modTime: info.ModTime().UnixNano(), size: info.Size()}, true
}

// markLoadedModules adds what the load_module lines of the nginx -T output
// configOutput load, including modules nginx -V does not name because they were
// installed on their own.
func markLoadedModules(modules *orderedmap.OrderedMap[string, *Module], configOutput string) {
	for _, match := range findLoadModuleStatements(configOutput) {
		name := normalizeModuleNameFromLoadModule(match[1])
		if module, ok := modules.Get(name); ok {
			module.Loaded = true
			continue
		}
		modules.Set(name, &Module{Name: name, Dynamic: true, Loaded: true})
	}
}

// GetLoadModuleRegex returns a compiled regular expression to match nginx load_module statements.
// It matches both quoted and unquoted module paths:
//   - load_module "/usr/local/nginx/modules/ngx_stream_module.so";
//   - load_module modules/ngx_http_upstream_fair_module.so;
//
// The regex captures the module name (without path and extension).
func GetLoadModuleRegex() *regexp.Regexp {
	// Pattern explanation:
	// load_module\s+ - matches "load_module" followed by whitespace
	// "? - optional opening quote
	// (?:[^"\s]+/)? - non-capturing group for optional path (any non-quote, non-space chars ending with /)
	// ([a-zA-Z0-9_-]+) - capturing group for module name
	// \.so - matches ".so" extension
	// "? - optional closing quote
	// \s*; - optional whitespace followed by semicolon
	return loadModuleRe
}

var loadModuleRe = regexp.MustCompile(`load_module\s+"?(?:[^"\s]+/)?([a-zA-Z0-9_-]+)\.so"?\s*;`)

// findLoadModuleStatements returns the load_module matches of nginx -T output.
// nginx -T dumps the configuration files as written, so commented lines are
// skipped: a commented out load_module does not load its module.
func findLoadModuleStatements(output string) [][]string {
	var matches [][]string
	for _, line := range strings.Split(output, "\n") {
		if isCommentedLine(line) {
			continue
		}
		matches = append(matches, loadModuleRe.FindAllStringSubmatch(line, -1)...)
	}

	return matches
}

// normalizeModuleNameFromLoadModule converts a module name from load_module statement
// to match the format used in configure arguments.
// Examples:
//   - "ngx_stream_module" -> "stream"
//   - "ngx_http_geoip_module" -> "http_geoip"
//   - "ngx_stream_geoip_module" -> "stream_geoip"
//   - "ngx_http_image_filter_module" -> "http_image_filter"
func normalizeModuleNameFromLoadModule(moduleName string) string {
	// Remove "ngx_" prefix if present
	normalized := strings.TrimPrefix(moduleName, "ngx_")

	// Remove "_module" suffix if present
	normalized = strings.TrimSuffix(normalized, "_module")

	return normalized
}

// normalizeModuleNameFromConfigure converts a module name from configure arguments
// to a consistent format for internal use.
// Examples:
//   - "stream" -> "stream"
//   - "http_geoip_module" -> "http_geoip"
//   - "http_image_filter_module" -> "http_image_filter"
func normalizeModuleNameFromConfigure(moduleName string) string {
	// Remove "_module" suffix if present to keep consistent format
	normalized := strings.TrimSuffix(moduleName, "_module")

	return normalized
}

// getExpectedLoadModuleName converts a configure argument module name
// to the expected load_module statement module name.
// Examples:
//   - "stream" -> "ngx_stream_module"
//   - "http_geoip" -> "ngx_http_geoip_module"
//   - "stream_geoip" -> "ngx_stream_geoip_module"
func getExpectedLoadModuleName(configureModuleName string) string {
	normalized := normalizeModuleNameFromConfigure(configureModuleName)
	return "ngx_" + normalized + "_module"
}

// normalizeAddModuleName converts a module name from --add-module arguments
// to a consistent format for internal use.
// Examples:
//   - "ngx_devel_kit" -> "devel_kit"
//   - "echo-nginx-module" -> "echo_nginx"
//   - "headers-more-nginx-module" -> "headers_more_nginx"
//   - "ngx_lua" -> "lua"
//   - "set-misc-nginx-module" -> "set_misc_nginx"
//   - "ngx_stream_lua" -> "stream_lua"
func normalizeAddModuleName(addModuleName string) string {
	// Convert dashes to underscores
	normalized := strings.ReplaceAll(addModuleName, "-", "_")

	// Remove common prefixes
	normalized = strings.TrimPrefix(normalized, "ngx_")

	// Remove common suffixes - prioritize longer suffixes first
	if strings.HasSuffix(normalized, "_nginx_module") {
		// For modules ending with "_nginx_module", remove only "_module" to keep "_nginx"
		normalized = strings.TrimSuffix(normalized, "_module")
	} else if strings.HasSuffix(normalized, "_module") {
		normalized = strings.TrimSuffix(normalized, "_module")
	}

	return normalized
}

// GetModules returns the modules nginx is built with or loads.
func GetModules() *orderedmap.OrderedMap[string, *Module] {
	pidFile, readable := readPIDFile()

	modulesCacheLock.RLock()
	cached, cachedPIDFile := modulesCache, modulesPIDFile
	modulesCacheLock.RUnlock()

	sameProcess := readable && pidFile == cachedPIDFile
	if cached.Len() > 0 && sameProcess && IsRunning() {
		return cached
	}
	// Nginx was restarted outside of Nginx UI, perhaps to load a module.
	if readable && cachedPIDFile.path != "" && !sameProcess {
		nginxTOutputCache.set("")
	}

	modules := parseConfigureModules(getNginxV())
	markLoadedModules(modules, getNginxT())
	setModulesCache(modules, pidFile)
	return modules
}

var (
	// configureModuleRe finds the --with- parameters with their values.
	configureModuleRe = regexp.MustCompile(`--with-([a-zA-Z0-9_-]+)(?:_module)?(?:=([^"'\s]+|"[^"]*"|'[^']*'))?`)
	// addModuleRe matches parameters like --add-module=../ngx_devel_kit-0.3.3
	// or --add-module=../echo-nginx-module-0.63.
	addModuleRe = regexp.MustCompile(`--add-module=(?:[^/\s]+/)?([^/\s-]+(?:-[^/\s-]+)*)-[0-9.]+`)
)

// parseConfigureModules reads the modules from the configure arguments in the
// output of nginx -V. Dynamic modules are listed as not loaded.
func parseConfigureModules(out string) *orderedmap.OrderedMap[string, *Module] {
	modules := orderedmap.NewOrderedMap[string, *Module]()

	for _, match := range configureModuleRe.FindAllStringSubmatch(out, -1) {
		name := match[1]
		params := strings.TrimPrefix(match[2], "'")
		params = strings.TrimPrefix(params, "\"")
		params = strings.TrimSuffix(params, "'")
		params = strings.TrimSuffix(params, "\"")

		// Configuration options, not modules.
		if name == "cc-opt" || name == "ld-opt" || name == "prefix" {
			modules.Set(name, &Module{Name: name, Params: params, Loaded: true})
			continue
		}

		dynamic := strings.Contains(out, "--with-"+name+"=dynamic") ||
			strings.Contains(out, "--with-"+name+"_module=dynamic")
		if params == "dynamic" {
			params = ""
		}

		name = normalizeModuleNameFromConfigure(name)
		modules.Set(name, &Module{Name: name, Params: params, Dynamic: dynamic, Loaded: !dynamic})
	}

	// --add-module compiles a module in, so it is always loaded.
	for _, match := range addModuleRe.FindAllStringSubmatch(out, -1) {
		name := normalizeAddModuleName(match[1])
		modules.Set(name, &Module{Name: name, Loaded: true})
	}

	return modules
}

// IsModuleLoaded checks if a module is loaded in Nginx
func IsModuleLoaded(module string) bool {
	status, exists := GetModules().Get(module)
	return exists && status.Loaded
}
