package audit

import (
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/helper"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/snippet"
	"github.com/0xJacky/Nginx-UI/internal/template"
)

// configFileRoutes read or write the content of configuration files, or
// their history, in the request or response body. The MCP endpoints carry the
// nginx_config_* tools, whose arguments name the file the same way, and a
// cluster config sync names each replicated file by base_dir and name.
var configFileRoutes = map[string]struct{}{
	"GET /api/config":             {},
	"POST /api/config":            {},
	"POST /api/configs":           {},
	"POST /api/config_sync_batch": {},
	"GET /api/config_histories":   {},
	"POST /mcp":                   {},
	"POST /mcp_message":           {},
}

// availableFileRoutes read or save one file of a directory under the
// configuration root. The route names the file by its :name parameter.
var availableFileRoutes = map[string]string{
	"GET /api/sites/:name":    "sites-available",
	"POST /api/sites/:name":   "sites-available",
	"GET /api/streams/:name":  "streams-available",
	"POST /api/streams/:name": "streams-available",
}

// snippetRoutes read or save snippets, which are files of the configuration
// root too. The function reports whether the request concerns a secret one.
var snippetRoutes = map[string]func(snapshot *requestSnapshot, reqBody, respBody string) bool{
	"GET /api/snippets":               listsSecretSnippet,
	"GET /api/templates/blocks":       listsSecretSnippet,
	"GET /api/snippets/:file":         namesSecretSnippet,
	"POST /api/snippets":              namesSecretSnippet,
	"POST /api/snippets/:file":        namesSecretSnippet,
	"GET /api/templates/block/:name":  rendersSecretSnippet,
	"POST /api/templates/block/:name": rendersSecretSnippet,
}

// ConfigFileRoutes lists the "METHOD /route/template" keys whose bodies are
// redacted from audit logs when they carry a secret file.
func ConfigFileRoutes() []string {
	routes := make([]string, 0, len(configFileRoutes)+len(availableFileRoutes)+len(snippetRoutes))
	for route := range configFileRoutes {
		routes = append(routes, route)
	}
	for route := range availableFileRoutes {
		routes = append(routes, route)
	}
	for route := range snippetRoutes {
		routes = append(routes, route)
	}
	sort.Strings(routes)
	return routes
}

// mcpConfigToolPrefix names the MCP configuration tools (mcp/config).
const mcpConfigToolPrefix = "nginx_config_"

// configPathQueryKeys and configPathFields are where these routes name the
// target file: the query for reads, the JSON body for writes and MCP tool
// arguments, and the response for history entries.
var (
	configPathQueryKeys = []string{"path", "filepath"}
	configPathFields    = map[string]struct{}{
		"path":          {},
		"filepath":      {},
		"file_path":     {},
		"relative_path": {},
		"name":          {},
	}
)

// targetsSecretConfigFile reports whether a configuration request reads or
// writes a secret file: a private key, a password file, or a file a secret
// directive references. The decision uses only the request and the bodies, so
// it also holds for requests proxied to a remote node, where no local handler
// runs. Directive references are only known for local files; a proxied request
// relies on the file extension and on content inspection instead.
func targetsSecretConfigFile(snapshot *requestSnapshot, reqBody, respBody string) bool {
	route := snapshot.method + " " + snapshot.fullPath
	if dir, ok := availableFileRoutes[route]; ok {
		return isSecretAvailableFile(snapshot, dir)
	}
	if concernsSecret, ok := snippetRoutes[route]; ok {
		return concernsSecret(snapshot, reqBody, respBody)
	}
	if _, ok := configFileRoutes[route]; !ok {
		return false
	}
	if snapshot.method == http.MethodPost && losesFileNames(snapshot.fullPath, reqBody, respBody) {
		return true
	}
	// Other MCP tools cannot return a configuration file's content, and their
	// "name" argument is the tool name, so skip the file lookup for them.
	if (snapshot.fullPath == "/mcp" || snapshot.fullPath == "/mcp_message") &&
		!strings.Contains(reqBody, `"`+mcpConfigToolPrefix) {
		return false
	}

	// names are relative to the configuration root even with a leading slash,
	// candidates are absolute then.
	var candidates, names []string
	query := snapshot.url.Query()
	for _, key := range configPathQueryKeys {
		if value := query.Get(key); value != "" {
			decoded, _ := helper.DecodePathParam(value)
			candidates = append(candidates, decoded)
		}
	}
	listsOnly := onlyListsConfigs(reqBody)
	for _, body := range []string{reqBody, respBody} {
		fields := jsonStringValues(body)
		for name, values := range fields {
			// A directory to list and the files a cluster sync reports are
			// relative to the root like a name.
			if name == "name" ||
				name == "relative_path" && listsOnly ||
				name == "path" && snapshot.fullPath == "/api/config_sync_batch" {
				names = append(names, values...)
			} else if _, ok := configPathFields[name]; ok {
				candidates = append(candidates, values...)
			}
		}
		// AddConfig and a cluster config sync name files by base_dir and name.
		for _, baseDir := range fields["base_dir"] {
			for _, name := range fields["name"] {
				names = append(names, filepath.Join(baseDir, name))
			}
		}
	}

	var references *config.SecretReferences
	for i, candidate := range append(candidates, names...) {
		if candidate == "" {
			continue
		}
		if config.IsSecretFileContent(candidate, nil) {
			return true
		}
		if snapshot.proxied {
			continue
		}
		// A file that does not resolve counts as a secret: the remote target that
		// holds it may be unreachable, and the request may already carry its
		// content.
		absPath, err := config.ResolveAbsoluteOrRelativeConfPath(candidate)
		if err != nil && i >= len(candidates) {
			absPath, err = config.ResolveConfPath(candidate)
		}
		if err != nil {
			return true
		}
		if references == nil {
			references = config.SecretFileReferences()
		}
		if config.IsSecretFile(absPath, nil, references) {
			return true
		}
	}
	return false
}

// onlyListsConfigs reports whether every configuration tool a request calls is
// the one that lists a directory, which takes "/" as the root.
func onlyListsConfigs(reqBody string) bool {
	lists := false
	for _, name := range completeStringValues(reqBody)["name"] {
		if name == mcpConfigToolPrefix+"list" {
			lists = true
		} else if strings.HasPrefix(name, mcpConfigToolPrefix) {
			return false
		}
	}
	return lists
}

// losesFileNames reports whether the bodies of a save were cut off before they named
// every file whose content they carry. Clients may send the content first, and
// then nothing in the record tells which file it belongs to.
func losesFileNames(fullPath, reqBody, respBody string) bool {
	fields := completeStringValues(reqBody)
	if !strings.HasSuffix(reqBody, truncatedSuffix) {
		// cosy leaves out a request body of another media type, and the answer
		// to a save names the path after the content.
		return (fullPath == "/api/config" || fullPath == "/api/configs") &&
			len(fields["path"])+len(fields["name"]) == 0 &&
			strings.HasSuffix(respBody, truncatedSuffix) &&
			len(completeStringValues(respBody)["filepath"]) == 0
	}
	contents := strings.Count(reqBody, `"content"`)
	var named int
	switch fullPath {
	case "/api/config":
		named = len(fields["path"])
	case "/api/configs", "/api/config_sync_batch":
		named = min(len(fields["base_dir"]), len(fields["name"]))
	case "/mcp", "/mcp_message":
		// One of the names is the tool name.
		tools := 0
		for _, name := range fields["name"] {
			if strings.HasPrefix(name, mcpConfigToolPrefix) {
				tools++
			}
		}
		if tools == 0 {
			// The name of the tool may be cut off as well.
			return contents > 0 || len(fields["name"]) == 0
		}
		named = len(fields["relative_path"]) + min(len(fields["base_dir"]), len(fields["name"])-tools)
	default:
		return false
	}
	return named < max(contents, 1)
}

// isSecretAvailableFile reports whether the file a site or stream route names
// is a secret file. A local name is resolved the way the handlers do, and one
// that does not resolve counts as a secret: the remote target that holds the
// file may be unreachable, and the request may already carry its content. The
// node that answers a proxied request ignores surrounding spaces and trailing
// slashes in the name, so they are removed before its extension is checked.
func isSecretAvailableFile(snapshot *requestSnapshot, dir string) bool {
	name := helper.UnescapeURL(snapshot.nameParam)
	if snapshot.proxied {
		return config.IsSecretFileContent(filepath.Clean(strings.TrimSpace(name)), nil)
	}
	path, err := config.ResolveConfPathInDir(dir, name)
	if err != nil {
		return true
	}
	return config.IsSecretFile(path, nil, config.SecretFileReferences())
}

// namesSecretSnippet reports whether the snippet a request reads or saves is
// secret. A save names the file in its body when it creates or renames one, and
// the answer repeats the name. A save that was cut off before the name, or a
// create that does not name its file as "file", counts as secret unless the
// answer has the name.
func namesSecretSnippet(snapshot *requestSnapshot, reqBody, respBody string) bool {
	var files []string
	for _, body := range []string{reqBody, respBody} {
		for _, file := range completeStringValues(body)["file"] {
			// An empty name leaves the file where it is.
			if file != "" {
				files = append(files, file)
			}
		}
	}
	unnamed := snapshot.fileParam == "" && strings.HasPrefix(strings.TrimSpace(reqBody), "{")
	if len(files) == 0 && (unnamed || strings.HasSuffix(reqBody, truncatedSuffix)) {
		return true
	}
	if snapshot.fileParam != "" {
		files = append(files, snapshot.fileParam)
	}
	return anySecretSnippet(snapshot, files)
}

// rendersSecretSnippet reports whether a template request renders a secret
// snippet. The other block templates are not files of the configuration root.
func rendersSecretSnippet(snapshot *requestSnapshot, _, _ string) bool {
	return snapshot.url.Query().Get("origin") == template.OriginCustom &&
		anySecretSnippet(snapshot, []string{snapshot.nameParam})
}

// listsSecretSnippet reports whether a list of snippets, which shows what their
// headers hold, covers a secret one. The directory is read rather than the
// names in the answer, because a long answer is cut off. The snippets of
// another node are not known here, so its answer is judged by content only.
func listsSecretSnippet(snapshot *requestSnapshot, _, _ string) bool {
	if snapshot.proxied {
		return false
	}
	entries, err := nginx.ReadDir(snippet.Dir())
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	references := config.SecretFileReferences()
	known, marks := snippetKeyMarks.Load(), map[string]snippetKeyMark{}
	secret := false
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !snippet.ValidFile(entry.Name()) {
			continue
		}
		path := filepath.Join(snippet.Dir(), entry.Name())
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return true
		}
		var mark snippetKeyMark
		if known != nil {
			mark = (*known)[path]
		}
		if mark.modTime.IsZero() || mark.size != info.Size() || !mark.modTime.Equal(info.ModTime()) {
			holdsKey, err := holdsPrivateKey(path)
			if err != nil {
				return true
			}
			mark = snippetKeyMark{size: info.Size(), modTime: info.ModTime(), holdsKey: holdsKey}
		}
		marks[path] = mark
		secret = secret || mark.holdsKey || config.IsSecretFile(path, nil, references)
	}
	snippetKeyMarks.Store(&marks)
	return secret
}

// snippetKeyMark remembers whether a snippet holds a private key until its size
// or modification time changes, so a list does not read every snippet again,
// which on a remote target is a round trip each.
type snippetKeyMark struct {
	size     int64
	modTime  time.Time
	holdsKey bool
}

// snippetKeyMarks holds the marks of the last list, by path.
var snippetKeyMarks atomic.Pointer[map[string]snippetKeyMark]

// maxJudgedSnippetBytes bounds what is read of a snippet, far above the size
// Nginx UI saves. A larger one cannot be judged and counts as secret.
const maxJudgedSnippetBytes = 16 << 20

// holdsPrivateKey reports whether the content of a snippet marks it as a
// private key. A list or a rendered template may show the key without the lines
// that mark it. A snippet that does not exist holds none.
func holdsPrivateKey(path string) (bool, error) {
	content, err := nginx.ReadRegularFile(path, maxJudgedSnippetBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return containsPrivateKey(string(content)), err
}

// anySecretSnippet reports whether one of the snippets is a secret file, by the
// directives that name it or by its content.
func anySecretSnippet(snapshot *requestSnapshot, files []string) bool {
	var references *config.SecretReferences
	for _, file := range files {
		// The handlers refuse such a name, but the request may carry content.
		if !snippet.ValidFile(file) {
			return true
		}
		if snapshot.proxied {
			continue
		}
		path := filepath.Join(snippet.Dir(), file)
		if holdsKey, err := holdsPrivateKey(path); holdsKey || err != nil {
			return true
		}
		if references == nil {
			references = config.SecretFileReferences()
		}
		if config.IsSecretFile(path, nil, references) {
			return true
		}
	}
	return false
}

// containsPrivateKey reports whether a body carries PEM private key material,
// whatever route it came through.
func containsPrivateKey(body string) bool {
	return body != "" && config.IsSecretFileContent("", []byte(body))
}

// jsonStringValues collects the string values of JSON object members by
// member name. Values are returned as they appear in the JSON text; config
// paths rarely need escapes, and an escaped path only misses the reference
// lookup, not the extension and content checks.
func jsonStringValues(body string) map[string][]string {
	return stringValues(body, false)
}

// completeStringValues is jsonStringValues without a value that was cut off.
func completeStringValues(body string) map[string][]string {
	return stringValues(body, true)
}

func stringValues(body string, onlyComplete bool) map[string][]string {
	values := map[string][]string{}
	for _, match := range jsonStringField.FindAllStringSubmatch(body, -1) {
		complete := match[3] == `"`
		if onlyComplete && !complete {
			continue
		}
		value := match[0][len(`"`+match[1]+`"`+match[2]+`"`):]
		if complete && len(value) > 0 {
			value = value[:len(value)-1]
		}
		values[match[1]] = append(values[match[1]], value)
	}
	return values
}
