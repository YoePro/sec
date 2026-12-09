package abi

import (
	"encoding/json"
	"fmt"
)

// ConventionFamily is the source-facing ABI family, independent of the
// physical model chosen for that family by the active CompilationPlan.
// Zero is unresolved, never an implicit Sec or compiler-host default.
// Rules: rules/platform/abi.md — §§3–4.
type ConventionFamily string

const (
	ConventionSec    ConventionFamily = "Sec"
	ConventionC      ConventionFamily = "C"
	ConventionSystem ConventionFamily = "system"
)

// Validate admits exactly the three canonical families; C and system stay
// distinct even when a plan deliberately selects equivalent physical models.
// Rules: rules/platform/abi.md — §4.
func (family ConventionFamily) Validate() error {
	switch family {
	case ConventionSec, ConventionC, ConventionSystem:
		return nil
	default:
		return fmt.Errorf("unresolved or invalid ABI family %q: expected Sec, C or system", family)
	}
}

// ConventionIdentity preserves a selected family and its opaque resolved model
// identity. Native Sec additionally requires its ABI schema/compiler generation;
// foreign families cannot carry that native schema as their own ABI identity.
// Model is supplied by the owning resolver, never guessed from a triple, OS,
// backend convention number or another family's selection.
//
// Matching values identify selections only. They are not ABISignatures and
// cannot establish argument/result transport or complete binary compatibility.
// Rules: rules/platform/abi.md — §§3–5,35–37.
type ConventionIdentity struct {
	Family       ConventionFamily
	Model        string
	NativeSchema NativeSchemaIdentity
}

// Validate rejects unresolved models, missing native generations and foreign
// models contaminated with native schema metadata. It neither looks up target
// models nor authorizes physical convention reuse between families.
// Rules: rules/platform/abi.md — §§3–5,36–37.
func (identity ConventionIdentity) Validate() error {
	if err := identity.Family.Validate(); err != nil {
		return err
	}
	if err := validateIdentityComponent(string(identity.Family)+" ABI model", identity.Model); err != nil {
		return err
	}
	if identity.Family == ConventionSec {
		if err := identity.NativeSchema.Validate(); err != nil {
			return fmt.Errorf("Sec ABI model %q: %w", identity.Model, err)
		}
	} else if identity.NativeSchema != (NativeSchemaIdentity{}) {
		return fmt.Errorf("%s ABI model %q cannot use native Sec schema/compiler identity", identity.Family, identity.Model)
	}
	return nil
}

// CanonicalKey qualifies the exact selected model by ABI family and retains
// the native generation only in the Sec domain. Thus the same model spelling
// in C, system and Sec cannot alias a cache/metadata identity accidentally.
// This ordered internal encoding is not a persisted artifact format, nor is
// key equality a replacement for complete physical ABI compatibility checks.
// Rules: rules/platform/abi.md — §§3–5,35–38.
func (identity ConventionIdentity) CanonicalKey() (string, error) {
	if err := identity.Validate(); err != nil {
		return "", err
	}
	encoded, err := json.Marshal([4]string{string(identity.Family), identity.Model, identity.NativeSchema.Schema, identity.NativeSchema.CompilerABIVersion})
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
