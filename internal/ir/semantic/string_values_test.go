package semantic

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

func buildStringValueSource(t *testing.T, source string, maxPackage uint8) (*Module, error) {
	t.Helper()
	parsed := parser.New(lexer.NewWithFile(source, "string_values.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	analyzer := sema.NewAnalyzer()
	if errors := analyzer.Analyze(parsed.Program); len(errors) != 0 {
		t.Fatal(errors)
	}
	return Build(parsed.Program, analyzer, BuildOptions{RequestedModule: "main", SourceFiles: []string{"string_values.sec"}, MaxPackage: maxPackage})
}

const stringValueSource = `module main

fn same(a: string, b: string) bool {
    return a == b
}

fn differ(a: string, b: string) bool {
    return a != b
}

fn counts(text: string) uint {
    return text.Len + text.SizeOf
}

fn main() int {
    if same("a", "a") && !differ("a", "a") && counts("é") == 3 {
        return 0
    }
    return 1
}
`

// P23 phase A at the native package level: string parameters are immediate,
// Len is string.rune-len and value SizeOf string.byte-len over the value, and
// equality is one string.equals (with bool.not for !=); no Place, allocation
// or slice operation is involved.
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 5, 7, 10, 12, 38.
func TestStringValuesBuildVerifiedOperations(t *testing.T) {
	module, err := buildStringValueSource(t, stringValueSource, 14)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	for _, want := range []string{"string.equals %", "bool.not %", "string.rune-len %", "string.byte-len %"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	for _, forbidden := range []string{"place.", "slice.", "string.materialize", "alloc"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("phase-A string values must not use %q:\n%s", forbidden, text)
		}
	}
}

// The verifier rejects a byte count over a non-string and an equality whose
// result is not bool.
func TestStringValueVerifierRejectsWrongTypes(t *testing.T) {
	types := NewTypeTable()
	uintType := types.Intern(Type{Kind: TypeUint, Name: "uint", TargetSize: true})
	stringType := types.Intern(Type{Kind: TypeString, Name: "string"})
	values := map[ValueID]Value{1: {ID: 1, Type: uintType}, 2: {ID: 2, Type: stringType}, 3: {ID: 3, Type: stringType}}
	bad := Operation{Kind: OpStringByteLength, Operands: []ValueID{1}, Results: []Value{{ID: 4, Type: uintType}}}
	if err := verifyStringValueOperation(types, bad, values); err == nil {
		t.Fatal("byte length over uint accepted")
	}
	wrongResult := Operation{Kind: OpStringEquals, Operands: []ValueID{2, 3}, Results: []Value{{ID: 5, Type: uintType}}}
	if err := verifyStringValueOperation(types, wrongResult, values); err == nil {
		t.Fatal("string.equals with uint result accepted")
	}
	good := Operation{Kind: OpStringByteLength, Operands: []ValueID{2}, Results: []Value{{ID: 6, Type: uintType}}}
	if err := verifyStringValueOperation(types, good, values); err != nil {
		t.Fatal(err)
	}
}

// Derived struct equality compares a builtin string field by content
// through string.equals (P23 § 12; operators.md § 51(5)).
func TestStructEqualityComparesStringFields(t *testing.T) {
	module, err := analyzedModule(t, `module main

type Tagged struct {
    id: int,
    name: string,
}

fn Same(a: Tagged, b: Tagged) bool {
    return a == b
}

fn main() int {
    return 0
}
`, 21)
	if err != nil {
		t.Fatal(err)
	}
	if text := Format(module); !strings.Contains(text, "string.equals %") {
		t.Fatalf("missing string.equals in:\n%s", text)
	}
}

// The compiler-known len(text) is the same Unicode scalar count as text.Len:
// one string.rune-len over the evaluated argument, never a call.
func TestStringLenCallIsRuneLength(t *testing.T) {
	module, err := buildStringValueSource(t, `module main

fn scalars(text: string) uint {
    return len(text)
}

fn main() int {
    if scalars("éΩ") == 2 {
        return 0
    }
    return 1
}
`, 14)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	text := Format(module)
	if !strings.Contains(text, "string.rune-len %") || strings.Contains(text, "call @len") || strings.Contains(text, "string.byte-len") {
		t.Fatalf("len(text) must lower to string.rune-len:\n%s", text)
	}
}

// Identity string.ToString() is Ok(self): one result.ok over the receiver,
// no call to the core method and no allocation (package23.md § 26). From
// package 15 the receiver borrow is read once through its reference.
func TestStringToStringIsOkSelf(t *testing.T) {
	source := `module main

fn copyOf(text: string) Result[string, StringError] {
    return text.ToString()
}

fn main() int {
    return 0
}
`
	for _, level := range []uint8{14, 18} {
		module, err := buildStringValueSource(t, source, level)
		if err != nil {
			t.Fatalf("package %d: %v", level, err)
		}
		if err := Verify(module); err != nil {
			t.Fatalf("package %d: %v", level, err)
		}
		text := Format(module)
		if !strings.Contains(text, "result.ok %") || strings.Contains(text, `call.direct "core::string.ToString()"`) || strings.Contains(text, "alloc") {
			t.Fatalf("package %d: ToString must be result.ok over the receiver:\n%s", level, text)
		}
	}
}
