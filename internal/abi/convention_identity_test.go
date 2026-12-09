package abi

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestConventionIdentityNamespaces prevents physically identical model names
// from conflating Sec schema, C ABI and system ABI identity domains.
// Rules: rules/platform/abi.md — §§3–5,35–38.
func TestConventionIdentityNamespaces(t *testing.T) {
	generation := NativeSchemaIdentity{Schema: "test-schema", CompilerABIVersion: "test-compiler"}
	selections := []ConventionIdentity{
		{Family: ConventionSec, Model: "test-model", NativeSchema: generation},
		{Family: ConventionC, Model: "test-model"},
		{Family: ConventionSystem, Model: "test-model"},
	}
	keys := map[string]bool{}
	for _, selection := range selections {
		key, err := selection.CanonicalKey()
		if err != nil {
			t.Fatal(err)
		}
		if keys[key] {
			t.Fatalf("ABI families share identity: %q", key)
		}
		keys[key] = true
		var parts [4]string
		if err := json.Unmarshal([]byte(key), &parts); err != nil || parts != [4]string{string(selection.Family), selection.Model, selection.NativeSchema.Schema, selection.NativeSchema.CompilerABIVersion} {
			t.Fatalf("identity components lost in %q: %v", key, err)
		}
		for range 5 {
			again, err := selection.CanonicalKey()
			if err != nil || again != key {
				t.Fatalf("unstable key %q/%q", key, again)
			}
		}
	}
}

// TestConventionIdentityGenerationAndModelChanges ensures native ABI generation
// changes do not masquerade as foreign ABI changes, and model changes retain
// the selected family rather than deriving it from the model's spelling.
// Rules: rules/platform/abi.md — §§3–5,35–38.
func TestConventionIdentityGenerationAndModelChanges(t *testing.T) {
	native := ConventionIdentity{Family: ConventionSec, Model: "test-model", NativeSchema: NativeSchemaIdentity{Schema: "test-schema", CompilerABIVersion: "test-compiler"}}
	before, _ := native.CanonicalKey()
	for _, change := range []ConventionIdentity{
		{Family: ConventionSec, Model: "other-model", NativeSchema: native.NativeSchema},
		{Family: ConventionSec, Model: native.Model, NativeSchema: NativeSchemaIdentity{Schema: "other-schema", CompilerABIVersion: native.NativeSchema.CompilerABIVersion}},
		{Family: ConventionSec, Model: native.Model, NativeSchema: NativeSchemaIdentity{Schema: native.NativeSchema.Schema, CompilerABIVersion: "other-compiler"}},
	} {
		after, err := change.CanonicalKey()
		if err != nil || after == before {
			t.Fatalf("ABI change lost: %#v %v", change, err)
		}
	}
	// Opaque model spellings cannot reclassify the explicitly selected family.
	for _, family := range []ConventionFamily{ConventionC, ConventionSystem} {
		foreign := ConventionIdentity{Family: family, Model: native.NativeSchema.Schema}
		if err := foreign.Validate(); err != nil {
			t.Fatal(err)
		}
		key, _ := foreign.CanonicalKey()
		if key == before || strings.Contains(key, native.NativeSchema.CompilerABIVersion) {
			t.Fatalf("foreign family acquired native generation: %q", key)
		}
	}
}

// TestConventionIdentityRejectsMissingAndMixedDomains fails closed before an
// unresolved or cross-domain identity can become a metadata/cache key.
// Rules: rules/platform/abi.md — §§3–5,36–37.
func TestConventionIdentityRejectsMissingAndMixedDomains(t *testing.T) {
	native := NativeSchemaIdentity{Schema: "test-schema", CompilerABIVersion: "test-compiler"}
	cases := []ConventionIdentity{
		{},
		{Family: ConventionSec, Model: "test-model"},
		{Family: ConventionSec, Model: "test-model", NativeSchema: NativeSchemaIdentity{Schema: "test-schema"}},
		{Family: ConventionC, Model: "test-model", NativeSchema: native},
		{Family: ConventionSystem, Model: "test-model", NativeSchema: native},
		{Family: ConventionC, Model: "test-model", NativeSchema: NativeSchemaIdentity{CompilerABIVersion: "test-compiler"}},
	}
	for _, family := range []ConventionFamily{"", "sec", "System", "C++", "default"} {
		cases = append(cases, ConventionIdentity{Family: family, Model: "test-model", NativeSchema: native})
	}
	for _, model := range []string{"", " model", "model ", "model\n", "model\x00x", string([]byte{0xff})} {
		cases = append(cases, ConventionIdentity{Family: ConventionC, Model: model})
	}
	for _, selection := range cases {
		if selection.Validate() == nil {
			t.Fatalf("invalid identity accepted: %#v", selection)
		}
		if key, err := selection.CanonicalKey(); err == nil || key != "" {
			t.Fatalf("invalid identity produced key %q: %#v", key, selection)
		}
	}
}
