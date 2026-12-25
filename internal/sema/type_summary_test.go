package sema

import (
	"sec/internal/lexer"
	"sec/internal/parser"
	"strings"
	"testing"
)

// The ToString text of a type without its own is its full source name with the
// module of every user type.
// Rules: rules/compiler/compiler_known_members.md — §§ 52.1(3), 59(6), 61A.
func TestTypeSummaryNamesTheWholeType(t *testing.T) {
	const source = `module main
type Point struct { X: int }
type Box[T] struct { Item: T }
fn F(a: Point, b: Box[Point], c: Point[3], d: byte[4], e: Option[Point], f: Box[int], g: int) void { return }
`
	result := parser.New(lexer.New(source)).Parse()
	analyzer := NewAnalyzer()
	for _, err := range analyzer.Analyze(result.Program) {
		if !strings.Contains(err.Message, "is never used") {
			t.Fatal(err)
		}
	}
	function := analyzer.Functions()["F"][0]
	want := []string{"main.Point", "main.Box[main.Point]", "main.Point[3]", "byte[4]", "Option[main.Point]", "main.Box[int]", "int"}
	if len(function.Parameters) != len(want) {
		t.Fatalf("parameters %d", len(function.Parameters))
	}
	for index, parameter := range function.Parameters {
		if got := TypeSummary(parameter.Type); got != want[index] {
			t.Errorf("parameter %d: %q, want %q", index, got, want[index])
		}
	}
}

// Only the number of an open bit enum allocates; self.ToString() inside an
// implementation is a call on the value.
// Rules: rules/compiler/compiler_known_members.md — § 61A(3)-(5).
func TestTypeToStringAllocatesOnlyOpenEnumNumbers(t *testing.T) {
	const prelude = "type Point struct { X: int }\ntype Color enum { Red, Blue }\nenum Flags bit[4] { None = 0, One = 1 }\n"
	checkConformance(t, prelude, []conformanceCase{
		{"struct", "@noAlloc\nfn F(v: Point) Result[string, StringError] { return v.ToString() }\n", ""},
		{"closed enum", "@noAlloc\nfn F(v: Color) Result[string, StringError] { return v.ToString() }\n", ""},
		{"open enum", "@noAlloc\nfn F(v: Flags) Result[string, StringError] { return v.ToString() }\n", "@noAlloc"},
		{"self", "impl Point { @noAlloc fn Name() Result[string, StringError] { return self.ToString() } }\n", ""},
	})
}
