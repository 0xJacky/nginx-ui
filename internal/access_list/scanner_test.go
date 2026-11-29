package access_list

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInsertLinesSingleLineBlock(t *testing.T) {
	out, err := Apply("server { listen 80; }\n", []Change{{Server: 0, Mode: ModeList, Slug: "lan"}})
	require.NoError(t, err)
	states, err := State(out)
	require.NoError(t, err)
	assert.Equal(t, "lan", states[0].Slug)
}

func TestStateAndApplyWithLuaCommentsAndLongStrings(t *testing.T) {
	src := "server {\n    listen 80;\n    access_by_lua_block {\n        -- don't fail on apostrophe\n        local s = [[it's a { long } string]]\n    }\n}\n"
	out, err := Apply(src, []Change{{Server: 0, Mode: ModeList, Slug: "lan"}})
	require.NoError(t, err)
	states, err := State(out)
	require.NoError(t, err)
	require.Len(t, states, 1)
	assert.Equal(t, ModeList, states[0].Mode)
	assert.Equal(t, "lan", states[0].Slug)
}
