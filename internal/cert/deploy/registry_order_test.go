package deploy

import (
	"context"
	"testing"
)

// kindListSource is a Source that only lists kinds, for testing kindsOf.
type kindListSource []TargetKind

func (s kindListSource) Kinds() []TargetKind { return s }

func (kindListSource) Validate(context.Context, string, map[string]string, *CertificateContext) error {
	return nil
}

func (kindListSource) Push(context.Context, string, map[string]string, Certificate, bool) (string, error) {
	return "", nil
}

func TestKindsOfKeepsTheDisplayOrder(t *testing.T) {
	first := kindListSource{
		{Kind: "plugin:zeta", Name: "Zeta"},
		{Kind: "plugin:alpha", Name: "Alpha"},
	}
	second := kindListSource{
		{Kind: "plugin:alpha", Name: "Shadowed"},
		{Kind: "plugin:omega", Name: "Omega"},
	}

	kinds := kindsOf([]Source{first, second})
	if len(kinds) != 3 {
		t.Fatalf("kinds = %+v", kinds)
	}
	if kinds[0].Kind != "plugin:zeta" || kinds[1].Kind != "plugin:alpha" || kinds[2].Kind != "plugin:omega" {
		t.Fatalf("kinds = %+v, want source order", kinds)
	}
	if kinds[1].Name != "Alpha" {
		t.Fatalf("kinds[1] = %+v, want the first offered entry", kinds[1])
	}
	if kinds[0].Fields == nil || kinds[2].Fields == nil {
		t.Fatalf("kinds = %+v, want empty non-nil fields", kinds)
	}

	empty := kindsOf(nil)
	if empty == nil || len(empty) != 0 {
		t.Fatalf("kindsOf(nil) = %#v, want an empty non-nil slice", empty)
	}
}
