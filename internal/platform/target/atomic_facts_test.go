package target

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sec/internal/layout"
)

// atomicProbe is LLVM IR with one function per atomic access of the facts.
func atomicProbe() string {
	orders := map[string]string{"Relaxed": "monotonic", "Acquire": "acquire", "Release": "release", "AcqRel": "acq_rel", "SeqCst": "seq_cst"}
	var out strings.Builder
	for _, bits := range []int{8, 16, 32, 64} {
		for name, order := range orders {
			if name != "Release" && name != "AcqRel" {
				fmt.Fprintf(&out, "define i%[1]d @load%[1]d_%[2]s(ptr %%p) {\n %%v = load atomic i%[1]d, ptr %%p %[3]s, align %[4]d\n ret i%[1]d %%v\n}\n", bits, name, order, bits/8)
			}
			if name != "Acquire" && name != "AcqRel" {
				fmt.Fprintf(&out, "define void @store%[1]d_%[2]s(ptr %%p, i%[1]d %%v) {\n store atomic i%[1]d %%v, ptr %%p %[3]s, align %[4]d\n ret void\n}\n", bits, name, order, bits/8)
			}
			for _, operation := range []string{"xchg", "add", "sub", "and", "or", "xor"} {
				fmt.Fprintf(&out, "define i%[1]d @%[5]s%[1]d_%[2]s(ptr %%p, i%[1]d %%v) {\n %%r = atomicrmw %[5]s ptr %%p, i%[1]d %%v %[3]s, align %[4]d\n ret i%[1]d %%r\n}\n", bits, name, order, bits/8, operation)
			}
			for _, failure := range []string{"monotonic", "acquire", "seq_cst"} {
				fmt.Fprintf(&out, "define i1 @cas%[1]d_%[2]s_%[5]s(ptr %%p, i%[1]d %%e, i%[1]d %%d) {\n %%r = cmpxchg ptr %%p, i%[1]d %%e, i%[1]d %%d %[3]s %[5]s, align %[4]d\n %%x = extractvalue { i%[1]d, i1 } %%r, 1\n ret i1 %%x\n}\n", bits, name, order, bits/8, failure)
			}
		}
	}
	for name, order := range orders {
		if name != "Relaxed" {
			fmt.Fprintf(&out, "define void @fence_%s() {\n fence %s\n ret void\n}\n", name, order)
		}
	}
	return out.String()
}

// TestAtomicFactsMatchCodeGeneration checks the table against the code
// generator: on every registered triple that has facts, each width, operation
// and order is an in-line instruction sequence and never a call.
// Rules: rules/concurrency/atomics.md — §§ 37A(10)-(12), 38(3)-(4).
func TestAtomicFactsMatchCodeGeneration(t *testing.T) {
	llc := "/usr/lib/llvm-22/bin/llc"
	if _, err := os.Stat(llc); err != nil {
		if llc, err = exec.LookPath("llc"); err != nil {
			t.Skip("llc not found; the atomic facts are not re-verified in this run")
		}
	}
	probe := filepath.Join(t.TempDir(), "atomics.ll")
	if err := os.WriteFile(probe, []byte(atomicProbe()), 0o600); err != nil {
		t.Fatal(err)
	}
	call := regexp.MustCompile(`(?m)^\s+(call|callq|bl|blx|jmp|b)\s+[^.\s]*(atomic|sync|aarch64|Interlocked)`)
	verified := 0
	for _, definition := range Definitions() {
		if definition.AtomicAlignments() == nil {
			continue
		}
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		args := append([]string{"-mtriple=" + definition.LLVMTriple, probe, "-o", "-"}, plan.CPU.Codegen...)
		assembly, err := exec.Command(llc, args...).CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v\n%.400s", definition.LLVMTriple, err, assembly)
			continue
		}
		if helper := call.Find(assembly); helper != nil {
			t.Errorf("%s calls a runtime helper:%s", definition.LLVMTriple, helper)
		}
		verified++
	}
	if verified < 12 {
		t.Errorf("only %d triples verified", verified)
	}
}

// TestRegisteredAtomicFacts: the verified architectures support every order
// of § 24(1), another order, width or an interrupt stays unproven, and the
// facts follow a processor that is selected later.
// Rules: rules/concurrency/atomics.md — §§ 24(1), 37A(9)-(14), 39(2).
func TestRegisteredAtomicFacts(t *testing.T) {
	key := layout.AtomicCapabilityKey{CarrierTypeID: ":uint:uint64", Representation: layout.StorageRepresentation{Class: layout.IntegerStorage, WidthBits: 64},
		SizeBytes: 8, AlignmentBytes: 8, Operation: "CompareExchange", Order: "AcqRel", FailureOrder: "Acquire", Context: layout.AtomicContextThread, NoBlocking: true}
	interrupt, underaligned, sized := key, key, key
	interrupt.Context, interrupt.InterruptSafe = layout.AtomicContextInterrupt, true
	underaligned.AlignmentBytes = 4
	sized.CarrierTypeID = ":uint:uint128"
	for _, definition := range Definitions() {
		if definition.PointerWidthBits == 0 {
			continue
		}
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		query := func(plan layout.ResolvedScalarPlan, key layout.AtomicCapabilityKey) layout.AtomicAvailability {
			fact, err := plan.AtomicCapability(layout.AtomicRequirement{SemanticTypeID: ":uint:uint64", Provenance: "test", Key: key})
			if err != nil {
				t.Fatal(err)
			}
			if fact.Availability == layout.AtomicSupported && (fact.Activation != layout.AtomicEnabled || fact.Provenance != AtomicProvenance) {
				t.Errorf("%s: %+v", definition.LLVMTriple, fact)
			}
			return fact.Availability
		}
		want := layout.AtomicUnknown
		switch definition.Arch {
		case "amd64", "arm64", "armv7":
			want = layout.AtomicSupported
		}
		if got := query(plan, key); got != want {
			t.Errorf("%s: %s, want %s", definition.LLVMTriple, got, want)
		}
		for _, other := range []layout.AtomicCapabilityKey{interrupt, underaligned, sized} {
			if got := query(plan, other); got != layout.AtomicUnknown {
				t.Errorf("%s: %+v is %s", definition.LLVMTriple, other, got)
			}
		}
		// A plan that changes after the binding is refused until it is bound again.
		if want == layout.AtomicSupported {
			plan.CPU.Tune = "other"
			if plan.Validate() == nil {
				t.Errorf("%s: facts of another plan are accepted", definition.LLVMTriple)
			}
			if plan, err = definition.WithAtomicFacts(plan); err != nil || query(plan, key) != want {
				t.Errorf("%s: facts are not bound again: %v", definition.LLVMTriple, err)
			}
		}
	}
}
