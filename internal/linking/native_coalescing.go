package linking

import (
	"fmt"
	"sort"
)

// NativeDefinitionIdentity is the canonical definition-equivalence identity
// supplied by compiler-generated/specialization metadata, not a source name,
// encoded symbol, object filename or guess based on equal machine code.
// Rules: rules/compiler/linking.md — §§8,23-25.
type NativeDefinitionIdentity string

type NativeCoalescingKind string

const (
	CoalescingGenerated      NativeCoalescingKind = "compiler-generated"
	CoalescingSpecialization NativeCoalescingKind = "specialization"
)

// NativeCoalescing is an explicit producer-owned equivalence contract. A zero
// value means ordinary non-coalescible linkage. A nonzero contract needs an
// eligible origin, canonical definition identity and resolved ABI fingerprint.
// The ABI owner supplies that fingerprint; this service does not classify ABI.
// Rules: rules/compiler/linking.md — §§24-25.
type NativeCoalescing struct {
	Kind       NativeCoalescingKind
	Definition NativeDefinitionIdentity
	ABI        ABIFingerprint
}

// validateNativeCoalescing rejects incomplete or unauthorized metadata, even on
// a singleton definition. A weak/link-once spelling or matching ABI alone is
// never a source-language exception to duplicate-definition rejection.
// Rules: rules/compiler/linking.md — §§23-25.
func validateNativeCoalescing(contract NativeCoalescing) error {
	if contract == (NativeCoalescing{}) {
		return nil
	}
	if (contract.Kind != CoalescingGenerated && contract.Kind != CoalescingSpecialization) || contract.Definition == "" || contract.ABI == "" {
		return fmt.Errorf("coalescing requires explicit generated/specialization origin, canonical definition identity and ABI fingerprint")
	}
	return nil
}

// nativeDefinitionConflict checks the whole group with deterministic precedence
// for missing authorization, definition mismatch and ABI mismatch. Every marked
// provider must describe the same canonical definition under compatible ABI;
// equal ABI fingerprints are the conservative compatibility proof consumed here.
// Rules: rules/compiler/linking.md — §§23-25.
func nativeDefinitionConflict(group []NativeDefinition) NativeDefinitionConflictReason {
	if len(group) < 2 {
		return ""
	}
	for _, definition := range group {
		if definition.Coalescing.Kind == "" {
			return NativeDefinitionNotCoalescible
		}
	}
	for _, definition := range group {
		if definition.Coalescing.Definition != group[0].Coalescing.Definition {
			return NativeDefinitionIdentityMismatch
		}
	}
	for _, definition := range group {
		if definition.Coalescing.ABI != group[0].Coalescing.ABI {
			return NativeDefinitionABIMismatch
		}
	}
	return ""
}

// validateArchiveCoalescing ties every explicit equivalence contract to a real
// native definition in that unit, without applying native rules to foreign
// provider identities or inferring contracts for unmarked definitions.
// Rules: rules/compiler/linking.md — §§18-19,24-27.
func validateArchiveCoalescing(unit ArchiveLinkUnit) error {
	symbols := make([]BinarySymbolIdentity, 0, len(unit.Coalescing))
	for symbol := range unit.Coalescing {
		symbols = append(symbols, symbol)
	}
	sort.Slice(symbols, func(i, j int) bool { return symbols[i].String() < symbols[j].String() })
	defined := map[BinarySymbolIdentity]bool{}
	for _, definition := range unit.Definitions {
		if definition.Native.Valid() {
			defined[definition.Native] = true
		}
	}
	for _, symbol := range symbols {
		contract := unit.Coalescing[symbol]
		if !symbol.Valid() || !defined[symbol] {
			return fmt.Errorf("coalescing metadata names an absent native definition in link unit %q", unit.ID)
		}
		if contract == (NativeCoalescing{}) {
			return fmt.Errorf("empty explicit coalescing contract in link unit %q", unit.ID)
		}
		if err := validateNativeCoalescing(contract); err != nil {
			return fmt.Errorf("link unit %q: %w", unit.ID, err)
		}
	}
	return nil
}

// cloneArchiveCoalescing detaches retained canonical identity/ABI contracts from
// the caller's mutable metadata map; contract values themselves are immutable.
// Rules: rules/compiler/linking.md — §§24,26-27.
func cloneArchiveCoalescing(source map[BinarySymbolIdentity]NativeCoalescing) map[BinarySymbolIdentity]NativeCoalescing {
	if source == nil {
		return nil
	}
	result := make(map[BinarySymbolIdentity]NativeCoalescing, len(source))
	for symbol, contract := range source {
		result[symbol] = contract
	}
	return result
}
