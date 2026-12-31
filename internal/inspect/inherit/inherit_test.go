package inherit

import (
	"strings"
	"testing"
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

func TestInherited(t *testing.T) {
	from := inheritance{defaultLog: "/var/log/nginx/access.log", read: func(pattern string) ([]includedFile, error) {
		if pattern == "/etc/nginx/conf.d/*.conf" {
			return []includedFile{{content: "access_log /var/log/nginx/json.log json buffer=32k;\nserver { access_log /x.log; }\n"}}, nil
		}
		return nil, nil
	}}
	var inEffect []string
	logs := func(content, block string, from inheritance) []string {
		t.Helper()
		found, err := inherited(content, block, from)
		if err != nil {
			t.Fatal(err)
		}
		inEffect = found.InEffect
		return found.Lines
	}
	got := logs(nginxConf, "http", from)
	want := "access_log /var/log/nginx/access.log main;|access_log /var/log/nginx/json.log json buffer=32k;"
	if strings.Join(got, "|") != want || strings.Join(inEffect, "|") != want {
		t.Fatalf("got %q, in effect %q", got, inEffect)
	}

	got = logs("http {\n    include sites/*;\n}\n", "http", inheritance{defaultLog: "/var/log/nginx/access.log"})
	if strings.Join(got, "|") != "access_log /var/log/nginx/access.log combined;" {
		t.Fatalf("without an access_log the default applies, got %q", got)
	}
	if inEffect != nil {
		t.Fatalf("an include nobody read leaves nothing in effect, got %q", inEffect)
	}
	logs("http {}\n", "http", inheritance{defaultLog: "/var/log/nginx/access.log"})
	if inEffect != nil {
		t.Fatalf("a default that is only a guess is not in effect, got %q", inEffect)
	}
	logs("http {}\n", "http", inheritance{defaultLog: "/var/log/nginx/access.log", compiled: true})
	if strings.Join(inEffect, "|") != "access_log /var/log/nginx/access.log combined;" {
		t.Fatalf("the built-in default is in effect, got %q", inEffect)
	}
	got = logs("http {\n    "+"access_log syslog:server=127.0.0.1:51400,facility=local7,severity=info,tag="+SyslogTag+",nohostname nginx_ui_inspect;"+"\n}\n", "http", from)
	if got != nil {
		t.Fatalf("a log to inspection replaces the default too, got %q", got)
	}
	got = logs("http {\n    access_log off;\n}\n", "http", from)
	if got != nil {
		t.Fatalf("off inherits nothing, got %q", got)
	}
	got = logs(nginxConf, "stream", from)
	if got != nil {
		t.Fatalf("a stream server without access_log logs nothing, got %q", got)
	}
}
