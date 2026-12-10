package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const namedFunctionTypeEffectPrelude = `module main

type Message struct {
	value: int,
}

@noPanic
type Div fn(int, int) int

type PlainDiv fn(int, int) int

@noPanic
@noAlloc
@noBlock
type Strong fn(int, int) int

@noAlloc
type Fill fn(ref mut byte[]) int

@noBlock
type Pull fn(Receiver[Message]) int

fn Safe(left: int, right: int) int {
	if left > right {
		return left
	}
	return right
}

fn Divide(left: int, right: int) int {
	return left / right
}

fn Allocate(buffer: ref mut byte[]) int {
	let mut arena := Arena.FromBuffer(buffer)
	discard arena.New[int]()
	arena.Release()
	return 0
}

fn NoAllocation(buffer: ref mut byte[]) int {
	discard buffer
	return 0
}

fn Receive(rx: Receiver[Message]) int {
	discard rx.Receive()
	return 0
}

`

// MD-045 T09/T10: guarantees declared on a named function type describe
// invocation through it. A call through such a value uses the declared set
// instead of the unknown-callee effects, while a plain function type still
// carries none merely because of its shape.
//
// Rules:
//   - rules/foundations/attributes.md — § 68(8)
//   - rules/analysis/effect_analysis.md — § 12(6)
func TestNamedFunctionTypeInvocationUsesDeclaredGuarantees(t *testing.T) {
	valid := namedFunctionTypeEffectPrelude + `@noPanic
@noAlloc
@noBlock
fn CallStrong(handler: Strong) int {
	return handler(4, 2)
}

@noPanic
fn CallDiv(handler: Div) int {
	return handler(4, 2)
}

fn main() int {
	discard CallStrong(Strong(Safe))
	discard CallDiv(Div(Safe))
	return 0
}
`
	if errors := analyzeSourceRaw(t, valid); len(errors) != 0 {
		t.Fatalf("invocation through declared guarantees was rejected: %v", errors)
	}

	cases := []struct {
		name, body, id, want string
	}{
		{"plain type has no guarantee", `@noPanic
fn CallPlain(handler: PlainDiv) int {
	return handler(4, 2)
}
`, diagnostics.NoPanicViolation, "may-panic-unknown-callee"},
		{"declared set covers only its own guarantees", `@noAlloc
fn CallDiv(handler: Div) int {
	return handler(4, 2)
}
`, diagnostics.NoAllocViolation, "does not satisfy @noAlloc"},
	}
	for _, check := range cases {
		t.Run(check.name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, namedFunctionTypeEffectPrelude+check.body+"\nfn main() int {\n\treturn 0\n}\n")
			if !hasNamedFunctionTypeError(errors, check.id, check.want) {
				t.Fatalf("missing %s %q in %v", check.id, check.want, errors)
			}
		})
	}
}

// MD-045 T34–T36 / functions.md § 25: every conversion into a named function
// type proves the type's missing guarantees from each closed target's complete
// summary; an unknown target cannot strengthen a contract, a source whose own
// type declares the guarantee carries it, and a weakening conversion forgets
// guarantees. An unsafe context cannot establish the target contract.
//
// Rules:
//   - rules/declarations/functions.md — § 25
//   - rules/foundations/attributes.md — § 68(8)
func TestNamedFunctionTypeIntroductionProvesGuarantees(t *testing.T) {
	valid := []struct{ name, body string }{
		{"proven named function", `fn main() int {
	let handler := Div(Safe)
	return handler(1, 1)
}`},
		{"proven allocation-free function", `fn main() int {
	discard Fill(NoAllocation)
	return 0
}`},
		{"source contract carries guarantee", `fn Narrow(strong: Strong) Div {
	return Div(strong)
}

fn main() int {
	return 0
}`},
		{"weakening forgets guarantee", `fn Widen(handler: Div) PlainDiv {
	return PlainDiv(handler)
}

fn main() int {
	return 0
}`},
		{"capturing closure with proven invocation", `fn main() int {
	let offset := 3
	let handler := Div(capture(offset) fn(left: int, right: int) int {
		if left > offset {
			return left
		}
		return right
	})
	return handler(1, 2)
}`},
	}
	for _, check := range valid {
		t.Run(check.name, func(t *testing.T) {
			if errors := analyzeSourceRaw(t, namedFunctionTypeEffectPrelude+check.body+"\n"); len(errors) != 0 {
				t.Fatalf("proven introduction was rejected: %v", errors)
			}
		})
	}

	invalid := []struct {
		name, body, id string
		want           []string
		unproven       bool
	}{
		{"panicking function", `fn main() int {
	discard Div(Divide)
	return 0
}`, diagnostics.NoPanicViolation, []string{"value Divide introduced into function type Div does not satisfy @noPanic", "Divide has reachable"}, false},
		{"allocating function", `fn main() int {
	discard Fill(Allocate)
	return 0
}`, diagnostics.NoAllocViolation, []string{"introduced into function type Fill does not satisfy @noAlloc", "allocation"}, false},
		{"blocking function", `fn main() int {
	discard Pull(Receive)
	return 0
}`, diagnostics.NoBlockViolation, []string{"introduced into function type Pull does not satisfy @noBlock", "blocking operation"}, false},
		{"panicking closure", `fn main() int {
	discard Div(fn(left: int, right: int) int {
		return left / right
	})
	return 0
}`, diagnostics.NoPanicViolation, []string{"introduced into function type Div does not satisfy @noPanic"}, false},
		{"unsafe does not establish the contract", `fn main() int {
	unsafe {
		discard Div(Divide)
	}
	return 0
}`, diagnostics.NoPanicViolation, []string{"value Divide introduced into function type Div does not satisfy @noPanic"}, false},
		{"strengthening an unknown value", `fn Strengthen(plain: PlainDiv) Div {
	return Div(plain)
}

fn main() int {
	return 0
}`, diagnostics.NoPanicViolation, []string{"value plain introduced into function type Div does not satisfy @noPanic", "unknown callable target"}, true},
		{"strengthening beyond the source contract", `fn Strengthen(handler: Div) Strong {
	return Strong(handler)
}

fn main() int {
	return 0
}`, diagnostics.NoAllocViolation, []string{"introduced into function type Strong does not satisfy @noAlloc"}, true},
	}
	for _, check := range invalid {
		t.Run(check.name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, namedFunctionTypeEffectPrelude+check.body+"\n")
			var found *Error
			for index := range errors {
				if errors[index].ID == check.id && strings.Contains(errors[index].Message, check.want[0]) {
					found = &errors[index]
					break
				}
			}
			if found == nil {
				t.Fatalf("missing %s introduction failure in %v", check.id, errors)
			}
			for _, want := range check.want[1:] {
				if !strings.Contains(found.Message, want) {
					t.Errorf("message %q is missing %q", found.Message, want)
				}
			}
			if found.Severity != diagnostics.SeverityError || found.PreviousLine == 0 || found.RelatedLabel != "function type guarantee" {
				t.Errorf("failure is not a mandatory error related to the type guarantee: %+v", found)
			}
			wantState := diagnostics.ProofInvalid
			if check.unproven {
				wantState = diagnostics.ProofUnproven
			}
			if found.ProofState != wantState {
				t.Errorf("proof state = %q, want %q", found.ProofState, wantState)
			}
		})
	}
}

// MD-045 T69: a named callable type keeps an independent execution
// requirement and its effect guarantees; neither replaces the other.
// Rules: rules/foundations/attributes.md — § 68(8); rules/types/types.md — § 33(7).
func TestNamedFunctionTypeEffectsAndRequirementsAreIndependent(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `module main

@noPanic
type Callback fn(int) int require(thread)

fn main() int {
	return 0
}
`)
	if len(errors) != 0 {
		t.Fatalf("unexpected errors: %v", errors)
	}
	typ, ok := analyzer.types["Callback"]
	if !ok {
		t.Fatal("Callback type is missing")
	}
	if len(typ.FunctionEffectGuarantees) != 1 || typ.FunctionEffectGuarantees[0].Guarantee != GuaranteeNoPanic {
		t.Errorf("effect guarantees = %+v, want @noPanic", typ.FunctionEffectGuarantees)
	}
	if len(typ.FunctionRequirements) != 1 || typ.FunctionRequirements[0] != "thread" {
		t.Errorf("requirements = %v, want [thread]", typ.FunctionRequirements)
	}
}

func hasNamedFunctionTypeError(errors []Error, id, want string) bool {
	for _, err := range errors {
		if err.ID == id && strings.Contains(err.Message, want) {
			return true
		}
	}
	return false
}
