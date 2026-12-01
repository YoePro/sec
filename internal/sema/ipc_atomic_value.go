package sema

import (
	"strings"

	"sec/internal/layout"
)

// IPCAtomicValueFacts separates scalar eligibility from a proved complete
// process-shared atomic contract. Unknown is an outstanding obligation, never
// support; ordinary Atomic support alone cannot establish IPCAtomicValue.
// Rules: rules/concurrency/ipc.md — §§7.3,118,121-124,139,149-150.
type IPCAtomicValueFacts struct {
	Identity         AtomicValueIdentity
	SemanticEligible bool
	Availability     layout.IPCAvailability
	Requirement      layout.IPCRequirement
	Access           layout.ResolvedAtomicAccess
	Capability       layout.IPCCapability
	Reason           string
}

// ResolveIPCAtomicValue derives the conservative IPC-safe scalar subset from
// the canonical ordinary atomic classifier and carrier identity. It preserves
// nominal/contract identity, never dereferences safe references, and excludes
// RawPtr even when ordinary atomics permit it. A positive proof additionally
// needs canonical atomic layout and the selected plan's exact-width complete
// lock-free process-shared capability. No source interface, emulation, provider
// qualification, host inference or runtime implementation is created here.
// Rules: rules/concurrency/ipc.md — §§7.3,83-85,118,121-124;
// rules/concurrency/atomics.md — §§7-10,37A(4)-(9);
// rules/memory/layout.md — §47.6.
func ResolveIPCAtomicValue(typ Type, plan *layout.ResolvedScalarPlan) IPCAtomicValueFacts {
	fact := IPCAtomicValueFacts{Identity: AtomicValueTypeIdentity(typ), Availability: layout.IPCUnknown}
	if typ.Kind == RawPtrType {
		fact.Availability, fact.Reason = layout.IPCUnsupported, "RawPtr carries a process-local address, including behind a named type"
		return fact
	}
	if fact.Identity.Symbolic {
		fact.Reason = "IPC atomic value requires concrete generic substitution"
		return fact
	}
	if !atomicElementTypeSupported(typ) {
		fact.Availability, fact.Reason = layout.IPCUnsupported, "type is outside the IPC-safe ordinary scalar atomic categories"
		return fact
	}
	if fact.Identity.CarrierTypeID == "" {
		fact.Reason = "canonical scalar atomic carrier is unresolved"
		return fact
	}
	fact.SemanticEligible = true
	if plan == nil {
		fact.Reason = "selected CompilationPlan is unavailable"
		return fact
	}
	resolver, err := layout.NewResolver(*plan, plan.Alignments)
	if err != nil {
		fact.Reason = "invalid CompilationPlan: " + err.Error()
		return fact
	}
	atomic := builtinAtomicType()
	atomic.TypeArgs = []Type{typ}
	storage := resolver.Resolve(LayoutRequirementOf(atomic))
	if !storage.Complete() {
		fact.Reason = "atomic storage layout is unresolved: " + strings.Join(storage.Missing, "; ")
		return fact
	}
	fact.Access = storage.Atomic
	fact.Requirement = layout.IPCRequirement{Family: layout.IPCAtomicRepresentation, WidthBits: storage.Atomic.Representation.WidthBits}
	capability, err := plan.IPCCapability(fact.Requirement)
	if err != nil {
		fact.Reason = "invalid IPC capability query: " + err.Error()
		return fact
	}
	fact.Capability, fact.Availability = capability, capability.Availability
	switch capability.Availability {
	case layout.IPCUnknown:
		fact.Reason = "complete lock-free process-shared atomic capability is unproved for this exact representation width"
	case layout.IPCUnsupported:
		fact.Reason = capability.Reason
	}
	return fact
}
