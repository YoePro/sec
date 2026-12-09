package sema

import (
	"math/big"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

func TestDefaultValueOfPrimitiveAndConstrainedTypes(t *testing.T) {
	positive := Type{Name: "PositiveEven", Kind: IntType, Named: true, MinInteger: intBound(-2147483648), MaxInteger: intBound(2147483647), Contracts: []Contract{
		RangeContract{Min: intBound(1), Max: intBound(100)}, MarkerContract{Name: "even"},
	}}
	resolved := DefaultValueOf(positive)
	if resolved.Kind != RangeDefault || resolved.Value.Integer == nil || resolved.Value.Integer.Int64() != 2 {
		t.Fatalf("positive even default = %#v, want 2", resolved)
	}
	huge := Type{Name: "Huge", Kind: IntType, Named: true, MinInteger: intBound(-9_000_000), MaxInteger: intBound(9_000_000), Contracts: []Contract{RangeContract{Min: intBound(2_000_000), Max: intBound(3_000_000)}}}
	resolved = DefaultValueOf(huge)
	if resolved.Value.Integer == nil || resolved.Value.Integer.Int64() != 2_000_000 {
		t.Fatalf("large range default = %#v", resolved)
	}
	ambiguous := Type{Name: "NonZeroOdd", Kind: IntType, Named: true, MinInteger: intBound(-9), MaxInteger: intBound(9), Contracts: []Contract{MarkerContract{Name: "odd"}}}
	if resolved := DefaultValueOf(ambiguous); resolved.Kind != NoDefault {
		t.Fatalf("ambiguous default = %#v", resolved)
	}

	user := Type{Name: "User", Kind: StringType, Named: true, Contracts: []Contract{MembershipContract{Values: []DefaultConstant{
		{Kind: StringType, Lexeme: `"Admin"`, String: "Admin"},
		{Kind: StringType, Lexeme: `"User"`, String: "User"},
	}}}}
	resolved = DefaultValueOf(user)
	if resolved.Kind != MembershipDefault || resolved.Value.String != "Admin" {
		t.Fatalf("membership default = %#v, want Admin", resolved)
	}
	required := Type{Name: "RequiredBool", Kind: BoolType, Named: true, Contracts: []Contract{MembershipContract{Values: []DefaultConstant{{Kind: BoolType, Lexeme: "true", Bool: true}}}}}
	if resolved := DefaultValueOf(required); resolved.Kind != MembershipDefault || !resolved.Value.Bool {
		t.Fatalf("bool membership default = %#v", resolved)
	}
	point := Type{Name: "Point", Kind: StructType, Named: true, Fields: []StructField{{Name: "x", Type: Type{Name: "int", Kind: IntType}}, {Name: "label", Type: Type{Name: "string", Kind: StringType}}}}
	if resolved := DefaultValueOf(point); resolved.Kind != StructDefault || len(resolved.Fields) != 2 {
		t.Fatalf("struct default = %#v", resolved)
	}
	array := NewFixedArrayType(Type{Name: "int", Kind: IntType}, big.NewInt(3))
	if resolved := DefaultValueOf(array); resolved.Kind != ArrayDefault || len(resolved.Elements) != 3 {
		t.Fatalf("array default = %#v", resolved)
	}
	largeArray := NewFixedArrayType(Type{Name: "int", Kind: IntType}, big.NewInt(2048))
	if display, kind, ok := DefaultValuePreview(largeArray, 8); !ok || kind != ArrayDefault || display != "[0, ...]" {
		t.Fatalf("large array default preview = %q, %q, %v; want [0, ...], array, true", display, kind, ok)
	}
	if display, kind, ok := DefaultValuePreview(array, 8); !ok || kind != ArrayDefault || display != "[0, 0, 0]" {
		t.Fatalf("small array default preview = %q, %q, %v", display, kind, ok)
	}
	emptyRefs := NewFixedArrayType(Type{Name: "ref int", Kind: ReferenceType}, big.NewInt(0))
	if resolved := DefaultValueOf(emptyRefs); resolved.Kind != ArrayDefault || len(resolved.Elements) != 0 {
		t.Fatalf("zero-length array default = %#v", resolved)
	}
	dynamic := NewDynamicArrayType(Type{Name: "int", Kind: IntType})
	if resolved := DefaultValueOf(dynamic); resolved.Kind != EmptyDynamicArrayDefault || len(resolved.Elements) != 0 {
		t.Fatalf("dynamic array default = %#v", resolved)
	}
	if display, kind, ok := DefaultValuePreview(dynamic, 8); !ok || kind != EmptyDynamicArrayDefault || display != "[]" {
		t.Fatalf("dynamic array default preview = %q, %q, %v", display, kind, ok)
	}
	combinedMultiples := Type{Name: "CombinedMultiples", Kind: IntType, Named: true, MinInteger: intBound(-100), MaxInteger: intBound(100), Contracts: []Contract{
		RangeContract{Min: intBound(1), Max: intBound(100)},
		MultipleOfContract{Value: intBound(4)},
		MultipleOfContract{Value: intBound(6)},
	}}
	if resolved := DefaultValueOf(combinedMultiples); resolved.Kind != RangeDefault || resolved.Value.Integer == nil || resolved.Value.Integer.Int64() != 12 {
		t.Fatalf("combined multipleOf default = %#v, want 12", resolved)
	}
	positiveAmount := Type{Name: "PositiveAmount", Kind: DecimalType, Named: true, Contracts: []Contract{RangeContract{
		ExactMin:  exactRat("0.01"),
		ExactMax:  exactRat("1000000.00"),
		MinLexeme: "0.01",
		MaxLexeme: "1000000.00",
	}}}
	if resolved := DefaultValueOf(positiveAmount); resolved.Kind != RangeDefault || resolved.Value.Lexeme != "0.01" {
		t.Fatalf("decimal range default = %#v, want 0.01", resolved)
	}
}

// TestPackage14CompactFixedArrayDefaultMatrix covers the Sema-owned section-93
// default facts without allocating or materializing one record per large array
// element.
func TestPackage14CompactFixedArrayDefaultMatrix(t *testing.T) {
	int32Type := Type{Name: "int32", Kind: IntType}
	int128Type := Type{Name: "int128", Kind: IntType}
	pairType := Type{Name: "Pair", Module: "main", Kind: StructType, Named: true, Fields: []StructField{
		{Name: "left", Type: int32Type},
		{Name: "right", Type: int128Type},
	}}
	innerArray := NewFixedArrayType(int32Type, big.NewInt(2))
	nonDefaultable := Type{Name: "ref mut int", Kind: ReferenceType, ReferenceMutable: true, Element: &int32Type}

	tests := []struct {
		name          string
		typ           Type
		wantKind      DefaultKind
		wantLength    string
		wantElement   DefaultKind
		wantLegacyLen int
	}{
		{"int32", NewFixedArrayType(int32Type, big.NewInt(4)), ArrayDefault, "4", PrimitiveDefault, 4},
		{"int128", NewFixedArrayType(int128Type, big.NewInt(3)), ArrayDefault, "3", PrimitiveDefault, 3},
		{"struct", NewFixedArrayType(pairType, big.NewInt(2)), ArrayDefault, "2", StructDefault, 2},
		{"nested-array", NewFixedArrayType(innerArray, big.NewInt(3)), ArrayDefault, "3", ArrayDefault, 3},
		{"zero-non-defaultable", NewFixedArrayType(nonDefaultable, big.NewInt(0)), ArrayDefault, "0", NoDefault, 0},
		{"nonzero-non-defaultable", NewFixedArrayType(nonDefaultable, big.NewInt(1)), NoDefault, "", NoDefault, 0},
		{"huge-compact", NewFixedArrayType(int32Type, mustArrayLength(t, "100000000000000000000")), ArrayDefault, "100000000000000000000", PrimitiveDefault, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resolved := DefaultValueOf(test.typ)
			if resolved.Kind != test.wantKind || resolved.ArrayLengthDecimal != test.wantLength || len(resolved.Elements) != test.wantLegacyLen {
				t.Fatalf("default = %#v", resolved)
			}
			if test.wantElement == NoDefault {
				if resolved.ArrayElementDefault != nil {
					t.Fatalf("unexpected element default: %#v", resolved.ArrayElementDefault)
				}
			} else if resolved.ArrayElementDefault == nil || resolved.ArrayElementDefault.Kind != test.wantElement {
				t.Fatalf("element default = %#v, want %q", resolved.ArrayElementDefault, test.wantElement)
			}
		})
	}
}

func TestAnalyzerMaterializesDefaultsWithoutRuntime(t *testing.T) {
	input := `module main

type Port int range 1..65535 default 8080

type PositiveAmount decimal range 0.01..1000000.00

type Position struct {
    line: int,
    enabled: bool,
    name: string,
    port: Port,
}

fn Test() Position {
    let mut count: int
    let mut amount: PositiveAmount
    let mut values: int[]
    discard amount
    discard values
    return Position { line: count }
}
`
	l := lexer.New(input)
	p := parser.New(l)
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	a := NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatalf("sema errors: %v", errors)
	}

	port := a.Types()["Port"]
	if port.ExplicitDefault == nil || port.ExplicitDefault.Integer.Int64() != 8080 {
		t.Fatalf("Port default = %#v", port.ExplicitDefault)
	}
	amount := a.Types()["PositiveAmount"]
	if display, kind, ok := DefaultValueDisplay(amount); !ok || kind != RangeDefault || display != "0.01" {
		t.Fatalf("PositiveAmount default = %q, %q, %v", display, kind, ok)
	}
	fn := program.Statements[4].(*ast.FunctionDeclaration)
	let := fn.Body.Statements[0].(*ast.LetStatement)
	if let.Value == nil || let.Value.String() != "0" {
		t.Fatalf("mutable int default = %v", let.Value)
	}
	amountLet := fn.Body.Statements[1].(*ast.LetStatement)
	if amountLet.Value == nil || amountLet.Value.String() != "0.01" {
		t.Fatalf("mutable decimal default = %v", amountLet.Value)
	}
	dynamicLet := fn.Body.Statements[2].(*ast.LetStatement)
	if dynamicLet.Value == nil || dynamicLet.Value.String() != "[]" || !dynamicLet.SynthesizedDefault {
		t.Fatalf("mutable dynamic array default = %v", dynamicLet.Value)
	}
	ret := fn.Body.Statements[5].(*ast.ReturnStatement)
	literal := ret.Value.(*ast.StructLiteral)
	if len(literal.Fields) != 4 {
		t.Fatalf("materialized fields = %d, want 4", len(literal.Fields))
	}
}

func TestInvalidExplicitDefaultIsRejected(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main

type Port int range 1..65535 default 0
`)
	assertSemaErrors(t, errors, []string{"default value 0 is invalid for Port at 3:38, contract declaration at 3:15"})
	if errors[0].ID != diagnostics.DefaultViolatesContract || errors[0].Help != "Port requires range 1..65535; choose a value satisfying every type contract" {
		t.Fatalf("wrong diagnostic: %q help %q", errors[0].ID, errors[0].Help)
	}
}

func TestExplicitDefaultMustBelongToMembership(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main

type User string in ["Admin", "User"] default "Guest"
`)
	if len(errors) != 1 || errors[0].ID != diagnostics.DefaultViolatesContract || !strings.HasPrefix(errors[0].Help, `User requires in ["Admin", "User"]`) {
		t.Fatalf("errors = %v, want one contract-violating explicit default", errors)
	}
}

func TestEveryMembershipValueMustSatisfyOtherContracts(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main

type InvalidEven int in [1, 2, 3] even
`)
	if len(errors) != 2 {
		t.Fatalf("errors = %v, want two invalid membership values", errors)
	}
	for _, diagnostic := range errors {
		if diagnostic.ID != diagnostics.InvalidMembershipValue {
			t.Fatalf("wrong diagnostic ID: %q", diagnostic.ID)
		}
	}

	analyzer, validErrors := analyzeSourceWithAnalyzer(t, `module main

type SmallEven int in [2, 4, 6] even
type NonEmptyName string in ["Admin", "User"] notEmpty
`)
	if len(validErrors) != 0 {
		t.Fatalf("valid membership contracts produced errors: %v", validErrors)
	}
	if value, _, ok := DefaultValueDisplay(analyzer.Types()["SmallEven"]); !ok || value != "2" {
		t.Fatalf("SmallEven default = %q, %v", value, ok)
	}
	if value, _, ok := DefaultValueDisplay(analyzer.Types()["NonEmptyName"]); !ok || value != `"Admin"` {
		t.Fatalf("NonEmptyName default = %q, %v", value, ok)
	}
}

func TestExplicitDefaultAcceptsIntegerConstantExpression(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzer(t, `module main

type Port int range 1..65535 default 8000 + 80
`)
	if len(errors) != 0 {
		t.Fatalf("constant default produced errors: %v", errors)
	}
	if value, kind, ok := DefaultValueDisplay(analyzer.Types()["Port"]); !ok || kind != ExplicitTypeDefault || value != "8080" {
		t.Fatalf("Port default = %q, %q, %v", value, kind, ok)
	}
}

func TestInvalidExplicitDecimalDefaultIsRejected(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main

type PositiveAmount decimal range 0.01..100.00 default 0.00
`)
	if len(errors) != 1 || errors[0].ID != diagnostics.DefaultViolatesContract || !strings.HasPrefix(errors[0].Help, "PositiveAmount requires range 0.01..100.00") {
		t.Fatalf("errors = %v help %q, want one contract-violating explicit default", errors, errors[0].Help)
	}
}

func TestNonDefaultableDeclarationsAndFieldsAreRejected(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main

type Holder struct {
    value: ref int,
}

fn Invalid(source: ref int) Holder {
    let mut view: ref int
    return Holder {}
}
`)
	if len(errors) != 2 {
		t.Fatalf("errors = %v, want 2", errors)
	}
	if errors[0].ID != diagnostics.NoDefaultValue || errors[1].ID != diagnostics.MissingNonDefaultableField {
		t.Fatalf("wrong default diagnostic IDs: %v", errors)
	}
}

func TestEnumDefaultUsesDeclaredMemberIdentity(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzer(t, `module main

enum Status int {
	UNKNOWN = 10,
	ACTIVE = 20,
}

enum ConnectionState int {
	CONNECTING = 10,
	CONNECTED,
	DISCONNECTED default = 30,
}

fn Defaults() void {
	let mut status: Status
	discard status
	let mut connection: ConnectionState
	discard connection
}
`)
	if len(errors) != 0 {
		t.Fatalf("enum defaults produced errors: %v", errors)
	}
	if value, kind, ok := DefaultValueDisplay(analyzer.Types()["Status"]); !ok || kind != EnumDefault || value != "Status.UNKNOWN" {
		t.Fatalf("Status default = %q, %q, %v", value, kind, ok)
	}
	if value, kind, ok := DefaultValueDisplay(analyzer.Types()["ConnectionState"]); !ok || kind != EnumDefault || value != "ConnectionState.DISCONNECTED" {
		t.Fatalf("ConnectionState default = %q, %q, %v", value, kind, ok)
	}
}

func TestEnumRejectsMultipleDefaultMembers(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main

enum Invalid {
	FIRST default,
	SECOND default,
}
`)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "may only mark one member default") {
		t.Fatalf("errors = %v, want duplicate enum default diagnostic", errors)
	}
}

func intBound(value int64) *big.Int { return big.NewInt(value) }

func exactRat(value string) *big.Rat {
	exact, ok := new(big.Rat).SetString(value)
	if !ok {
		panic("invalid test rational: " + value)
	}
	return exact
}

// Owning dynamic-array fields default to an empty array whether the field is
// omitted (materialized default), nested in an omitted struct field, or
// written as an explicit empty literal; the contextual type is recorded so
// provenance analysis never re-infers a context-free empty literal.
//
// Rules:
//   - rules/types/default_values.md — collection and aggregate defaults
//   - rules/declarations/struct.md — §7 "Struct defaults"
func TestOmittedDynamicArrayFieldsUseTypedEmptyDefaults(t *testing.T) {
	for _, construction := range []string{
		"let s := Holder {}",
		"let s := Holder { items: [] }",
		"let s := Outer {}",
		"let s := Outer { holder: Holder {} }",
		"let mut s := Holder {}\n    s = Holder {}",
	} {
		errors := analyzeSourceRaw(t, `module main
type Holder struct {
    items: int[],
    names: list[string],
}
type Outer struct {
    holder: Holder,
    count: int,
}
fn Use() void {
    `+construction+`
    discard s
}
`)
		if len(errors) != 0 {
			t.Fatalf("%q errors = %v, want none", construction, errors)
		}
	}
}
