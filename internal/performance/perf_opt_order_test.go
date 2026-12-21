package performance

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

// packagedNginxConf is the nginx.conf of the nginx.org packages. access_log
// names the format log_format defines, so nginx needs them in this order.
const packagedNginxConf = `user  nginx;
worker_processes  auto;

error_log  /var/log/nginx/error.log notice;
pid        /run/nginx.pid;

events {
    worker_connections  1024;
}

http {
    include       /etc/nginx/mime.types;
    default_type  application/octet-stream;

    log_format  main  '$remote_addr - $remote_user [$time_local] "$request" '
                      '$status $body_bytes_sent "$http_referer" '
                      '"$http_user_agent" "$http_x_forwarded_for"';

    access_log  /var/log/nginx/access.log  main;

    sendfile        on;
    #tcp_nopush     on;

    keepalive_timeout  65;

    #gzip  on;

    include /etc/nginx/conf.d/*.conf;
}
`

// denyBeforeAllowConf refuses 127.0.0.1. nginx applies the first access rule
// that matches, so the reverse order lets it in.
const denyBeforeAllowConf = `events {
    worker_connections 1024;
}
http {
    deny 127.0.0.1;
    allow all;
    server {
        listen 8080;
        location / {
            root /usr/share/nginx/html;
        }
    }
}
`

const twoCachesConf = `events {
    worker_connections 1024;
}
http {
    # pages
    proxy_cache_path /var/cache/nginx/one levels=1:2 keys_zone=one:1m;
    # images
    proxy_cache_path /var/cache/nginx/two levels=1:2 keys_zone=two:1m;
    server {
        listen 8080;
        location /b {
            proxy_cache two;
            proxy_pass http://127.0.0.1:82;
        }
    }
}
`

const quotedCacheConf = `events {
    worker_connections 1024;
}
http {
    keepalive_timeout 65 60;
    proxy_cache_path "/var/cache/nginx/one" 'levels=1:2' "keys_zone=one:1m";
}
`

// loadDialog returns the payload the performance dialog posts when it saves
// the settings it loaded from content without changing any.
func loadDialog(t *testing.T, content string) *PerfOpt {
	t.Helper()

	info := readBack(t, content)
	workerProcesses := strconv.Itoa(info.WorkerProcesses)
	if info.ProcessMode == "auto" {
		workerProcesses = "auto"
	}

	return &PerfOpt{
		WorkerProcesses:           workerProcesses,
		WorkerConnections:         strconv.Itoa(info.WorkerConnections),
		KeepaliveTimeout:          info.KeepaliveTimeout,
		Gzip:                      info.Gzip,
		GzipMinLength:             strconv.Itoa(info.GzipMinLength),
		GzipCompLevel:             strconv.Itoa(info.GzipCompLevel),
		ClientMaxBodySize:         info.ClientMaxBodySize,
		ServerNamesHashBucketSize: info.ServerNamesHashBucketSize,
		ClientHeaderBufferSize:    info.ClientHeaderBufferSize,
		ClientBodyBufferSize:      info.ClientBodyBufferSize,
		ProxyCache:                info.ProxyCache,
	}
}

// httpDirectiveNames returns the names of the directives in the http block.
func httpDirectiveNames(t *testing.T, content string) []string {
	t.Helper()

	conf, err := parser.ParseString(content)
	if err != nil {
		t.Fatalf("failed to parse config: %v\n%s", err, content)
	}

	var names []string
	for _, http := range conf.DirectivesByName("http") {
		for _, d := range http.Block.Directives {
			names = append(names, d.Name)
		}
	}
	return names
}

// cachePaths returns the arguments of every proxy_cache_path, as written in
// the file.
func cachePaths(t *testing.T, content string) []string {
	t.Helper()

	var paths []string
	for _, d := range findHTTPDirectives(t, content, "proxy_cache_path") {
		paths = append(paths, strings.Join(d.ParamRaws(), " "))
	}
	return paths
}

func TestUpdateNginxConfig_KeepsDirectiveOrder(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"nginx.org package", packagedNginxConf},
		{"nginx source", stockNginxConf},
		{"deny before allow", denyBeforeAllowConf},
		{"two caches", twoCachesConf},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opt := loadDialog(t, tt.content)
			opt.WorkerConnections = "2048"

			out := applyPerfOpt(t, tt.content, opt)

			// Directives the file did not have follow the existing ones.
			want := httpDirectiveNames(t, tt.content)
			got := httpDirectiveNames(t, out)
			if len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
				t.Errorf("http directives = %v, want them to start with %v\n%s", got, want, out)
			}
			if info := readBack(t, out); info.WorkerConnections != 2048 {
				t.Errorf("WorkerConnections = %d, want 2048", info.WorkerConnections)
			}
		})
	}
}

func TestUpdateNginxConfig_SavingTwiceChangesNothing(t *testing.T) {
	const wrappedCacheConf = `events {
}
http {
    proxy_cache_path /var/cache/nginx/one # pages
                     levels=1:2
                     # shared by all sites
                     keys_zone=one:1m; # keep
    gzip on;
}
`

	tests := []struct {
		name    string
		content string
	}{
		{"nginx.org package", packagedNginxConf},
		{"deny before allow", denyBeforeAllowConf},
		{"two caches", twoCachesConf},
		{"quoted cache", quotedCacheConf},
		{"wrapped cache with comments", wrappedCacheConf},
		{"no http block", "worker_processes 1;\nevents {\n}\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			once := applyPerfOpt(t, tt.content, loadDialog(t, tt.content))
			if got, want := strings.Count(once, "#"), strings.Count(tt.content, "#"); got != want {
				t.Errorf("%d comments after the save, want %d:\n%s", got, want, once)
			}
			twice := applyPerfOpt(t, once, loadDialog(t, once))
			if once != twice {
				t.Errorf("second save changed the file:\n%s\nafter the first:\n%s", twice, once)
			}
		})
	}
}

func TestUpdateNginxConfig_NoHTTPBlock(t *testing.T) {
	const content = "worker_processes 1;\nevents {\n    worker_connections 512;\n}\n"

	opt := loadDialog(t, content)
	opt.WorkerProcesses = "4"
	opt.ProxyCache.Enabled = true

	want := "worker_processes 4;\nevents {\n    worker_connections 512;\n}"
	if out := applyPerfOpt(t, content, opt); out != want {
		t.Errorf("updated config = %q, want %q", out, want)
	}
}

func TestUpdateNginxConfig_ProxyCacheUpdatesOnlyTheLoadedOne(t *testing.T) {
	const two = "/var/cache/nginx/two levels=1:2 keys_zone=two:1m"

	opt := loadDialog(t, twoCachesConf)
	if opt.ProxyCache.KeysZone != "one:1m" {
		t.Fatalf("dialog loaded zone %q, want the first one", opt.ProxyCache.KeysZone)
	}
	opt.ProxyCache.KeysZone = "one:8m"

	out := applyPerfOpt(t, twoCachesConf, opt)

	want := []string{
		"/var/cache/nginx/one levels=1:2 use_temp_path=off keys_zone=one:8m inactive=60m max_size=1g",
		two,
	}
	if got := cachePaths(t, out); !slices.Equal(got, want) {
		t.Errorf("proxy_cache_path = %q, want %q\n%s", got, want, out)
	}
	for _, comment := range []string{"# pages", "# images"} {
		if !strings.Contains(out, comment) {
			t.Errorf("comment %q is gone:\n%s", comment, out)
		}
	}
}

func TestUpdateNginxConfig_ProxyCacheDisabledKeepsOtherCaches(t *testing.T) {
	want := []string{"/var/cache/nginx/two levels=1:2 keys_zone=two:1m"}

	opt := loadDialog(t, twoCachesConf)
	opt.ProxyCache.Enabled = false

	out := applyPerfOpt(t, twoCachesConf, opt)
	if got := cachePaths(t, out); !slices.Equal(got, want) {
		t.Fatalf("proxy_cache_path = %q, want %q\n%s", got, want, out)
	}

	// The dialog stays open and posts the same settings when saved again.
	out = applyPerfOpt(t, out, opt)
	if got := cachePaths(t, out); !slices.Equal(got, want) {
		t.Errorf("proxy_cache_path after saving again = %q, want %q\n%s", got, want, out)
	}
}

// Switching the cache off after editing it in the same dialog still removes the
// cache the dialog loaded, and no other.
func TestUpdateNginxConfig_ProxyCacheDisabledAfterEditing(t *testing.T) {
	const oneCacheConf = `events {
}
http {
    proxy_cache_path /var/cache/nginx/one levels=1:2 keys_zone=one:1m;
}
`
	two := []string{"/var/cache/nginx/two levels=1:2 keys_zone=two:1m"}

	tests := []struct {
		name    string
		content string
		path    string
		zone    string
		want    []string
	}{
		{"path", twoCachesConf, "/var/cache/nginx/moved", "one:1m", two},
		{"zone name", twoCachesConf, "/var/cache/nginx/one", "renamed:1m", two},
		{"path and zone name", twoCachesConf, "/var/cache/nginx/moved", "renamed:1m", two},
		{"path of the other cache", twoCachesConf, "/var/cache/nginx/two", "renamed:1m", two},
		{"both cleared", twoCachesConf, "", "", two},
		{"path and zone name of the only cache", oneCacheConf, "/var/cache/nginx/moved", "renamed:1m", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opt := loadDialog(t, tt.content)
			opt.ProxyCache.Enabled = false
			opt.ProxyCache.Path = tt.path
			opt.ProxyCache.KeysZone = tt.zone

			out := applyPerfOpt(t, tt.content, opt)
			if got := cachePaths(t, out); !slices.Equal(got, tt.want) {
				t.Errorf("proxy_cache_path = %q, want %q\n%s", got, tt.want, out)
			}
		})
	}
}

// Switching the cache off, saving, switching it on again and saving in one
// dialog brings it back next to the other cache.
func TestUpdateNginxConfig_ProxyCacheDisabledAndEnabledAgain(t *testing.T) {
	opt := loadDialog(t, twoCachesConf)
	opt.ProxyCache.Enabled = false
	out := applyPerfOpt(t, twoCachesConf, opt)
	opt.ProxyCache.Enabled = true
	out = applyPerfOpt(t, out, opt)

	want := []string{
		"/var/cache/nginx/two levels=1:2 keys_zone=two:1m",
		"/var/cache/nginx/one levels=1:2 use_temp_path=off keys_zone=one:1m inactive=60m max_size=1g",
	}
	if got := cachePaths(t, out); !slices.Equal(got, want) {
		t.Errorf("proxy_cache_path = %q, want %q\n%s", got, want, out)
	}
}

// Saving again from the dialog that renamed the cache finds it by its new name,
// both to update and to remove it.
func TestUpdateNginxConfig_ProxyCacheSavedAgainAfterRenaming(t *testing.T) {
	opt := loadDialog(t, twoCachesConf)
	opt.ProxyCache.Path = "/var/cache/nginx/moved"
	opt.ProxyCache.KeysZone = "renamed:1m"

	out := applyPerfOpt(t, twoCachesConf, opt)
	opt.ProxyCache.KeysZone = "renamed:8m"
	out = applyPerfOpt(t, out, opt)

	want := []string{
		"/var/cache/nginx/moved levels=1:2 use_temp_path=off keys_zone=renamed:8m inactive=60m max_size=1g",
		"/var/cache/nginx/two levels=1:2 keys_zone=two:1m",
	}
	if got := cachePaths(t, out); !slices.Equal(got, want) {
		t.Errorf("proxy_cache_path = %q, want %q\n%s", got, want, out)
	}

	opt.ProxyCache.Enabled = false
	out = applyPerfOpt(t, out, opt)
	if got := cachePaths(t, out); !slices.Equal(got, want[1:]) {
		t.Errorf("proxy_cache_path after switching off = %q, want %q\n%s", got, want[1:], out)
	}
}

// A dialog that found no cache posts the defaults, switched off. A cache added
// to the file since then is not the one it shows.
func TestUpdateNginxConfig_ProxyCacheAddedMeanwhileIsKept(t *testing.T) {
	opt := loadDialog(t, denyBeforeAllowConf)

	out := applyPerfOpt(t, twoCachesConf, opt)
	if got := cachePaths(t, out); len(got) != 2 {
		t.Errorf("proxy_cache_path = %q, want both caches\n%s", got, out)
	}
}

func TestUpdateNginxConfig_QuotedProxyCachePath(t *testing.T) {
	opt := loadDialog(t, quotedCacheConf)
	if opt.ProxyCache.Path != "/var/cache/nginx/one" || opt.ProxyCache.Levels != "1:2" || opt.ProxyCache.KeysZone != "one:1m" {
		t.Errorf("ProxyCache = %+v, want the values without quotes", opt.ProxyCache)
	}

	out := applyPerfOpt(t, quotedCacheConf, opt)
	want := []string{"/var/cache/nginx/one levels=1:2 use_temp_path=off keys_zone=one:1m inactive=60m max_size=1g"}
	if got := cachePaths(t, out); !slices.Equal(got, want) {
		t.Errorf("proxy_cache_path = %q, want %q", got, want)
	}

	// A path that needs its quotes keeps them.
	spaced := strings.Replace(quotedCacheConf, "/nginx/one", "/my cache", 1)
	out = applyPerfOpt(t, spaced, loadDialog(t, spaced))
	if got := cachePaths(t, out); len(got) != 1 || !strings.HasPrefix(got[0], `"/var/cache/my cache" levels=1:2 `) {
		t.Errorf("proxy_cache_path = %q, want the path quoted once", got)
	}
}

func TestUpdateNginxConfig_KeepaliveTimeoutArguments(t *testing.T) {
	tests := []struct {
		name    string
		current string
		value   string // "" saves the loaded value
		want    string
	}{
		{"loaded and saved unchanged", "keepalive_timeout 65 60;", "", "65 60"},
		{"first changed, second kept", "keepalive_timeout 65 60;", "75s", "75s 60"},
		{"both changed", "keepalive_timeout 65 60;", "75s 70s", "75s 70s"},
		{"second added", "keepalive_timeout 65;", "65 60", "65 60"},
		{"directive added", "", "65 60", "65 60"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			content := "events {\n}\nhttp {\n    " + tt.current + "\n}\n"
			opt := loadDialog(t, content)
			if tt.value != "" {
				opt.KeepaliveTimeout = tt.value
			}

			out := applyPerfOpt(t, content, opt)

			directives := findHTTPDirectives(t, out, "keepalive_timeout")
			if len(directives) != 1 {
				t.Fatalf("keepalive_timeout appears %d times, want 1:\n%s", len(directives), out)
			}
			if got := strings.Join(directives[0].ParamRaws(), " "); got != tt.want {
				t.Errorf("keepalive_timeout %s, want %s", got, tt.want)
			}
		})
	}
}

// serverSettingsConf sets every tuning directive that is also valid outside
// the http block in a server or upstream.
const serverSettingsConf = `events {
    worker_connections 1024;
}
http {
    upstream backend {
        server 127.0.0.1:81;
        keepalive_timeout 5s;
    }
    server {
        listen 8080;
        keepalive_timeout 10s;
        gzip on;
        gzip_min_length 2048;
        gzip_comp_level 9;
        client_max_body_size 100m;
        client_header_buffer_size 8k;
        client_body_buffer_size 64k;
    }
}
`

// The dialog writes to the http block, so values of a server must not be
// loaded: the next save would apply them to every site.
func TestUpdateNginxConfig_ServerSettingsStayInTheServer(t *testing.T) {
	opt := loadDialog(t, serverSettingsConf)
	if opt.KeepaliveTimeout != "65s" || opt.Gzip != "off" || opt.GzipMinLength != "1" || opt.GzipCompLevel != "1" ||
		opt.ClientMaxBodySize != "1m" || opt.ClientHeaderBufferSize != "1k" || opt.ClientBodyBufferSize != "8k" {
		t.Errorf("loaded settings = %+v, want the defaults, not the values of the server", opt)
	}

	opt.ClientMaxBodySize = "20m"
	opt.KeepaliveTimeout = "75s"
	once := applyPerfOpt(t, serverSettingsConf, opt)

	reopened := loadDialog(t, once)
	if *reopened != *opt {
		t.Errorf("reopened dialog shows %+v, want the saved %+v", reopened, opt)
	}
	if twice := applyPerfOpt(t, once, reopened); twice != once {
		t.Errorf("second save changed the file:\n%s\nafter the first:\n%s", twice, once)
	}
}

// Text values are loaded as nginx reads them, so an unchanged save keeps them.
func TestUpdateNginxConfig_KeepsQuotedValues(t *testing.T) {
	const content = `events {
}
http {
    log_format x 'gzip off; client_max_body_size 5m;';
    gzip on;
    client_max_body_size '200m';
    client_body_buffer_size "16k" ;
}
`

	out := applyPerfOpt(t, content, loadDialog(t, content))

	for name, want := range map[string]string{
		"gzip":                    "on",
		"client_max_body_size":    "200m",
		"client_body_buffer_size": "16k",
	} {
		directives := findHTTPDirectives(t, out, name)
		if len(directives) != 1 || strings.Join(directives[0].ParamValues(), " ") != want {
			t.Errorf("%s is not %s after the save:\n%s", name, want, out)
		}
	}
}

// After a save the dialog names the cache it wrote by its new zone. Renaming
// the cache again from the same dialog then updates the cache the first save
// wrote instead of adding one next to it.
func TestUpdateNginxConfig_ProxyCacheRenamedTwiceInOneDialog(t *testing.T) {
	const oneCacheConf = `events {
}
http {
    proxy_cache_path /var/cache/nginx/one levels=1:2 keys_zone=one:1m;
}
`
	const two = "/var/cache/nginx/two levels=1:2 keys_zone=two:1m"

	tests := []struct {
		name    string
		content string
		others  []string
	}{
		{"only cache", oneCacheConf, nil},
		{"first of two", twoCachesConf, []string{two}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := tt.content
			opt := loadDialog(t, out)
			for _, name := range []string{"a", "b"} {
				opt.ProxyCache.Path = "/var/cache/nginx/" + name
				opt.ProxyCache.KeysZone = name + ":1m"
				out = applyPerfOpt(t, out, opt)

				// The zone the file now holds for this cache, as read back.
				if got := readBack(t, out).ProxyCache.LoadedZone; got != name {
					t.Fatalf("saving %s wrote zone %q first", name, got)
				}
				opt.ProxyCache.LoadedZone = name
			}

			want := append([]string{"/var/cache/nginx/b levels=1:2 use_temp_path=off keys_zone=b:1m inactive=60m max_size=1g"}, tt.others...)
			if got := cachePaths(t, out); !slices.Equal(got, want) {
				t.Errorf("proxy_cache_path = %q, want %q\n%s", got, want, out)
			}
		})
	}
}

// Settings whose loaded zone is gone from the file, such as those of a dialog
// that missed the answer to its last save, find the cache by its path or by
// its zone name.
func TestUpdateNginxConfig_ProxyCacheFoundByPathOrZone(t *testing.T) {
	const one = "/var/cache/nginx/one levels=1:2 keys_zone=one:1m"
	const two = "/var/cache/nginx/two levels=1:2 keys_zone=two:1m"

	tests := []struct {
		name string
		path string
		zone string
		want []string
	}{
		{
			"path of the second", "/var/cache/nginx/two", "renamed:1m",
			[]string{one, "/var/cache/nginx/two levels=1:2 use_temp_path=off keys_zone=renamed:1m inactive=60m max_size=1g"},
		},
		{
			"zone of the second", "/var/cache/nginx/moved", "two:8m",
			[]string{one, "/var/cache/nginx/moved levels=1:2 use_temp_path=off keys_zone=two:8m inactive=60m max_size=1g"},
		},
		{
			"neither", "/var/cache/nginx/new", "new:1m",
			[]string{one, two, "/var/cache/nginx/new levels=1:2 use_temp_path=off keys_zone=new:1m inactive=60m max_size=1g"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opt := loadDialog(t, twoCachesConf)
			opt.ProxyCache.LoadedZone = "gone"
			opt.ProxyCache.Path = tt.path
			opt.ProxyCache.KeysZone = tt.zone

			out := applyPerfOpt(t, twoCachesConf, opt)
			if got := cachePaths(t, out); !slices.Equal(got, tt.want) {
				t.Errorf("proxy_cache_path = %q, want %q\n%s", got, tt.want, out)
			}
		})
	}
}

// The dialog keeps what the user cleared after a save. Saving again from it,
// here a change of gzip only, writes the cache as the first save did.
func TestUpdateNginxConfig_ProxyCacheClearedOptionsStayCleared(t *testing.T) {
	const content = `events {
}
http {
    proxy_cache_path /var/cache/nginx/one levels=1:2 keys_zone=one:1m max_size=5g inactive=10m;
}
`
	const want = "/var/cache/nginx/one use_temp_path=off keys_zone=one:1m"

	opt := loadDialog(t, content)
	opt.ProxyCache.Levels = ""
	opt.ProxyCache.MaxSize = ""
	opt.ProxyCache.Inactive = ""
	once := applyPerfOpt(t, content, opt)
	if got := cachePaths(t, once); !slices.Equal(got, []string{want}) {
		t.Fatalf("proxy_cache_path = %q, want %q\n%s", got, want, once)
	}

	opt.Gzip = "on"
	twice := applyPerfOpt(t, once, opt)
	if got := cachePaths(t, twice); !slices.Equal(got, []string{want}) {
		t.Errorf("proxy_cache_path after saving again = %q, want %q\n%s", got, want, twice)
	}
}
