package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const interfaceEffectPrelude = `module main

type Message struct {
	value: int,
}

extern "C" fn Native(value: int32) int32

fn Divide(left: int, right: int) int {
	return left / right
}

interface Work {
	@noAlloc
	@noPanic
	@noBlock
	fn Run(buffer: ref mut byte[], rx: Receiver[Message], divisor: int) int
}

type Job struct {
	value: int,
}

`

// MD-053 conformance proof: a conformance must prove every guarantee its
// requirement declares (G ⊆ P) with the same transitive obligations as an
// explicit attribute on the implementing body. The implementation need not
// repeat the attribute and may be stronger; an allocation, panic, blocking
// operation, unknown callee or untrusted foreign call anywhere on a reachable
// path fails the proof, even when nothing calls the conformance, and the
// error names the type, member, interface and guarantee with the existing
// guarantee diagnostic class (MD053-T13-T22, T24-T26, T46).
//
// Rules:
//   - rules/declarations/interfaces.md — § 6 Amendment MD-053
//   - rules/foundations/attributes.md — §§ 55–68
func TestInterfaceEffectGuaranteeConformance(t *testing.T) {
	valid := map[string]string{
		"unannotated proof": `impl Job implements Work {
	fn Run(buffer: ref mut byte[], rx: Receiver[Message], divisor: int) int {
		return self.value
	}
}`,
		"repeated attributes": `impl Job implements Work {
	@noAlloc
	@noPanic
	@noBlock
	fn Run(buffer: ref mut byte[], rx: Receiver[Message], divisor: int) int {
		return self.value
	}
}`,
		"error result is not a panic": `interface Check {
	@noPanic
	fn Validate() Result[int, ArithmeticError]
}

impl Job implements Check {
	fn Validate() Result[int, ArithmeticError] {
		if self.value < 0 {
			return Err(ArithmeticError.Overflow)
		}
		return Ok(self.value)
	}
}`,
	}
	for name, body := range valid {
		t.Run(name, func(t *testing.T) {
			if errors := analyzeSourceRaw(t, interfaceEffectPrelude+body+"\n"); len(errors) != 0 {
				t.Fatalf("valid conformance rejected: %v", errors)
			}
		})
	}

	invalid := []struct {
		name, body string
		id         string
		want       []string
	}{
		{"allocation", `fn Run(buffer: ref mut byte[], rx: Receiver[Message], divisor: int) int {
		let mut arena := Arena.FromBuffer(buffer)
		let value := arena.New[int]()
		arena.Release()
		return self.value
	}`, diagnostics.NoAllocViolation, []string{"does not satisfy @noAlloc required by interface Work", "reachable allocation"}},
		{"panic in transitive call", `fn Run(buffer: ref mut byte[], rx: Receiver[Message], divisor: int) int {
		return Divide(self.value, divisor)
	}`, diagnostics.NoPanicViolation, []string{"does not satisfy @noPanic required by interface Work", "Divide"}},
		{"blocking", `fn Run(buffer: ref mut byte[], rx: Receiver[Message], divisor: int) int {
		discard rx.Receive()
		return self.value
	}`, diagnostics.NoBlockViolation, []string{"does not satisfy @noBlock required by interface Work", "blocking operation"}},
		{"untrusted foreign call", `fn Run(buffer: ref mut byte[], rx: Receiver[Message], divisor: int) int {
		let mut result: int32 := 0
		unsafe {
			result = Native(1)
		}
		return self.value
	}`, diagnostics.NoAllocViolation, []string{"does not satisfy @noAlloc required by interface Work", "unknown allocation behavior"}},
	}
	for _, check := range invalid {
		t.Run(check.name, func(t *testing.T) {
			source := interfaceEffectPrelude + "impl Job implements Work {\n\t" + check.body + "\n}\n"
			errors := analyzeSourceRaw(t, source)
			var found *Error
			for index := range errors {
				if errors[index].ID == check.id && strings.Contains(errors[index].Message, "type Job method Run") {
					found = &errors[index]
					break
				}
			}
			if found == nil {
				t.Fatalf("missing %s conformance failure in %v", check.id, errors)
			}
			for _, want := range check.want {
				if !strings.Contains(found.Message, want) {
					t.Errorf("message %q is missing %q", found.Message, want)
				}
			}
			if found.Severity != diagnostics.SeverityError || found.PreviousLine == 0 {
				t.Errorf("failure is not a mandatory error related to the requirement: %+v", found)
			}
			if strings.Contains(found.Help, "add @") || strings.Contains(found.Help, "Add @") {
				t.Errorf("help suggests repeating the attribute: %s", found.Help)
			}
		})
	}
}

// Fallible allocation under try still allocates, and a panic reachable only
// through compiler-generated cleanup of a local still violates @noPanic
// (MD053-T23, T25).
//
// Rules:
//   - rules/declarations/interfaces.md — § 6 Amendment MD-053
//   - rules/foundations/attributes.md — "@noAlloc and fallible allocation"
//   - rules/memory/destruction.md — § 29
func TestInterfaceEffectGuaranteeFallibleAllocationAndCleanup(t *testing.T) {
	for _, check := range []struct {
		name, source, id, want string
	}{
		{"fallible allocation", `module main

interface Joiner {
	@noAlloc
	fn Join(left: string, right: string) Result[string, StringError]
}

type Job struct {
	value: int,
}

impl Job implements Joiner {
	fn Join(left: string, right: string) Result[string, StringError] {
		let joined := try left + right
		return Ok(joined)
	}
}
`, diagnostics.NoAllocViolation, "type Job method Join does not satisfy @noAlloc required by interface Joiner"},
		{"generated cleanup", `module main

type Guard struct {
	divisor: int,
}

impl Guard {
	free {
		let ratio := 100 / self.divisor
		discard ratio
	}
}

interface Work {
	@noPanic
	fn Run(divisor: int) int
}

type Job struct {
	value: int,
}

impl Job implements Work {
	fn Run(divisor: int) int {
		let guard := Guard { divisor: divisor }
		let copied := guard.divisor
		return self.value + copied
	}
}
`, diagnostics.NoPanicViolation, "type Job method Run does not satisfy @noPanic required by interface Work"},
	} {
		t.Run(check.name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, check.source)
			for _, err := range errors {
				if err.ID == check.id && strings.Contains(err.Message, check.want) {
					return
				}
			}
			t.Fatalf("missing %q in %v", check.want, errors)
		})
	}
}

// One failing guarantee among several fails the conformance and is the only
// one reported; the conformance fact used by tooling becomes invalid
// (MD053-T19, T21).
//
// Rules:
//   - rules/declarations/interfaces.md — § 6 Amendment MD-053
func TestInterfaceEffectGuaranteeFailureUpdatesConformanceFact(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, interfaceEffectPrelude+`impl Job implements Work {
	fn Run(buffer: ref mut byte[], rx: Receiver[Message], divisor: int) int {
		discard rx.Receive()
		return self.value
	}
}
`)
	if len(errors) != 1 || errors[0].ID != diagnostics.NoBlockViolation {
		t.Fatalf("want exactly the @noBlock failure, got %v", errors)
	}
	for _, fact := range analyzer.InterfaceConformances() {
		if fact.TypeName == "Job" && fact.InterfaceName == "Work" {
			if fact.State != diagnostics.ProofInvalid || len(fact.Failures) != 1 || fact.Failures[0].Member != "Run" {
				t.Fatalf("conformance fact = %+v", fact)
			}
			return
		}
	}
	t.Fatal("no Job/Work conformance fact")
}
