package mcp

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetNodeIDsTellsAnAbsentListFromAnEmptyOne(t *testing.T) {
	for name, tt := range map[string]struct {
		args map[string]any
		ids  []uint64
		ok   bool
	}{
		"absent": {args: map[string]any{}},
		"null":   {args: map[string]any{"ids": nil}},
		"empty":  {args: map[string]any{"ids": []any{}}, ids: []uint64{}, ok: true},
		"filled": {args: map[string]any{"ids": []any{float64(2), float64(5)}}, ids: []uint64{2, 5}, ok: true},
	} {
		t.Run(name, func(t *testing.T) {
			ids, ok := GetNodeIDs(tt.args, "ids")
			assert.Equal(t, tt.ok, ok)
			assert.Equal(t, tt.ids, ids)
		})
	}
}
