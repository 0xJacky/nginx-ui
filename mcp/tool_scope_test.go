package mcp

import (
	"testing"

	"github.com/0xJacky/Nginx-UI/mcp/inspect"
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

func TestInspectToolScopes(t *testing.T) {
	for want, tools := range map[string][]string{
		model.MCPTokenScopeRead:  inspect.ReadTools,
		model.MCPTokenScopeWrite: inspect.WriteTools,
	} {
		for _, tool := range tools {
			scope, err := classifyMCPRequest([]byte(`{"method":"tools/call","params":{"name":"` + tool + `"}}`))
			require.NoError(t, err)
			assert.Equal(t, want, scope, tool)
			if want == model.MCPTokenScopeRead {
				assert.Contains(t, readOnlyMCPTools, tool)
			} else {
				assert.Contains(t, writeMCPTools, tool)
			}
		}
	}
}
