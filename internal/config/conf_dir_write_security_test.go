package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
)

// useTrustedIncludeDirs makes dirs the trusted system directories an include
// may read without the step-up, standing in for
// /usr/share/nginx/modules-available and RHEL's /usr/share/nginx/modules.
func useTrustedIncludeDirs(t *testing.T, dirs ...string) {
	t.Helper()
	previous := trustedIncludeDirs
	trustedIncludeDirs = dirs
	t.Cleanup(func() { trustedIncludeDirs = previous })
}

// stagingSite is the reported proof of concept: a site file that makes the
// root master process append "load_module <request body file>;" to a file
// that the stock "include /etc/nginx/modules-enabled/*.conf" reads.
func stagingSite(target string) string {
	return strings.Join([]string{
		`log_format stage 'load_module $request_body_file;';`,
		"server {",
		"    listen 80;",
		"    client_body_in_file_only on;",
		"    access_log " + target + " stage;",
		"    location / { return 204; }",
		"}",
	}, "\n") + "\n"
}

func TestStagingConfigThroughLogsIsRestricted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		useNginxModulesLayout(t)
		site := filepath.Join(confDir, "sites-available", "stage")

		for name, target := range map[string]string{
			"modules-enabled": filepath.Join(confDir, "modules-enabled", "zz-stage.conf"),
			"conf dir root":   filepath.Join(confDir, "zz-stage.conf"),
			"conf.d":          filepath.Join(confDir, "conf.d", "zz-stage.conf"),
			"dotdot into dir": filepath.Join(confDir, "sites-available") + "/../modules-enabled/zz-stage.conf",
			"quoted":          `"` + filepath.Join(confDir, "zz-stage.conf") + `"`,
		} {
			t.Run(name, func(t *testing.T) {
				content := stagingSite(target)
				requireStepUpRestricted(t, ValidateConfigFile(site, content), "access_log")
				requireStepUpRestricted(t, ValidateConfigContent(content), "access_log")
				if err := ValidateConfigFileWithRestricted(site, content, true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})
		}
	})
}

// A relative log path resolves against the prefix, which the nginx.org
// packages set to the config directory itself.
func TestStagingConfigThroughPrefixRelativeLogIsRestricted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		t.Cleanup(SetNginxPathLayoutForTesting(confDir, layout.modulesDir))
		site := filepath.Join(confDir, "sites-available", "stage")

		for _, target := range []string{"modules-enabled/zz-stage.conf", "zz-stage.conf", "./conf.d/zz.conf"} {
			requireStepUpRestricted(t, ValidateConfigFile(site, stagingSite(target)), "access_log")
		}

		// Keywords name no file, even with the prefix in the config directory.
		content := strings.Join([]string{
			"server {",
			"    listen 80;",
			"    access_log off;",
			"    access_log syslog:server=unix:/dev/log;",
			"    error_log stderr;",
			"    error_log memory:1m;",
			"    location / { proxy_store on; proxy_pass http://127.0.0.1:8080; }",
			"    location /n { proxy_store off; proxy_pass http://127.0.0.1:8080; }",
			"}",
		}, "\n") + "\n"
		if err := ValidateConfigFile(site, content); err != nil {
			t.Fatalf("keyword arguments rejected: %v", err)
		}
	})
}

// A symlink outside the config directory that leads into it is resolved on
// the target filesystem. The target report compares lexically, as for the
// modules directory: no configuration can create such a symlink.
func TestStagingConfigThroughSymlinkIsRestricted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		link := filepath.Join(layout.base, "var", "log", "nginx")
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(confDir, "modules-enabled"), link); err != nil {
			t.Fatal(err)
		}
		site := filepath.Join(confDir, "sites-available", "stage")
		requireStepUpRestricted(t, ValidateConfigFile(site, stagingSite(filepath.Join(link, "zz-stage.conf"))), "access_log")
		requireStepUpRestricted(t, ValidateConfigFile(site, stagingSite(filepath.Join(link, "$host.conf"))), "access_log")
	})
}

func TestNginxWritePathsIntoConfigDirsAreRestricted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		trusted := filepath.Join(layout.base, "usr", "share", "nginx", "modules-available")
		if err := os.MkdirAll(trusted, 0o755); err != nil {
			t.Fatal(err)
		}
		useTrustedIncludeDirs(t, trusted)

		// Relative includes resolve against the directory of nginx.conf,
		// which may differ from the config directory.
		includeBase := t.TempDir()
		settings.NginxSettings.ConfigPath = filepath.Join(includeBase, "nginx.conf")

		nginxConf := filepath.Join(confDir, "nginx.conf")
		for name, dir := range map[string]string{
			"conf dir":        confDir,
			"modules-enabled": filepath.Join(confDir, "modules-enabled"),
			"include base":    includeBase,
			"trusted dir":     trusted,
		} {
			for directive, statement := range writePathAttackStatements(dir) {
				t.Run(name+"/"+directive, func(t *testing.T) {
					content := "http {\n    " + statement + "\n}\n"
					requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), directive)
					if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
						t.Fatalf("step-up save rejected: %v", err)
					}
				})
			}
		}

		// nginx hands a temp or cache path to the worker user, so one above
		// a protected directory is restricted as well.
		for _, statement := range []string{
			"client_body_temp_path " + filepath.Dir(confDir) + ";",
			"proxy_cache_path " + filepath.Dir(layout.modulesDir) + " keys_zone=z:1m;",
			"working_directory " + filepath.Dir(trusted) + ";",
		} {
			directive := strings.Fields(statement)[0]
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, "http { "+statement+" }\n"), directive)
		}

		// nginx-ui itself keeps writing configuration there.
		for _, path := range []string{
			nginxConf,
			filepath.Join(confDir, "conf.d", "app.conf"),
			filepath.Join(confDir, "modules-enabled", "50-mod.conf"),
			filepath.Join(confDir, "snippets"),
		} {
			if err := ValidateConfigWritePath(path); err != nil {
				t.Fatalf("config write %s refused: %v", path, err)
			}
		}
		if err := ValidateConfigFile(filepath.Join(confDir, "conf.d", "app.conf"), "server { listen 80; }\n"); err != nil {
			t.Fatalf("ordinary config rejected: %v", err)
		}
	})
}

func TestIncludesOutsideConfigDirAreRestricted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")
		logs := filepath.Join(layout.base, "var", "log", "nginx")
		writeIncludeTestFile(t, filepath.Join(logs, "existing.conf"), "add_header X-Ok 1;\n")

		for name, pattern := range map[string]string{
			// nginx fills an empty glob later, as the main context reads it.
			"empty glob":            filepath.Join(logs, "stage*.conf"),
			"missing literal":       filepath.Join(logs, "stage.conf"),
			"existing file":         filepath.Join(logs, "existing.conf"),
			"existing glob":         filepath.Join(logs, "*.conf"),
			"dotdot out":            confDir + "/../" + filepath.Base(confDir) + "-x/*.conf",
			"relative dotdot out":   "../" + filepath.Base(confDir) + "-x/*.conf",
			"wildcard then dotdot":  "conf.d/*/../../x/*.conf",
			"dot wildcard":          "conf.d/.*/x.conf",
			"missing dir":           filepath.Join(layout.base, "missing", "*.conf"),
			"prefix modules parent": filepath.Join(filepath.Dir(layout.modulesDir), "*.conf"),
		} {
			t.Run(name, func(t *testing.T) {
				content := "include " + pattern + ";\nevents {}\n"
				requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), "include")
				requireStepUpRestricted(t, ValidateConfigContent(content), "include")

				// The same statement in a file the saved one includes.
				included := filepath.Join(confDir, "conf.d", "outside.conf")
				writeIncludeTestFile(t, included, "include "+pattern+";\n")
				requireIncludedDirectiveError(t, ValidateConfigFile(nginxConf, "include conf.d/outside.conf;\nevents {}\n"),
					[]string{included, "include"})
				if err := os.Remove(included); err != nil {
					t.Fatal(err)
				}

				if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
					t.Fatalf("step-up save rejected: %v", err)
				}
			})
		}

		// A final ".." names a directory, never a file in a checked one.
		requireStepUpRestricted(t, ValidateConfigFile(nginxConf, "include conf.d/..;\nevents {}\n"), "include")
	})
}

// A wildcard can only name entries that already exist, so where one of them
// is a symlink out of the config directory the include leaves it as well.
func TestIncludeThroughSymlinkedDirIsRestricted(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		nginxConf := filepath.Join(confDir, "nginx.conf")
		logs := filepath.Join(layout.base, "var", "log", "nginx")
		if err := os.MkdirAll(logs, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(confDir, "conf.d"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(logs, filepath.Join(confDir, "conf.d", "logs")); err != nil {
			t.Fatal(err)
		}

		for _, pattern := range []string{"conf.d/logs/*.conf", "conf.d/logs/stage.conf", "conf.d/*/stage*.conf", "conf.d/l*/x.conf"} {
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, "include "+pattern+";\nevents {}\n"), "include")
		}
	})
}

// The stock configurations of the common distributions and images keep
// saving without the step-up.
func TestStockNginxConfigsNeedNoStepUp(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		layout := useNginxModulesLayout(t)
		usrShare := filepath.Join(layout.base, "usr", "share", "nginx")
		available := filepath.Join(usrShare, "modules-available")
		rhelModules := filepath.Join(layout.base, "rhel", "usr", "share", "nginx", "modules")
		useTrustedIncludeDirs(t, available, rhelModules)

		// Debian and Ubuntu: modules-enabled links into modules-available.
		writeIncludeTestFile(t, filepath.Join(available, "mod-stream.conf"), "load_module modules/ngx_stream_module.so;\n")
		if err := os.MkdirAll(filepath.Join(confDir, "modules-enabled"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(available, "mod-stream.conf"), filepath.Join(confDir, "modules-enabled", "50-mod-stream.conf")); err != nil {
			t.Fatal(err)
		}
		writeIncludeTestFile(t, filepath.Join(confDir, "mime.types"), "types { text/html html; }\n")
		writeIncludeTestFile(t, filepath.Join(confDir, "snippets", "fastcgi-php.conf"), "fastcgi_split_path_info ^(.+?\\.php)(/.*)$;\ninclude fastcgi.conf;\n")
		writeIncludeTestFile(t, filepath.Join(confDir, "fastcgi.conf"), "fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;\n")
		writeIncludeTestFile(t, filepath.Join(confDir, "sites-enabled", "default"), debianDefaultSite)
		// Alpine keeps module snippets in /etc/nginx/modules.
		writeIncludeTestFile(t, filepath.Join(confDir, "modules", "10_stream.conf"), "load_module "+filepath.Join(layout.modulesDir, "ngx_stream_module.so")+";\n")
		// RHEL ships its module snippets in /usr/share/nginx/modules.
		writeIncludeTestFile(t, filepath.Join(rhelModules, "mod-stream.conf"), `load_module "`+filepath.Join(layout.modulesDir, "ngx_stream_module.so")+`";`+"\n")

		configs := map[string]string{
			"debian":     ubuntuNginxConf,
			"alpine":     alpineNginxConf,
			"rhel":       strings.ReplaceAll(rhelNginxConf, "/usr/share/nginx/modules", rhelModules),
			"nginx.org":  nginxOrgDockerConf,
			"relative":   "include mime.types;\nevents {}\nhttp { include conf.d/*.conf; include sites-enabled/*; }\n",
			"debian min": strings.ReplaceAll(debianNginxConf(confDir), confDir, "/etc/nginx"),
		}
		nginxConf := filepath.Join(confDir, "nginx.conf")
		for name, content := range configs {
			t.Run(name, func(t *testing.T) {
				content = strings.ReplaceAll(content, "/etc/nginx", confDir)
				if err := ValidateConfigFile(nginxConf, content); err != nil {
					t.Fatalf("stock nginx.conf rejected: %v", err)
				}
				if found, complete := FindRestrictedDirectives(nginxConf, content); !complete || len(found) != 0 {
					t.Fatalf("stock nginx.conf offered for confirmation: %v (complete=%v)", found, complete)
				}
			})
		}

		// The nginx.org packages set the prefix to the config directory.
		t.Run("nginx.org prefix", func(t *testing.T) {
			t.Cleanup(SetNginxPathLayoutForTesting(confDir, layout.modulesDir))
			content := strings.ReplaceAll(nginxOrgDockerConf, "/etc/nginx", confDir)
			if err := ValidateConfigFile(nginxConf, content); err != nil {
				t.Fatalf("nginx.org nginx.conf rejected: %v", err)
			}
		})

		for name, content := range map[string]string{
			"debian default": debianDefaultSite,
			"proxy":          proxySite,
		} {
			t.Run("site/"+name, func(t *testing.T) {
				site := filepath.Join(confDir, "sites-available", "example.com")
				if err := ValidateConfigFile(site, content); err != nil {
					t.Fatalf("site rejected: %v", err)
				}
				if found, complete := FindRestrictedDirectives(site, content); !complete || len(found) != 0 {
					t.Fatalf("site offered for confirmation: %v (complete=%v)", found, complete)
				}
			})
		}
	})
}

// nginx-ui's own writers refuse a path that holds the modules directory as
// well as one inside it, so a rename cannot move the directory away or put
// another one in its place.
func TestConfigWritesOntoModulesDirAncestorsAreRefused(t *testing.T) {
	forEachTargetView(t, func(t *testing.T) {
		confDir := useDataValidationRoot(t)
		modulesDir := filepath.Join(confDir, "lib", "nginx", "modules")
		writeTestModule(t, filepath.Join(modulesDir, "ngx_stream_module.so"))
		t.Cleanup(SetNginxPathLayoutForTesting(confDir, modulesDir))

		for _, path := range []string{
			filepath.Join(confDir, "lib"),
			filepath.Join(confDir, "lib", "nginx"),
			filepath.Join(confDir, "lib", "nginx") + "/",
		} {
			requireCosyError(t, ValidateConfigWritePath(path), ErrPathHoldsNginxModulesDir)
		}
		requireCosyError(t, ValidateConfigWritePath(modulesDir), ErrPathInNginxModulesDir)
		for _, path := range []string{
			filepath.Join(confDir, "lib", "nginx-other"),
			filepath.Join(confDir, "lib", "nginx", "modules-old"),
			filepath.Join(confDir, "snippets"),
		} {
			if err := ValidateConfigWritePath(path); err != nil {
				t.Fatalf("%s refused: %v", path, err)
			}
		}
	})
}

const ubuntuNginxConf = `user www-data;
worker_processes auto;
pid /run/nginx.pid;
error_log /var/log/nginx/error.log;
include /etc/nginx/modules-enabled/*.conf;

events {
	worker_connections 768;
}

http {
	sendfile on;
	tcp_nopush on;
	types_hash_max_size 2048;
	include /etc/nginx/mime.types;
	default_type application/octet-stream;
	ssl_protocols TLSv1 TLSv1.1 TLSv1.2 TLSv1.3;
	ssl_prefer_server_ciphers on;
	access_log /var/log/nginx/access.log;
	gzip on;
	include /etc/nginx/conf.d/*.conf;
	include /etc/nginx/sites-enabled/*;
}
`

const alpineNginxConf = `user nginx;
worker_processes auto;
pcre_jit on;
error_log /var/log/nginx/error.log warn;
include /etc/nginx/modules/*.conf;
include /etc/nginx/conf.d/*.conf;

events {
	worker_connections 1024;
}

http {
	include /etc/nginx/mime.types;
	default_type application/octet-stream;
	server_tokens off;
	client_max_body_size 1m;
	sendfile on;
	tcp_nopush on;
	ssl_protocols TLSv1.1 TLSv1.2 TLSv1.3;
	ssl_prefer_server_ciphers on;
	ssl_session_cache shared:SSL:2m;
	ssl_session_timeout 1h;
	ssl_session_tickets off;
	gzip_vary on;
	log_format main '$remote_addr - $remote_user [$time_local] "$request" '
			'$status $body_bytes_sent "$http_referer" '
			'"$http_user_agent" "$http_x_forwarded_for"';
	access_log /var/log/nginx/access.log main;
	include /etc/nginx/http.d/*.conf;
}
`

const rhelNginxConf = `user nginx;
worker_processes auto;
error_log /var/log/nginx/error.log;
pid /run/nginx.pid;

include /usr/share/nginx/modules/*.conf;

events {
    worker_connections 1024;
}

http {
    log_format  main  '$remote_addr - $remote_user [$time_local] "$request" '
                      '$status $body_bytes_sent "$http_referer" '
                      '"$http_user_agent" "$http_x_forwarded_for"';

    access_log  /var/log/nginx/access.log  main;

    sendfile            on;
    tcp_nopush          on;
    keepalive_timeout   65;
    types_hash_max_size 4096;

    include             /etc/nginx/mime.types;
    default_type        application/octet-stream;

    include /etc/nginx/conf.d/*.conf;

    server {
        listen       80;
        listen       [::]:80;
        server_name  _;
        root         /usr/share/nginx/html;

        include /etc/nginx/default.d/*.conf;

        error_page 404 /404.html;
        location = /404.html {
        }
    }
}
`

const nginxOrgDockerConf = `user  nginx;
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
    keepalive_timeout  65;

    include /etc/nginx/conf.d/*.conf;
}
`

const debianDefaultSite = `server {
	listen 80 default_server;
	listen [::]:80 default_server;
	root /var/www/html;
	index index.html index.htm index.nginx-debian.html;
	server_name _;
	access_log /var/log/nginx/default.access.log;
	error_log /var/log/nginx/default.error.log;
	location / {
		try_files $uri $uri/ =404;
	}
	location ~ \.php$ {
		include snippets/fastcgi-php.conf;
		fastcgi_pass unix:/run/php/php-fpm.sock;
	}
}
`

const proxySite = `upstream app {
    server 127.0.0.1:8080;
}

server {
    listen 443 ssl;
    server_name example.com;
    access_log /var/log/nginx/example.com.access.log combined buffer=32k;
    access_log /var/log/nginx/$host.log;
    error_log /var/log/nginx/example.com.error.log warn;
    client_body_temp_path /var/cache/nginx/client_temp 1 2;
    location / {
        proxy_pass http://app;
        proxy_set_header Host $host;
    }
}
`
