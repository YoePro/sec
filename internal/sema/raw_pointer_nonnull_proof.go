package sema

import "sec/internal/ast"

// provenNonNullRawPointerBinding retains only immutable copied evidence or a
// dominating path test on a binding stable for the whole callable. Mutable,
// volatile and escaped bindings cannot retain a test across unknown writes.
// This discharges only non-nullness, never lifetime, alignment or authority.
// Rules: rules/platform/ffi.md — §11; rules/memory/raw_pointers.md — §§7,18A,32.
func (a *Analyzer) provenNonNullRawPointerBinding(name string) (Symbol, bool) {
	symbol, ok := a.symbols.lookup(name)
	if !ok || symbol.Volatile || dereferenceType(symbol.Type).Kind != RawPtrType || symbol.RawPointerNull && !symbol.Mutable {
		return Symbol{}, false
	}
	if symbol.RawPointerNonNull && !symbol.Mutable {
		return symbol, true
	}
	if !a.currentStableBindings[name] {
		return Symbol{}, false
	}
	for _, active := range a.activeConditionFacts {
		if active.fact.Condition != nil && conditionProvesRawNullability(active.fact.Condition, name, active.fact.Kind != ConditionFactLogicalRHSFalse, false) {
			return symbol, true
		}
	}
	return Symbol{}, false
}

// ResolvedRawReferenceConversion records the independently established
// non-null proof at an accepted unsafe AsRef/AsRefMut property. A false flag
// leaves that obligation with the unsafe caller; a true one proves no other
// safe-reference obligations. The source pointer type remains nullable.
// Rules: rules/platform/ffi.md — §11; rules/memory/raw_pointers.md — §§18A,32(2–3).
type ResolvedRawReferenceConversion struct {
	Pointer, Reference Type
	NonNullProven      bool
}

// recordRawReferenceConversion snapshots the accepted conversion using only
// the current compiler path facts, without manufacturing complete validity.
// Rules: rules/memory/raw_pointers.md — §§18A,32(2–3); rules/platform/ffi.md — §11.
func (a *Analyzer) recordRawReferenceConversion(member *ast.MemberExpression, pointer, reference Type) {
	if a.summaryPass || a.iterationDependencyProbe || !a.callGraphPathReachable {
		return
	}
	proven := false
	if id, ok := member.Object.(*ast.Identifier); ok {
		_, proven = a.provenNonNullRawPointerBinding(id.Value)
	}
	a.rawReferenceConversions[member] = ResolvedRawReferenceConversion{semanticSnapshotType(pointer), semanticSnapshotType(reference), proven}
}

// ResolvedRawReferenceConversionOf returns detached, occurrence-specific proof
// facts. Unknown or rejected properties have no successful conversion fact.
// Rules: rules/compiler/compiler_analysis.md — §18; rules/memory/raw_pointers.md — §32.
func (a *Analyzer) ResolvedRawReferenceConversionOf(member *ast.MemberExpression) (ResolvedRawReferenceConversion, bool) {
	if a == nil || member == nil {
		return ResolvedRawReferenceConversion{}, false
	}
	fact, ok := a.rawReferenceConversions[member]
	if !ok {
		return ResolvedRawReferenceConversion{}, false
	}
	fact.Pointer = semanticSnapshotType(fact.Pointer)
	fact.Reference = semanticSnapshotType(fact.Reference)
	return fact, true
}
