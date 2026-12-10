package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// analyzeLayoutModifiers analyzes source for linux/amd64 so natural
// alignments come from a resolved target plan, never host widths.
func analyzeLayoutModifiers(t *testing.T, source string) (*Analyzer, []Error) {
	t.Helper()
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	result := parser.New(lexer.NewWithFile(source, "layout.sec")).Parse()
	if result.HasErrors {
		t.Fatalf("parse: %+v", result.Diagnostics)
	}
	a := NewAnalyzerWithScalarPlan(plan)
	return a, a.Analyze(result.Program)
}

func layoutDiagnostics(errs []Error, id string) []string {
	var messages []string
	for _, err := range errs {
		if err.ID == id {
			messages = append(messages, err.Message)
		}
	}
	return messages
}

// Rules:
//   - rules/declarations/struct.md — § 15A(1)-(5)
//   - rules/compiler/compile_time_evaluation.md — § 4(6)
func TestStructLayoutModifiersRecordValidatedFacts(t *testing.T) {
	a, errs := analyzeLayoutModifiers(t, `module main

let wide := 4

type Message struct pack(1) minAlign(2 * wide) {
    kind: byte,
    value: uint32 minAlign(4) `+"`json:\"value\"`"+`,
    checksum: uint16 byteOffset(16),
}
`)
	if len(errs) != 0 {
		t.Fatalf("valid layout modifiers rejected: %+v", errs)
	}
	facts, ok := a.StructLayoutModifiersOf(a.types["Message"])
	if !ok || facts.Pack == nil || facts.Pack.Int64() != 1 || facts.MinAlign == nil || facts.MinAlign.Int64() != 8 {
		t.Fatalf("type facts = %+v", facts)
	}
	if value := facts.Fields["value"]; value.MinAlign == nil || value.MinAlign.Int64() != 4 {
		t.Fatalf("value facts = %+v", value)
	}
	if checksum := facts.Fields["checksum"]; checksum.ByteOffset == nil || checksum.ByteOffset.Int64() != 16 {
		t.Fatalf("checksum facts = %+v", checksum)
	}
}

// Rules:
//   - rules/declarations/struct.md — § 15A(2), (3), (5)
func TestStructLayoutModifierArgumentsAreValidated(t *testing.T) {
	_, errs := analyzeLayoutModifiers(t, `module main

fn runtime() int32 {
    return 4
}

type A struct pack(3) {
    a: byte,
}

type B struct minAlign(0) {
    a: byte minAlign(-4),
}

type C struct pack(runtime()) {
    a: byte byteOffset(-1),
}

type D struct pack() {
    a: byte,
}
`)
	got := strings.Join(layoutDiagnostics(errs, diagnostics.StructLayoutModifierInvalidArgument), "\n")
	for _, want := range []string{
		"pack(3) is not a positive power of two",
		"minAlign(0) is not a positive power of two",
		"minAlign(-4) is not a positive power of two",
		"is not a compile-time integer",
		"byteOffset(-1) is negative",
		"layout modifier pack requires an argument",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in S1301 diagnostics:\n%s", want, got)
		}
	}
}

// Rules:
//   - rules/foundations/grammar.md — § 19(1)
//   - rules/declarations/struct.md — § 15A(1)
func TestStructLayoutModifierPlacementIsValidated(t *testing.T) {
	_, errs := analyzeLayoutModifiers(t, `module main

type A struct byteOffset(4) align(8) pack(1) pack(2) {
    a: int32 pack(1),
    b: int32 minAlign(4) minAlign(8),
}
`)
	got := strings.Join(layoutDiagnostics(errs, diagnostics.StructLayoutModifierInvalidPlacement), "\n")
	for _, want := range []string{
		"layout modifier byteOffset is not allowed on a struct type",
		`unknown struct layout modifier "align" on a struct type`,
		"layout modifier pack is repeated on a struct type",
		"layout modifier pack is not allowed on a struct field",
		"layout modifier minAlign is repeated on a struct field",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in S1302 diagnostics:\n%s", want, got)
		}
	}
}

// Rules:
//   - rules/declarations/struct.md — § 15A(4)-(5)
//   - rules/memory/layout.md — § 29(5)
func TestStructLayoutModifierConflictsAreRejected(t *testing.T) {
	_, errs := analyzeLayoutModifiers(t, `module main

type Misaligned struct {
    a: byte,
    b: int32 minAlign(8) byteOffset(4),
}

type Unordered struct {
    a: int32 byteOffset(8),
    b: int32 byteOffset(4),
}

type Packed struct pack(1) {
    a: byte,
    b: int32 byteOffset(1),
}

type Natural struct {
    a: byte,
    b: int32 byteOffset(2),
}
`)
	got := strings.Join(layoutDiagnostics(errs, diagnostics.StructLayoutModifierConflict), "\n")
	for _, want := range []string{
		"byteOffset(4) of field b violates its required alignment of 8 bytes",
		"byteOffset(4) of field b overlaps or precedes earlier fields that extend to byte 12",
		"byteOffset(2) of field b violates its required alignment of 4 bytes",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in S1303 diagnostics:\n%s", want, got)
		}
	}
	if strings.Contains(got, "byteOffset(1)") {
		t.Errorf("pack(1) lowers the required alignment to 1:\n%s", got)
	}
}

// Rules:
//   - rules/declarations/struct.md — § 15A(7)
//   - rules/memory/layout.md — § 27(3)-(4)
func TestMisalignedPackedFieldReferenceIsRejected(t *testing.T) {
	_, errs := analyzeLayoutModifiers(t, `module main

type Inner struct {
    x: int32,
}

type Packed struct pack(1) {
    tag: byte,
    value: uint32,
    aligned: uint32 minAlign(4),
    small: byte,
    inner: Inner,
}

fn readValue(value: ref uint32) uint32 {
    return value
}

fn main() int32 {
    let mut p := Packed{tag: 1, value: 2, aligned: 3, small: 4, inner: Inner{x: 5}}
    let copied := p.value
    let fine := readValue(ref p.aligned)
    let tiny := ref p.small
    let bad := readValue(ref p.value)
    let nested := ref mut p.inner.x
    return 0
}
`)
	got := layoutDiagnostics(errs, diagnostics.MisalignedFieldReference)
	joined := strings.Join(got, "\n")
	if len(got) != 2 ||
		!strings.Contains(joined, "cannot borrow p.value: a packed struct guarantees only 1-byte alignment, uint32 requires 4") ||
		!strings.Contains(joined, "cannot borrow p.inner.x: a packed struct guarantees only 1-byte alignment, int32 requires 4") {
		t.Fatalf("S1304 diagnostics = %q (all: %+v)", got, errs)
	}
}
