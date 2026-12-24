package mcp

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpstreamStatusNeedsOnlyTheReadScope(t *testing.T) {
	scope, err := classifyMCPRequest([]byte(`{"method":"tools/call","params":{"name":"upstream_status"}}`))
	require.NoError(t, err)
	assert.Equal(t, model.MCPTokenScopeRead, scope)
}

func TestCertificateToolScopes(t *testing.T) {
	for tool, want := range map[string]string{
		"certificate_list":  model.MCPTokenScopeRead,
		"certificate_get":   model.MCPTokenScopeRead,
		"certificate_issue": model.MCPTokenScopeWrite,
	} {
		scope, err := classifyMCPRequest([]byte(`{"method":"tools/call","params":{"name":"` + tool + `"}}`))
		require.NoError(t, err)
		assert.Equal(t, want, scope, tool)
	}
}
