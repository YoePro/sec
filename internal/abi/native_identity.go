// Package abi owns target-neutral binary-interface contracts. A native schema
// identity is one input to compatibility, not a physical calling convention.
// Rules: rules/platform/abi.md — §§5,35–37.
package abi

import (
	"encoding/json"
	"fmt"
)

// NativeSchemaIdentity names the schema and ABI-relevant compiler version
// selected by a native Sec ABI producer. Both are opaque, exact identities:
// no semver range, compiler patch compatibility or "latest" fallback is inferred.
// The resolver supplies both; the package does not choose an active physical
// ABI schema while callable classification is still under implementation.
//
// This identity is neither a C/system ABI identity nor an ABISignature or
// ABIFingerprint. Equal generations still require target/plan and complete
// physical-signature checks before native artifacts can be combined.
// Rules: rules/platform/abi.md — §§3–5,35–37.
type NativeSchemaIdentity struct {
	Schema             string
	CompilerABIVersion string
}

// Validate requires explicit schema and ABI-relevant compiler identities.
// Whitespace is rejected rather than normalized into a different identity.
// Rules: rules/platform/abi.md — §§5,36–37.
func (identity NativeSchemaIdentity) Validate() error {
	for _, field := range []struct{ name, value string }{
		{"native Sec ABI schema", identity.Schema},
		{"ABI-relevant compiler version", identity.CompilerABIVersion},
	} {
		if err := validateIdentityComponent(field.name, field.value); err != nil {
			return err
		}
	}
	return nil
}

// CanonicalKey encodes the two exact identities without delimiter ambiguity or
// dependence on source, target host, traversal order or runtime process state.
// It is only a generation key; it must not replace the complete ABI fingerprint.
// The internal encoding is an ordered JSON pair, not a native artifact format.
// Rules: rules/platform/abi.md — §§5,35–38.
func (identity NativeSchemaIdentity) CanonicalKey() (string, error) {
	if err := identity.Validate(); err != nil {
		return "", err
	}
	encoded, err := json.Marshal([2]string{identity.Schema, identity.CompilerABIVersion})
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// NativeSchemaMismatchError retains both generation identities for a diagnostic
// or rebuild decision without claiming that matching ones are ABI-compatible.
// Rules: rules/platform/abi.md — §§5,37,43.
type NativeSchemaMismatchError struct {
	Expected NativeSchemaIdentity
	Actual   NativeSchemaIdentity
}

// Error explains which native ABI generation changed without dropping version
// provenance or substituting a C/system ABI name.
// Rules: rules/platform/abi.md — §§37,43.
func (failure *NativeSchemaMismatchError) Error() string {
	return fmt.Sprintf("native Sec ABI generation mismatch: expected schema %q with compiler ABI version %q, got schema %q with compiler ABI version %q; rebuild or require an explicit compatibility contract", failure.Expected.Schema, failure.Expected.CompilerABIVersion, failure.Actual.Schema, failure.Actual.CompilerABIVersion)
}

// CheckSameGeneration is a necessary generation check, never sufficient binary
// compatibility validation. In the absence of an explicit compatibility rule,
// either a schema or ABI-relevant compiler-version change fails closed. Invalid
// or absent identities cannot match, including two zero values. Callers must
// still compare the complete ABI contract and CompilationPlan before acceptance.
// Rules: rules/platform/abi.md — §§5,35–37.
func (identity NativeSchemaIdentity) CheckSameGeneration(other NativeSchemaIdentity) error {
	if err := identity.Validate(); err != nil {
		return fmt.Errorf("expected native ABI identity: %w", err)
	}
	if err := other.Validate(); err != nil {
		return fmt.Errorf("actual native ABI identity: %w", err)
	}
	if identity != other {
		return &NativeSchemaMismatchError{Expected: identity, Actual: other}
	}
	return nil
}
