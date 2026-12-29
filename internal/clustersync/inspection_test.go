package clustersync

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInspectionTargets(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []inspectionTarget
		wantErr bool
	}{
		{name: "unrelated", content: "server { listen 80; }"},
		{name: "comment", content: "# access_log syslog:server=127.0.0.1:51400,tag=nginx_ui_inspect nginx_ui_inspect;\n"},
		{name: "http", content: "server { access_log syslog:server=127.0.0.1:51400,facility=local7,severity=info,tag=nginx_ui_inspect,nohostname nginx_ui_inspect; }",
			want: []inspectionTarget{{Address: "127.0.0.1:51400", Block: "http"}}},
		{name: "stream", content: "server { access_log syslog:server=127.0.0.1:51400,tag=nginx_ui_inspect nginx_ui_inspect_stream; }",
			want: []inspectionTarget{{Address: "127.0.0.1:51400", Block: "stream"}}},
		{name: "remote receiver", content: "server { access_log syslog:server=192.0.2.1:51400,tag=nginx_ui_inspect nginx_ui_inspect; }", wantErr: true},
		{name: "previously local", content: "# nginx-ui inspect: inherited, removed with inspection: access_log /local.log;\naccess_log syslog:server=127.0.0.1:51400,tag=nginx_ui_inspect nginx_ui_inspect;", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := inspectionTargets(tt.content)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tt.want, got)
			}
		})
	}
}
