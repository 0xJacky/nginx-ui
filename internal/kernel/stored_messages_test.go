package kernel

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The plugin manager reads the last error of every plugin when it starts, and
// a long history must not delay the start.
func TestStoredPluginMessagesAreCleanedBeforeThePluginsStart(t *testing.T) {
	source, err := os.ReadFile("boot.go")
	require.NoError(t, err)
	_, body, ok := strings.Cut(string(source), "func InitAfterDatabase(")
	require.True(t, ok)
	inOrder, inBackground, ok := strings.Cut(body, "asyncs := ")
	require.True(t, ok)

	messages := strings.Index(inOrder, "storedmessages.CleanMessages,")
	require.NotEqual(t, -1, messages)
	plugins := regexp.MustCompile(`(?m)^\s*plugin\.Init,`).FindStringIndex(inOrder)
	require.NotNil(t, plugins)
	assert.Less(t, messages, plugins[0])
	assert.Contains(t, inBackground, "storedmessages.CleanHistory,")
}
