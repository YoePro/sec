package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// allocationFixture wraps one body using s, n and a in a callable of the result
// type, so an unhandled failure is the only possible error.
func allocationFixture(result, body string) string {
	return "module main\nfn Use(a: ref mut Arena, s: string, n: uint) " + result + " {\n    a.Reset()\n    discard s.Len + n\n    " + body + "\n}\nfn main() int { return 0 }\n"
}

// TestAllocationIsNeverSilentlyInfallible checks that every allocating
// operation without a declared panic mode hands its failure to the caller.
// Rules: rules/memory/allocation.md — §§ 10(1)-(6), 23, 30(3).
func TestAllocationIsNeverSilentlyInfallible(t *testing.T) {
	fallible := map[string]struct{ result, value, failure string }{
		"Arena.New":          {"ref mut int", "a.New[int]()", "AllocationError"},
		"Arena.Alloc":        {"ref mut int[]", "a.Alloc[int](n)", "AllocationError"},
		"Arena.WithCapacity": {"Arena", "Arena.WithCapacity(n)", "AllocationError"},
		"Arena.Growable":     {"Arena", "Arena.Growable(n)", "AllocationError"},
		"fill":               {"int[]", "fill(1, n)", "CollectionError"},
		"ToByteArray":        {"byte[]", "s.ToByteArray()", "CollectionError"},
		"ToCharArray":        {"char[]", "s.ToCharArray()", "CollectionError"},
		"ToRuneArray":        {"rune[]", "s.ToRuneArray()", "CollectionError"},
		"ToString":           {"string", "n.ToString()", "StringError"},
	}
	for name, test := range fallible {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, allocationFixture(test.result, "return "+test.value))
			if len(errors) != 1 || !strings.Contains(errors[0].Message, ", "+test.failure+"]") {
				t.Fatalf("want one error naming Result[..., %s], got %v", test.failure, errors)
			}
		})
	}
	for name, statement := range map[string]string{
		"Append":  "let mut xs: int[] := []\n    xs.Append(1)",
		"set Add": "let mut xs: set[uint] := {1u}\n    xs.Add(n)",
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, allocationFixture("void", statement))
			if len(errors) != 1 || !strings.Contains(errors[0].Message, "CollectionError") {
				t.Fatalf("want one unhandled CollectionError, got %v", errors)
			}
		})
	}
	// The two operations whose rules declare a panic mode, and values that
	// need no storage.
	for name, test := range map[string][2]string{
		"string +":    {"string", "s + s"},
		"set literal": {"set[uint]", "{n, 1u}"},
		"empty array": {"int[]", "[]"},
	} {
		t.Run(name, func(t *testing.T) {
			if errors := analyzeSourceRaw(t, allocationFixture(test[0], "return "+test[1])); len(errors) != 0 {
				t.Fatal(errors)
			}
		})
	}
}

// TestNoAllocProfileAcceptsOnlyProvenElimination checks that a build without
// allocation accepts an allocation-capable operation exactly when compile-time
// evaluation has removed the allocation.
// Rules: rules/memory/allocation.md — §§ 22, 27(1)-(5),(8), 30(5).
func TestNoAllocProfileAcceptsOnlyProvenElimination(t *testing.T) {
	for _, test := range []struct {
		name, body string
		removed    bool
	}{
		{"constant concatenation", `let text := "a" + "b"
    discard text.Len`, true},
		{"empty array", `let xs: int[] := []
    discard xs.Len`, true},
		{"default Arena", `let arena := Arena{}
    discard arena`, true},
		{"runtime operand", `let text := Name() + "b"
    discard text.Len`, false},
		{"append of one", `let mut xs: int[] := []
    discard xs.Append(1)`, false},
		{"fill of a known count", `let xs: int[] := try fill(1, 4u) { Err(_) => { return } }
    discard xs.Len`, false},
		{"Arena of a known size", `discard Arena.WithCapacity(64u)`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := parser.New(lexer.New("module main\nstatic let mut Text := \"x\"\nfn Name() string { return Text }\nfn main() void {\n    discard Name()\n    " + test.body + "\n}\n"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			analyzer := NewAnalyzer()
			analyzer.AssumeAllocationPolicy("noalloc")
			errors := analyzer.Analyze(program)
			if test.removed && len(errors) != 0 {
				t.Fatal(errors)
			}
			if !test.removed && (len(errors) == 0 || errors[0].ID != diagnostics.NoAllocViolation && !strings.Contains(errors[0].Message, "\"noalloc\" provides none")) {
				t.Fatalf("want a no-allocation violation, got %v", errors)
			}
		})
	}
}
