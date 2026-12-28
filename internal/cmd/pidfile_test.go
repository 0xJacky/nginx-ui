package cmd

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPIDFilePath(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{
			name: "default serve command",
			args: []string{"nginx-ui", "-pidfile", "nginx-ui.pid"},
		},
		{
			name: "explicit serve command",
			args: []string{"nginx-ui", "serve", "--pidfile", "nginx-ui.pid"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldArgs := os.Args
			os.Args = tt.args
			t.Cleanup(func() { os.Args = oldArgs })

			serve := false
			app := newAppCommand(&serve)
			require.NoError(t, app.Run(context.Background(), tt.args))
			assert.True(t, serve)
			assert.Empty(t, app.String("pidfile"))
			assert.Equal(t, "nginx-ui.pid", PIDFilePath(app))
		})
	}
}
