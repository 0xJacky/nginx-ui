package inspect

import (
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/settings"
)

const nginxConf = `user nginx;
events {
    worker_connections 1024;
}
http {
    log_format main '$remote_addr $request';
    access_log /var/log/nginx/access.log main;
    include /etc/nginx/conf.d/*.conf;
    include /etc/nginx/sites-enabled/*;
}
stream {
    include /etc/nginx/streams-enabled/*;
}
`

func TestInstallIncludes(t *testing.T) {
	out, changed, err := InstallIncludes(nginxConf, "http", HTTPFormatFile)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	http := out[strings.Index(out, "http {"):]
	if !strings.HasPrefix(strings.TrimSpace(strings.SplitN(http, "\n", 3)[1]), IncludeDirective(HTTPFormatFile)) {
		t.Fatalf("the include must be the first line of the http block:\n%s", out)
	}
	again, changed, err := InstallIncludes(out, "http", HTTPFormatFile)
	if err != nil || changed || again != out {
		t.Fatal("installing twice changes nothing")
	}
	out, changed, err = InstallIncludes(out, "stream", StreamFile)
	if err != nil || !changed || !strings.Contains(out, "stream {\n    "+IncludeDirective(StreamFile)) {
		t.Fatalf("stream: changed=%v err=%v\n%s", changed, err, out)
	}

	if _, _, err := InstallIncludes("events {}\n", "http", HTTPFormatFile); err != ErrNoHTTPBlock {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := InstallIncludes("http {}\n", "stream", StreamFile); err != ErrNoStreamBlock {
		t.Fatalf("err = %v", err)
	}
}

func TestRemoveIncludes(t *testing.T) {
	out, _, err := InstallIncludes(nginxConf, "http", HTTPFormatFile)
	if err != nil {
		t.Fatal(err)
	}
	if out, _, err = InstallIncludes(out, "stream", StreamFile); err != nil {
		t.Fatal(err)
	}
	removed, changed, err := RemoveIncludes(out)
	if err != nil || !changed || removed != nginxConf {
		t.Fatalf("changed=%v err=%v\n%s", changed, err, removed)
	}
	if again, changed, err := RemoveIncludes(removed); err != nil || changed || again != nginxConf {
		t.Fatalf("removing twice: changed=%v err=%v", changed, err)
	}
}

func TestSendAddress(t *testing.T) {
	saved := settings.InspectSettings.ListenAddress
	t.Cleanup(func() { settings.InspectSettings.ListenAddress = saved })
	for listen, want := range map[string]string{
		"127.0.0.1:51400": "127.0.0.1:51400",
		"0.0.0.0:6000":    "127.0.0.1:6000",
		"[::]:6000":       "127.0.0.1:6000",
		":6000":           "127.0.0.1:6000",
		"10.0.0.2:6000":   "10.0.0.2:6000",
	} {
		settings.InspectSettings.ListenAddress = listen
		if got := SendAddress(); got != want {
			t.Errorf("listen %s: send to %s, want %s", listen, got, want)
		}
	}
}
