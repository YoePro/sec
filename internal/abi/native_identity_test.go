package abi

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// TestNativeGenerationRejectsUnprovenCompatibility makes schema and compiler
// changes independently incompatible, including semver-looking patch changes.
// A successful generation check deliberately does not assert physical ABI equality.
// Rules: rules/platform/abi.md — §§5,35–37.
func TestNativeGenerationRejectsUnprovenCompatibility(t *testing.T) {
	expected := NativeSchemaIdentity{Schema: "native-test-schema-1", CompilerABIVersion: "compiler-test-0.1.1"}
	if err := expected.CheckSameGeneration(expected); err != nil {
		t.Fatal(err)
	}
	for _, actual := range []NativeSchemaIdentity{
		{Schema: "native-test-schema-2", CompilerABIVersion: expected.CompilerABIVersion},
		{Schema: expected.Schema, CompilerABIVersion: "compiler-test-0.1.2"},
		{Schema: "native-test-schema-2", CompilerABIVersion: "compiler-test-0.1.2"},
	} {
		err := expected.CheckSameGeneration(actual)
		var mismatch *NativeSchemaMismatchError
		if !errors.As(err, &mismatch) || mismatch.Expected != expected || mismatch.Actual != actual {
			t.Fatalf("lost mismatch provenance: %v", err)
		}
		for _, part := range []string{expected.Schema, actual.Schema, expected.CompilerABIVersion, actual.CompilerABIVersion, "explicit compatibility contract"} {
			if !strings.Contains(err.Error(), part) {
				t.Fatalf("missing %q in %v", part, err)
			}
		}
	}
}

// TestNativeGenerationRequiresExplicitIdentity keeps absent, malformed and
// noncanonical values from becoming wildcard/default/normalized generations.
// Rules: rules/platform/abi.md — §§5,36–37.
func TestNativeGenerationRequiresExplicitIdentity(t *testing.T) {
	valid := NativeSchemaIdentity{Schema: "test-schema", CompilerABIVersion: "test-compiler"}
	invalid := []string{"", " schema", "schema ", "schema\n", "schema\x00x", "schema\rx", string([]byte{0xff})}
	for _, value := range invalid {
		for _, candidate := range []NativeSchemaIdentity{
			{Schema: value, CompilerABIVersion: valid.CompilerABIVersion},
			{Schema: valid.Schema, CompilerABIVersion: value},
		} {
			if candidate.Validate() == nil {
				t.Fatalf("invalid identity accepted: %#v", candidate)
			}
			if key, err := candidate.CanonicalKey(); err == nil || key != "" {
				t.Fatalf("invalid generation has key %q", key)
			}
			if candidate.CheckSameGeneration(valid) == nil || valid.CheckSameGeneration(candidate) == nil || candidate.CheckSameGeneration(candidate) == nil {
				t.Fatalf("invalid generation matched: %#v", candidate)
			}
		}
	}
	if (NativeSchemaIdentity{}).CheckSameGeneration(NativeSchemaIdentity{}) == nil {
		t.Fatal("absent identities matched")
	}
}

// TestNativeGenerationKeyIsExact verifies injective component boundaries and
// deterministic exact spelling, including quotes, Unicode and punctuation.
// Rules: rules/platform/abi.md — §§5,35–38.
func TestNativeGenerationKeyIsExact(t *testing.T) {
	seen := map[string]NativeSchemaIdentity{}
	identities := []NativeSchemaIdentity{
		{Schema: "a:b", CompilerABIVersion: "c"},
		{Schema: "a", CompilerABIVersion: "b:c"},
		{Schema: "SEC", CompilerABIVersion: "v1"},
		{Schema: "sec", CompilerABIVersion: "v1"},
		{Schema: "test-α", CompilerABIVersion: "compiler\"test\\1"},
	}
	for _, identity := range identities {
		key, err := identity.CanonicalKey()
		if err != nil {
			t.Fatal(err)
		}
		if previous, exists := seen[key]; exists {
			t.Fatalf("generation collision: %#v / %#v", identity, previous)
		}
		seen[key] = identity
		var pair [2]string
		if err := json.Unmarshal([]byte(key), &pair); err != nil || pair != [2]string{identity.Schema, identity.CompilerABIVersion} {
			t.Fatalf("generation spelling lost: %q, %v", key, err)
		}
		for range 5 {
			again, err := identity.CanonicalKey()
			if err != nil || again != key {
				t.Fatalf("unstable key %q / %q", key, again)
			}
		}
	}
}
