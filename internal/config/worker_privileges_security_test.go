package config

import (
	"errors"
	"path/filepath"
	"testing"
)

// Worker processes running as uid 0 stay refused for everyone, whatever the
// spelling: no step-up unlocks them.
var rootWorkerCases = []struct {
	name, statement string
}{
	{"root", "user root;"},
	{"upper case root", "user ROOT;"},
	{"quoted root", "user \"root\";"},
	{"uid 0", "user 0;"},
	{"uid 00", "user 00;"},
	{"root with a group", "user root nginx;"},
	{"root with a privileged group", "user root docker;"},
	{"uid 0 with gid 0", "user 0 0;"},
}

func TestRootWorkersStayRefusedWithoutStepUp(t *testing.T) {
	confDir := useDataValidationRoot(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	included := filepath.Join(confDir, "conf.d", "user.conf")

	for _, tc := range rootWorkerCases {
		t.Run(tc.name, func(t *testing.T) {
			content := tc.statement + "\nevents {}\n"
			for _, allow := range []bool{false, true} {
				err := ValidateConfigFileWithRestricted(nginxConf, content, allow)
				requireRestrictedDirectiveError(t, err, "user root")
				if _, ok := errors.AsType[*RestrictedDirectiveError](err); ok {
					t.Fatalf("%q offered as a step-up with allowRestricted=%v", tc.statement, allow)
				}
			}
			requireRestrictedDirectiveError(t, ValidateConfigContent(content), "user root")

			writeIncludeTestFile(t, included, tc.statement+"\n")
			requireIncludedDirectiveError(t, ValidateConfigFile(nginxConf, "include conf.d/user.conf;\nevents {}\n"),
				[]string{included, "user root"})

			found, complete := FindRestrictedDirectives(nginxConf, content)
			if complete || len(found) != 0 {
				t.Fatalf("FindRestrictedDirectives = %v (complete=%v), want a refused walk", found, complete)
			}
		})
	}
}

// Worker processes in a privileged group reach root-equivalent resources, so
// they need the step-up. Without a group nginx uses the user name as the
// group name.
var privilegedWorkerGroupCases = []struct {
	name, statement string
}{
	{"group root", "user nobody root;"},
	{"gid 0", "user nobody 0;"},
	{"gid 000", "user nobody 000;"},
	{"group wheel", "user nobody wheel;"},
	{"group sudo", "user nobody sudo;"},
	{"group admin", "user nobody admin;"},
	{"group adm", "user www-data adm;"},
	{"group docker", "user nobody docker;"},
	{"group podman", "user nobody podman;"},
	{"group lxd", "user nobody lxd;"},
	{"group libvirt", "user nobody libvirt;"},
	{"group kvm", "user nobody kvm;"},
	{"group disk", "user nobody disk;"},
	{"group shadow", "user www-data shadow;"},
	{"group systemd-journal", "user nobody systemd-journal;"},
	{"upper case group", "user nobody Docker;"},
	{"quoted group", "user nobody \"docker\";"},
	{"escaped group", "user nobody dock\\er;"},
	{"user name used as the group", "user docker;"},
	{"numeric user with gid 0", "user 33 0;"},
}

func TestPrivilegedWorkerGroupsNeedStepUp(t *testing.T) {
	confDir := useDataValidationRoot(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	included := filepath.Join(confDir, "conf.d", "user.conf")

	for _, tc := range privilegedWorkerGroupCases {
		t.Run(tc.name, func(t *testing.T) {
			content := tc.statement + "\nevents {}\n"
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), "user")
			requireStepUpRestricted(t, ValidateConfigContent(content), "user")

			writeIncludeTestFile(t, included, tc.statement+"\n")
			includingContent := "include conf.d/user.conf;\nevents {}\n"
			requireIncludedDirectiveError(t, ValidateConfigFile(nginxConf, includingContent),
				[]string{included, "user"})

			// An administrator who passed the step-up may apply it, in the
			// edited file and in an included one.
			if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
				t.Fatalf("step-up save rejected: %v", err)
			}
			if err := ValidateConfigFileWithRestricted(nginxConf, includingContent, true); err != nil {
				t.Fatalf("step-up save of the including file rejected: %v", err)
			}

			found, complete := FindRestrictedDirectives(nginxConf, content)
			if !complete || len(found) != 1 || found[0].Directive != "user" {
				t.Fatalf("FindRestrictedDirectives = %v (complete=%v), want user", found, complete)
			}
		})
	}
}

func TestOrdinaryWorkerAccountsStayAllowed(t *testing.T) {
	confDir := useDataValidationRoot(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	included := filepath.Join(confDir, "conf.d", "user.conf")

	for _, statement := range []string{
		"user www-data;",
		"user nginx;",
		"user nobody;",
		"user nginx nginx;",
		"user nobody nogroup;",
		"user www-data www-data;",
		"user http http;",
		"user 33 33;",
		"user nobody 1000;",
		"user nobody dockerd;",
		"user nobody admins;",
		"user nobody staff;",
	} {
		t.Run(statement, func(t *testing.T) {
			content := statement + "\nevents {}\n"
			if err := ValidateConfigFile(nginxConf, content); err != nil {
				t.Fatalf("ordinary worker account rejected: %v", err)
			}
			writeIncludeTestFile(t, included, statement+"\n")
			if err := ValidateConfigFile(nginxConf, "include conf.d/user.conf;\nevents {}\n"); err != nil {
				t.Fatalf("ordinary worker account in an included file rejected: %v", err)
			}
		})
	}
}

// Upstream addresses that are a container runtime's control socket hand the
// runtime's API, and with it the host, to every client of the location.
var containerRuntimeSocketCases = []struct {
	name, statement, param string
}{
	{"proxy_pass http docker", "http { server { location / { proxy_pass http://unix:/var/run/docker.sock:/; } } }", "proxy_pass"},
	{"proxy_pass https docker", "http { server { location / { proxy_pass https://unix:/run/docker.sock:/; } } }", "proxy_pass"},
	{"proxy_pass without uri", "http { server { location / { proxy_pass http://unix:/var/run/docker.sock; } } }", "proxy_pass"},
	{"proxy_pass upper case", "http { server { location / { proxy_pass HTTP://UNIX:/VAR/RUN/DOCKER.SOCK:/; } } }", "proxy_pass"},
	{"proxy_pass api path", "http { server { location / { proxy_pass http://unix:/var/run/docker.sock:/v1.43/containers/json; } } }", "proxy_pass"},
	{"proxy_pass variable uri", "http { server { location / { proxy_pass http://unix:/var/run/docker.sock:$request_uri; } } }", "proxy_pass"},
	{"proxy_pass unclean path", "http { server { location / { proxy_pass http://unix:/var/run//./docker.sock:/; } } }", "proxy_pass"},
	{"proxy_pass dot dot path", "http { server { location / { proxy_pass http://unix:/tmp/../run/docker.sock:/; } } }", "proxy_pass"},
	{"proxy_pass quoted", "http { server { location / { proxy_pass \"http://unix:/var/run/docker.sock:/\"; } } }", "proxy_pass"},
	{"proxy_pass escaped", "http { server { location / { proxy_pass http://unix:/var/run/dock\\er.sock:/; } } }", "proxy_pass"},
	{"proxy_pass rootless podman", "http { server { location / { proxy_pass http://unix:/run/user/1000/podman/podman.sock:/; } } }", "proxy_pass"},
	{"proxy_pass docker plugin dir", "http { server { location / { proxy_pass http://unix:/run/docker/plugins/x.sock:/; } } }", "proxy_pass"},
	{"proxy_pass docker var run dir", "http { server { location / { proxy_pass http://unix:/var/run/docker/metrics.sock:/; } } }", "proxy_pass"},
	{"proxy_pass containerd ttrpc", "http { server { location / { proxy_pass http://unix:/run/containerd/containerd.sock.ttrpc:/; } } }", "proxy_pass"},
	{"fastcgi_pass containerd", "http { server { location / { fastcgi_pass unix:/run/containerd/containerd.sock; } } }", "fastcgi_pass"},
	{"fastcgi_pass relative docker", "http { server { location / { fastcgi_pass unix:var/run/docker.sock; } } }", "fastcgi_pass"},
	{"uwsgi_pass podman", "http { server { location / { uwsgi_pass uwsgi://unix:/run/podman/podman.sock; } } }", "uwsgi_pass"},
	{"uwsgi_pass suwsgi podman", "http { server { location / { uwsgi_pass suwsgi://unix:/run/podman/podman.sock; } } }", "uwsgi_pass"},
	{"scgi_pass crio", "http { server { location / { scgi_pass unix:/var/run/crio/crio.sock; } } }", "scgi_pass"},
	{"grpc_pass grpc containerd", "http { server { location / { grpc_pass grpc://unix:/run/containerd/containerd.sock; } } }", "grpc_pass"},
	{"grpc_pass grpcs k3s containerd", "http { server { location / { grpc_pass grpcs://unix:/run/k3s/containerd/containerd.sock; } } }", "grpc_pass"},
	{"grpc_pass bare containerd", "http { server { location / { grpc_pass unix:/run/containerd/containerd.sock; } } }", "grpc_pass"},
	{"memcached_pass docker", "http { server { location / { memcached_pass unix:/var/run/docker.sock; } } }", "memcached_pass"},
	{"stream proxy_pass docker", "stream { server { listen 2375; proxy_pass unix:/var/run/docker.sock; } }", "proxy_pass"},
	{"http upstream server", "http { upstream d { server unix:/var/run/docker.sock; } }", "server"},
	{"http upstream server parameters", "http { upstream d { server unix:/var/run/docker.sock weight=1 max_fails=0; } }", "server"},
	{"stream upstream server", "stream { upstream d { server unix:/run/containerd/containerd.sock; } }", "server"},
}

func TestContainerRuntimeSocketsNeedStepUp(t *testing.T) {
	confDir := useDataValidationRoot(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	included := filepath.Join(confDir, "conf.d", "upstream.conf")

	for _, tc := range containerRuntimeSocketCases {
		t.Run(tc.name, func(t *testing.T) {
			content := tc.statement + "\nevents {}\n"
			requireStepUpRestricted(t, ValidateConfigFile(nginxConf, content), tc.param)
			requireStepUpRestricted(t, ValidateConfigContent(content), tc.param)

			writeIncludeTestFile(t, included, tc.statement+"\n")
			includingContent := "include conf.d/upstream.conf;\nevents {}\n"
			requireIncludedDirectiveError(t, ValidateConfigFile(nginxConf, includingContent),
				[]string{included, tc.param})

			if err := ValidateConfigFileWithRestricted(nginxConf, content, true); err != nil {
				t.Fatalf("step-up save rejected: %v", err)
			}
			if err := ValidateConfigFileWithRestricted(nginxConf, includingContent, true); err != nil {
				t.Fatalf("step-up save of the including file rejected: %v", err)
			}

			found, complete := FindRestrictedDirectives(nginxConf, content)
			if !complete || len(found) != 1 || found[0].Directive != tc.param {
				t.Fatalf("FindRestrictedDirectives = %v (complete=%v), want %s", found, complete, tc.param)
			}
		})
	}
}

func TestOrdinaryUpstreamSocketsStayAllowed(t *testing.T) {
	confDir := useDataValidationRoot(t)
	nginxConf := filepath.Join(confDir, "nginx.conf")
	included := filepath.Join(confDir, "conf.d", "upstream.conf")

	for _, statement := range []string{
		"http { server { location / { fastcgi_pass unix:/run/php/php-fpm.sock; } } }",
		"http { server { location / { proxy_pass http://unix:/run/nginx-ui/nginx-ui.sock:/; } } }",
		"http { server { location / { proxy_pass https://unix:/run/nginx-ui.sock:; } } }",
		"http { server { location / { proxy_pass http://unix:/run/dockerapp.sock:/; } } }",
		"http { server { location / { proxy_pass http://unix:/run/docker-registry/registry.sock:/; } } }",
		"http { server { location / { proxy_pass http://127.0.0.1:8080; } } }",
		"http { server { location / { proxy_pass http://docker.sock.example.com/; } } }",
		"http { upstream docker { server 127.0.0.1:5000; } server { location / { proxy_pass http://docker; } } }",
		"http { server { location / { uwsgi_pass unix:/run/uwsgi/app.sock; } } }",
		"http { server { location / { grpc_pass grpc://unix:/run/app/grpc.sock; } } }",
		"http { server { location / { scgi_pass unix:/run/scgi.sock; } } }",
		"http { server { location / { memcached_pass unix:/run/memcached/memcached.sock; } } }",
		"http { upstream app { server unix:/run/gunicorn.sock; } }",
		"stream { server { listen 6379; proxy_pass unix:/run/redis/redis.sock; } }",
		"http { server { server_name docker.sock; } }",
	} {
		t.Run(statement, func(t *testing.T) {
			if err := ValidateConfigFile(nginxConf, statement+"\nevents {}\n"); err != nil {
				t.Fatalf("ordinary upstream rejected: %v", err)
			}
			writeIncludeTestFile(t, included, statement+"\n")
			if err := ValidateConfigFile(nginxConf, "include conf.d/upstream.conf;\nevents {}\n"); err != nil {
				t.Fatalf("ordinary upstream in an included file rejected: %v", err)
			}
		})
	}
}

func TestIsContainerRuntimeSocketAddress(t *testing.T) {
	for _, tc := range []struct {
		address string
		want    bool
	}{
		{"unix:/var/run/docker.sock", true},
		{"http://unix:/var/run/docker.sock:/", true},
		{"grpc://unix:/run/containerd/containerd.sock", true},
		{"unix:/run/docker", true},
		// A "://" inside the path is not a scheme.
		{"unix:/tmp/a://b/docker.sock", true},
		{"unix:/tmp/a://b/app.sock", false},
		{"/var/run/docker.sock", false},
		{"http://docker.sock", false},
		{"unix:", false},
		{"http://unix:", false},
		{"", false},
	} {
		t.Run(tc.address, func(t *testing.T) {
			if got := isContainerRuntimeSocketAddress(tc.address); got != tc.want {
				t.Fatalf("isContainerRuntimeSocketAddress(%q) = %v, want %v", tc.address, got, tc.want)
			}
		})
	}
}
