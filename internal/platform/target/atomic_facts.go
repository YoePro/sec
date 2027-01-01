package target

import (
	"fmt"
	"sync"

	"sec/internal/layout"
)

// AtomicProvenance names the evidence for every atomic fact below. The
// instruction-set manuals guarantee that one naturally aligned access of these
// widths is single-copy atomic, and TestAtomicFactsMatchCodeGeneration checks
// on each registered triple that the code generator uses those instructions in
// line, without a call to a runtime helper that could block.
const AtomicProvenance = "instruction-set manual, checked against LLVM 22 code generation"

// atomicArchitecture is one instruction set with native atomics on 8, 16, 32
// and 64 bits. Mechanisms name the instructions of each operation family.
type atomicArchitecture struct {
	load, store, modify, exchange, fence string
}

// atomicArchitectures are the verified instruction sets. Any other
// architecture has no atomic facts, so its operations stay unproven:
//   - armv6 has byte, half-word and double-word exclusives only from ARMv6K;
//   - thumbv6m, thumbv7m and RISC-V without A call runtime helpers;
//   - WebAssembly without threads has no atomic instructions.
//
// Rules: rules/concurrency/atomics.md — §§ 37A(10)-(12), 38(1)-(4);
// rules/platform/platform_model.md — §§ 9, 14.
var atomicArchitectures = map[string]atomicArchitecture{
	"amd64": {load: "mov", store: "mov/xchg", modify: "xchg/lock xadd/lock cmpxchg", exchange: "lock cmpxchg", fence: "mfence/compiler ordering"},
	"arm64": {load: "ldr/ldar", store: "str/stlr", modify: "ldxr+stxr/LSE", exchange: "ldxr+stxr/cas", fence: "dmb"},
	"armv7": {load: "ldr/ldrexd+dmb", store: "str/strexd+dmb", modify: "ldrex+strex", exchange: "ldrex+strex", fence: "dmb"},
}

// atomicCarriers are the primitive carriers of atomics.md § 37A(4) by the
// identity Sema's type service gives them, with their widths; zero is the
// plan's pointer width. A raw pointer has none until the
// layout service resolves its atomic representation.
var atomicCarriers = []struct {
	identity string
	bits     uint16
}{
	{":bool:bool", 8}, {":uint:byte", 8}, {":int:int8", 8}, {":uint:uint8", 8}, {":int:int16", 16}, {":uint:uint16", 16},
	{":int:int32", 32}, {":uint:uint32", 32}, {":int:int64", 64}, {":uint:uint64", 64}, {":int:int", 0}, {":uint:uint", 0},
}

// atomicTables holds one validated table per architecture and pointer width.
var atomicTables sync.Map

// atomicTable derives the concrete facts of an architecture: every operation
// and order on every carrier, in each category where ordinary instructions
// run. An interrupt category needs a target with interrupts and is not proven.
// Rules: rules/concurrency/atomics.md — §§ 24(1), 37A(6)-(11), 39(2).
func atomicTable(arch string, pointerBits uint16) (*layout.AtomicCapabilityTable, error) {
	name := fmt.Sprintf("%s/%d", arch, pointerBits)
	if table, ok := atomicTables.Load(name); ok {
		return table.(*layout.AtomicCapabilityTable), nil
	}
	set := atomicArchitectures[arch]
	var facts []layout.AtomicCapability
	prove := func(key layout.AtomicCapabilityKey, mechanism string) {
		for _, context := range []layout.ContextID{layout.ContextOrdinary, layout.ContextTask, layout.ContextThread, layout.ContextStartup, layout.ContextShutdown} {
			for _, noBlocking := range []bool{false, true} {
				key.Context, key.NoBlocking = context, noBlocking
				facts = append(facts, layout.AtomicCapability{Key: key, Availability: layout.AtomicSupported, Provenance: AtomicProvenance,
					Implementation: layout.AtomicImplementation{Kind: layout.AtomicNativeInstruction, Identity: arch + ": " + mechanism,
						LockFree: layout.AtomicPropertyYes, Blocking: layout.AtomicPropertyNo}})
			}
		}
	}
	reads, writes := []string{"Relaxed", "Acquire", "SeqCst"}, []string{"Relaxed", "Release", "SeqCst"}
	all := []string{"Relaxed", "Acquire", "Release", "AcqRel", "SeqCst"}
	for _, order := range all[1:] {
		prove(layout.AtomicCapabilityKey{Operation: "Fence", Order: order}, set.fence)
	}
	for _, carrier := range atomicCarriers {
		bits := carrier.bits
		if bits == 0 {
			bits = pointerBits
		}
		base := layout.AtomicCapabilityKey{CarrierTypeID: carrier.identity,
			Representation: layout.StorageRepresentation{Class: layout.IntegerStorage, WidthBits: bits}, SizeBytes: uint64(bits) / 8, AlignmentBytes: uint64(bits) / 8}
		with := func(operation, order, failure string) layout.AtomicCapabilityKey {
			key := base
			key.Operation, key.Order, key.FailureOrder = operation, order, failure
			return key
		}
		for _, order := range reads {
			prove(with("Load", order, ""), set.load)
		}
		for _, order := range writes {
			prove(with("Store", order, ""), set.store)
		}
		for _, order := range all {
			prove(with("Swap", order, ""), set.modify)
			for _, failure := range reads {
				prove(with("CompareExchange", order, failure), set.exchange)
			}
			if carrier.identity == ":bool:bool" {
				continue
			}
			for _, operation := range []string{"FetchAdd", "FetchSub", "FetchAnd", "FetchOr", "FetchXor"} {
				prove(with(operation, order, ""), set.modify)
			}
		}
	}
	table, err := layout.NewAtomicCapabilityTable(facts)
	if err != nil {
		return nil, fmt.Errorf("atomic facts of %s: %w", arch, err)
	}
	stored, _ := atomicTables.LoadOrStore(name, table)
	return stored.(*layout.AtomicCapabilityTable), nil
}

// AtomicAlignments are the verified minimum alignments of atomic storage: an
// access is single-copy atomic at its natural alignment. An architecture
// without atomic facts has none, and its Atomic[T] layouts stay incomplete.
// Rules: rules/memory/layout.md — §§ 8(8), 47.6.
func (definition Definition) AtomicAlignments() layout.ScalarAlignments {
	if _, known := atomicArchitectures[definition.Arch]; !known || definition.LLVMTriple == "" {
		return nil
	}
	facts := layout.ScalarAlignments{}
	for _, bits := range []uint16{8, 16, 32, 64} {
		facts[layout.StorageRepresentation{Class: layout.IntegerStorage, WidthBits: bits}] = uint64(bits) / 8
	}
	return facts
}

// WithAtomicFacts binds the architecture's atomic facts to the finished plan.
// Every profile family enables atomics that the target supports. A plan whose
// definition carries its own facts, or whose architecture has none, is
// returned unchanged, and so is a plan without a resolved profile family.
// Rules: rules/platform/target_profiles.md — §§ 5-6, 10, 23;
// rules/concurrency/atomics.md — § 37A(10)-(11), (14).
func (definition Definition) WithAtomicFacts(plan layout.ResolvedScalarPlan) (layout.ResolvedScalarPlan, error) {
	if definition.Atomics != (layout.AtomicCapabilities{}) || definition.Profile == "" || definition.AtomicAlignments() == nil {
		return plan, nil
	}
	state, err := DispositionEnabledIfSupported.Resolve(layout.CapabilitySupported, layout.CapabilityUnresolved)
	if err != nil {
		return layout.ResolvedScalarPlan{}, err
	}
	table, err := atomicTable(definition.Arch, definition.PointerWidthBits)
	if err != nil {
		return layout.ResolvedScalarPlan{}, err
	}
	return plan.WithAtomicCapabilityTable(layout.AtomicProfilePolicy{Activation: state.Activation, Provenance: definition.Profile + " profile: atomics are enabled if supported"}, table)
}
