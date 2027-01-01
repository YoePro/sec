package parser

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

func TestParseModuleImportAndTypeDeclarations(t *testing.T) {
	input := `
module main

import "std/fmt"

let i: int := 0
let mut u: uint
let s: string := ""
let mut b: bool
let mut n: decimal


type Percent int range 0..100
type Meter decimal<m>
type Speed decimal<m/s>
type Email string
`

	l := lexer.New(input)
	p := New(l)

	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 11 {
		t.Fatalf("wrong statement count. got=%d want=11", len(program.Statements))
	}

	moduleStmt, ok := program.Statements[0].(*ast.ModuleStatement)
	if !ok {
		t.Fatalf("statement 0 is not ModuleStatement. got=%T", program.Statements[0])
	}

	if moduleStmt.Path != "main" {
		t.Fatalf("wrong module path. got=%q want=%q", moduleStmt.Path, "main")
	}

	importStmt, ok := program.Statements[1].(*ast.ImportStatement)
	if !ok {
		t.Fatalf("statement 1 is not ImportStatement. got=%T", program.Statements[1])
	}

	if importStmt.Path != "std/fmt" {
		t.Fatalf("wrong import path. got=%q want=%q", importStmt.Path, "std/fmt")
	}

	assertLetDecl(t, program.Statements[2], "i", "int", false)
	assertLetDecl(t, program.Statements[3], "u", "uint", true)
	assertLetDecl(t, program.Statements[4], "s", "string", false)
	assertLetDecl(t, program.Statements[5], "b", "bool", true)
	assertLetDecl(t, program.Statements[6], "n", "decimal", true)

	assertTypeDecl(t, program.Statements[7], "Percent", "int", "", 0, 100)
	assertTypeDecl(t, program.Statements[8], "Meter", "decimal", "m", nil, nil)
	assertTypeDecl(t, program.Statements[9], "Speed", "decimal", "m/s", nil, nil)
	assertTypeDecl(t, program.Statements[10], "Email", "string", "", nil, nil)

}

func TestParseGroupedImportsWithAliases(t *testing.T) {
	input := `
module main

import (
    "fmt"
    "platform/linux/amd64"
    sys "platform/linux"
)
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 4 {
		t.Fatalf("wrong statement count. got=%d want=4", len(program.Statements))
	}
	wants := []struct {
		path  string
		alias string
	}{
		{path: "fmt"},
		{path: "platform/linux/amd64"},
		{path: "platform/linux", alias: "sys"},
	}
	for i, want := range wants {
		importStmt, ok := program.Statements[i+1].(*ast.ImportStatement)
		if !ok {
			t.Fatalf("statement %d is not ImportStatement. got=%T", i+1, program.Statements[i+1])
		}
		if importStmt.Path != want.path || importStmt.Alias != want.alias {
			t.Fatalf("wrong grouped import %d: %+v", i, importStmt)
		}
	}
}

func TestParseRejectsNonCanonicalImportPaths(t *testing.T) {
	for _, path := range []string{"../orders", "./orders", "/orders", `domain\\orders`, "domain//orders", "orders/"} {
		t.Run(path, func(t *testing.T) {
			p := New(lexer.New("module main\nimport \"" + path + "\"\n"))
			p.ParseProgram()
			if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], "invalid import path") {
				t.Fatalf("errors = %v, want one invalid import path diagnostic", p.Errors())
			}
		})
	}
}

func TestParseGenericTypeDeclarations(t *testing.T) {
	input := `
type Stack[T] struct {
	value: T,
}

type Pair[A, B] struct {
	first: A,
	second: B,
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	stack := program.Statements[0].(*ast.TypeDeclStatement)
	if stack.Name.Value != "Stack" || len(stack.GenericParameters) != 1 {
		t.Fatalf("wrong Stack generics: %+v", stack.GenericParameters)
	}
	if stack.GenericParameters[0].Name.Value != "T" {
		t.Fatalf("wrong Stack parameter: %+v", stack.GenericParameters[0])
	}
	if stack.StructType.Fields[0].Type.Name != "T" {
		t.Fatalf("wrong Stack field type: %+v", stack.StructType.Fields[0].Type)
	}

	pair := program.Statements[1].(*ast.TypeDeclStatement)
	if pair.Name.Value != "Pair" || len(pair.GenericParameters) != 2 {
		t.Fatalf("wrong Pair generics: %+v", pair.GenericParameters)
	}
	if pair.GenericParameters[0].Name.Value != "A" || pair.GenericParameters[1].Name.Value != "B" {
		t.Fatalf("wrong Pair parameters: %+v", pair.GenericParameters)
	}
}

func TestParseGenericEnumDeclarations(t *testing.T) {
	input := `
enum SortOrder[T] {
	Ascending,
	Descending,
}

type Direction[T] enum {
	Forward,
	Reverse,
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 2 {
		t.Fatalf("wrong statement count. got=%d want=2", len(program.Statements))
	}
	for index, name := range []string{"SortOrder", "Direction"} {
		declaration, ok := program.Statements[index].(*ast.EnumDeclaration)
		if !ok {
			t.Fatalf("statement %d is not EnumDeclaration. got=%T", index, program.Statements[index])
		}
		if declaration.Name.Value != name || len(declaration.GenericParameters) != 1 || declaration.GenericParameters[0].Name.Value != "T" {
			t.Fatalf("wrong generic enum declaration: %+v", declaration)
		}
	}
}

func TestParseConcreteGenericEnumMember(t *testing.T) {
	input := `fn Test() void { let order := SortOrder[User].Ascending }`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	member := fn.Body.Statements[0].(*ast.LetStatement).Value.(*ast.MemberExpression)
	if member.String() != "SortOrder[User].Ascending" || len(member.OwnerGenericArguments) != 1 || member.OwnerGenericArguments[0].Name != "User" {
		t.Fatalf("wrong concrete generic enum member: %+v string=%s", member, member.String())
	}
}

func TestParseUnitDeclarations(t *testing.T) {
	input := `
unit Hertz decimal<Hz>
unit Packet uint other
unit Metre decimal physical
unit Count
unit Euro currency
unit Horsepower float physical
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 6 {
		t.Fatalf("wrong statement count. got=%d want=6", len(program.Statements))
	}

	hertz, ok := program.Statements[0].(*ast.UnitDeclStatement)
	if !ok {
		t.Fatalf("statement 0 is not UnitDeclStatement. got=%T", program.Statements[0])
	}
	if hertz.Name.Value != "Hertz" || hertz.BaseType.Name != "decimal" || hertz.BaseType.Unit != "Hz" {
		t.Fatalf("wrong Hertz unit declaration: %+v", hertz)
	}

	packet, ok := program.Statements[1].(*ast.UnitDeclStatement)
	if !ok {
		t.Fatalf("statement 1 is not UnitDeclStatement. got=%T", program.Statements[1])
	}
	if packet.Name.Value != "Packet" || packet.BaseType.Name != "uint" || packet.BaseType.Unit != "" || packet.Category != "other" {
		t.Fatalf("wrong Packet unit declaration: %+v", packet)
	}

	metre, ok := program.Statements[2].(*ast.UnitDeclStatement)
	if !ok {
		t.Fatalf("statement 2 is not UnitDeclStatement. got=%T", program.Statements[2])
	}
	if metre.Name.Value != "Metre" || metre.BaseType.Name != "decimal" || metre.Category != "physical" {
		t.Fatalf("wrong Metre unit declaration: %+v", metre)
	}

	count, ok := program.Statements[3].(*ast.UnitDeclStatement)
	if !ok {
		t.Fatalf("statement 3 is not UnitDeclStatement. got=%T", program.Statements[3])
	}
	if count.Name.Value != "Count" || count.BaseType.Name != "decimal" || count.Category != "" {
		t.Fatalf("wrong Count unit declaration: %+v", count)
	}

	euro, ok := program.Statements[4].(*ast.UnitDeclStatement)
	if !ok {
		t.Fatalf("statement 4 is not UnitDeclStatement. got=%T", program.Statements[4])
	}
	if euro.Name.Value != "Euro" || euro.BaseType.Name != "decimal" || euro.Category != "currency" {
		t.Fatalf("wrong Euro unit declaration: %+v", euro)
	}

	horsepower, ok := program.Statements[5].(*ast.UnitDeclStatement)
	if !ok {
		t.Fatalf("statement 5 is not UnitDeclStatement. got=%T", program.Statements[5])
	}
	if horsepower.Name.Value != "Horsepower" || horsepower.BaseType.Name != "float" || horsepower.Category != "physical" {
		t.Fatalf("wrong Horsepower unit declaration: %+v", horsepower)
	}
}

func TestParseRevisionTwoUnitCategoriesAndMetadata(t *testing.T) {
	input := `
unit Octet uint information
unit Percent ratio

impl <Percent> {
	Kind: ratio
	Transform: logarithmic
	Offset: 0
	Origin: zero
	LogBase: 10
	LogFactor: 10
	Reference: 1
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	if len(program.Statements) != 3 {
		t.Fatalf("statement count=%d", len(program.Statements))
	}
	octet := program.Statements[0].(*ast.UnitDeclStatement)
	percent := program.Statements[1].(*ast.UnitDeclStatement)
	if octet.Category != "information" || percent.Category != "ratio" {
		t.Fatalf("categories: octet=%q percent=%q", octet.Category, percent.Category)
	}
	impl := program.Statements[2].(*ast.ImplStatement)
	if len(impl.Members) != 7 {
		t.Fatalf("metadata count=%d", len(impl.Members))
	}
}

func TestParseRegisterTypeDeclaration(t *testing.T) {
	input := `
type MotorProtocol register[8] {
	Speed: bit[4]<rpm>,
	Enabled: bit,
	_: bit[3],
}

@address(MotorEndpoint, alias)
let mut motorProtocol: MotorProtocol
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 2 {
		t.Fatalf("wrong statement count. got=%d want=2", len(program.Statements))
	}

	typeDecl := program.Statements[0].(*ast.TypeDeclStatement)
	if typeDecl.RegisterType == nil {
		t.Fatal("expected register type")
	}
	if typeDecl.RegisterType.Width != 8 {
		t.Fatalf("wrong register width. got=%d want=8", typeDecl.RegisterType.Width)
	}
	if len(typeDecl.RegisterType.Fields) != 3 {
		t.Fatalf("wrong register field count. got=%d want=3", len(typeDecl.RegisterType.Fields))
	}
	if reserved := typeDecl.RegisterType.Fields[2]; reserved.Name.Value != "_" || reserved.Width != 3 {
		t.Fatalf("wrong reserved field: %+v", reserved)
	}
	speed := typeDecl.RegisterType.Fields[0]
	if speed.Name.Value != "Speed" || speed.Width != 4 || speed.Unit != "rpm" {
		t.Fatalf("wrong Speed field: %+v", speed)
	}

	letStmt := program.Statements[1].(*ast.LetStatement)
	if letStmt.Address == nil || letStmt.Address.String() != "MotorEndpoint" || !letStmt.AddressAlias {
		t.Fatalf("wrong address: %#v", letStmt.Address)
	}
	if !letStmt.Mutable {
		t.Fatal("addressed let should be mutable")
	}
}

func TestParseRegisterLayoutModifiers(t *testing.T) {
	input := `
type Header register[16] msb-first big-endian {
	Version: bit[4],
	Payload: bit[12],
}

type Native register[8] lsb-first little-endian {
	Value: bit[8],
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	header := program.Statements[0].(*ast.TypeDeclStatement).RegisterType
	if header.AllocationOrder != "msb-first" || header.ByteOrder != "big-endian" {
		t.Fatalf("wrong Header layout modifiers: %+v", header)
	}
	native := program.Statements[1].(*ast.TypeDeclStatement).RegisterType
	if native.AllocationOrder != "lsb-first" || native.ByteOrder != "little-endian" {
		t.Fatalf("wrong Native layout modifiers: %+v", native)
	}
}

// rules/declarations/registers.md, section 3: width syntax preserves general
// compile-time expressions for Sema rather than reducing the grammar to a
// decimal literal special case.
func TestParseRegisterCompileTimeWidthExpressions(t *testing.T) {
	input := `
type Packet register[(2 + 2) * 4] {
	Header: bit[1 << 2],
	Payload: bit[WIDTH * 3],
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	if len(program.Statements) != 1 {
		t.Fatalf("statement count = %d, want 1", len(program.Statements))
	}
	declaration := program.Statements[0].(*ast.TypeDeclStatement)
	if declaration.RegisterType.WidthExpression == nil || declaration.RegisterType.Width != 0 {
		t.Fatalf("register width syntax = %#v, cached width %d", declaration.RegisterType.WidthExpression, declaration.RegisterType.Width)
	}
	fields := declaration.RegisterType.Fields
	if len(fields) != 2 || fields[0].WidthExpression == nil || fields[0].Width != 0 || fields[1].WidthExpression == nil {
		t.Fatalf("register field width syntax = %#v", fields)
	}
}

func TestParseRegisterFieldAccessModifiers(t *testing.T) {
	input := `
type Device register[11] msb-first little-endian {
	Control: bit read-write,
	Ready: bit read-only,
	Command: bit write-only,
	Pending: bit write-one-clear,
	Enable: bit write-one-set,
	Invert: bit write-one-toggle,
	Fault: bit write-zero-clear,
	Disable: bit write-zero-set,
	Restore: bit write-zero-toggle,
	Event: bit read-clear,
	Flag: bit read-set,
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	register := program.Statements[0].(*ast.TypeDeclStatement).RegisterType
	want := []ast.RegisterFieldAccess{
		ast.RegisterReadWrite,
		ast.RegisterReadOnly,
		ast.RegisterWriteOnly,
		ast.RegisterWriteOneClear,
		ast.RegisterWriteOneSet,
		ast.RegisterWriteOneToggle,
		ast.RegisterWriteZeroClear,
		ast.RegisterWriteZeroSet,
		ast.RegisterWriteZeroToggle,
		ast.RegisterReadClear,
		ast.RegisterReadSet,
	}
	for index, access := range want {
		if got := register.Fields[index].Access; got != access {
			t.Fatalf("field %s access = %q, want %q", register.Fields[index].Name.Value, got, access)
		}
	}
}

// TestParseRegisterRejectsLegacyClearOnRead enforces the canonical destructive
// read spelling while giving old source a focused migration diagnostic.
//
// Rules:
//   - rules/declarations/registers.md — § 11.4 "Specialized read semantics"
//   - rules/corrections/applied/hardware-register-access-cross-rulebook-correction-20260828.md — § 1.1 "Canonical destructive-read spelling"
func TestParseRegisterRejectsLegacyClearOnRead(t *testing.T) {
	p := New(lexer.New(`
type Device register[1] {
	Event: bit clear-on-read,
}
`))
	p.ParseProgram()
	if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], `modifier "clear-on-read" is obsolete; use "read-clear"`) {
		t.Fatalf("legacy clear-on-read errors = %v", p.Errors())
	}
}

func TestParseBitBackedEnumAndRegisterField(t *testing.T) {
	input := `
enum ClockSource bit[2] {
	Internal = 0b00,
	External = 0b01,
	Bypass = 0b10
}

type ClockConfig register[32] {
	Source: ClockSource // enum-backed field
	Enabled: bit        // one bit
	_: bit[29]          // reserved bits
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	enumDecl, ok := program.Statements[0].(*ast.EnumDeclaration)
	if !ok {
		t.Fatalf("statement 0 is not EnumDeclaration. got=%T", program.Statements[0])
	}
	if !enumDecl.BitUnderlying || enumDecl.UnderlyingBitWidth != 2 || enumDecl.UnderlyingType != nil {
		t.Fatalf("wrong bit enum underlying type: %+v", enumDecl)
	}

	typeDecl := program.Statements[1].(*ast.TypeDeclStatement)
	source := typeDecl.RegisterType.Fields[0]
	if source.Type == nil || source.Type.Name != "ClockSource" || source.Width != 0 {
		t.Fatalf("wrong enum-backed register field: %+v", source)
	}
	if typeDecl.RegisterType.Fields[1].Width != 1 || typeDecl.RegisterType.Fields[2].Width != 29 {
		t.Fatalf("wrong ordinary bit fields: %+v", typeDecl.RegisterType.Fields)
	}
}

// Legacy `Member: value` enum initializers are rejected with P2028 while the
// initializers are retained for recovery; formatting never rewrites them.
//
// Rules:
//   - rules/declarations/enums.md — explicit initializers use `=`
//   - rules/foundations/grammar.md — "Legacy, future, and recovery syntax"
func TestParseEnumColonInitializersAreRejectedLegacySyntax(t *testing.T) {
	input := `
enum ClockSource bit[2] {
	Internal: 0b00,
	External: 0b01,
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()

	enumDecl, ok := program.Statements[0].(*ast.EnumDeclaration)
	if !ok {
		t.Fatalf("statement 0 is not EnumDeclaration. got=%T", program.Statements[0])
	}
	if len(enumDecl.Values) != 2 || enumDecl.Values[0].Initializer == nil || enumDecl.Values[1].Initializer == nil {
		t.Fatalf("colon initializers should be parsed for formatter recovery: %+v", enumDecl.Values)
	}
	found := p.Diagnostics()
	if len(found) != 2 {
		t.Fatalf("diagnostics = %+v, want two P2028", found)
	}
	for index, member := range []string{"Internal", "External"} {
		if found[index].ID != diagnostics.ParserLegacyEnumColonInitializer || found[index].Primary.Line != index+3 ||
			!strings.Contains(found[index].Message, "write `"+member+" = ...`") {
			t.Fatalf("diagnostic %d = %+v", index, found[index])
		}
	}
	if len(p.Warnings()) != 0 {
		t.Fatalf("legacy enum colon still reported as warning: %v", p.Warnings())
	}
}

// Explicit enum initializer punctuation is retained for CST-driven formatter
// roles without conflating canonical equals with legacy colon recovery.
//
// Rules:
//   - rules/declarations/enums.md — "Enum members"
//   - rules/tooling/formatter.md — §15(4) enum assignment alignment
func TestParseEnumRetainsInitializerTokens(t *testing.T) {
	program := New(lexer.New("enum Status uint8 {\nReady = 1\nLegacy: 2\n}\n")).ParseProgram()
	declaration := program.Statements[0].(*ast.EnumDeclaration)
	if declaration.Values[0].InitializerToken.Type != lexer.ASSIGN || declaration.Values[1].InitializerToken.Type != lexer.COLON {
		t.Fatalf("initializer tokens = %+v, %+v", declaration.Values[0].InitializerToken, declaration.Values[1].InitializerToken)
	}
}

func TestParseSelfKeywordInDiscardStatement(t *testing.T) {
	input := `
fn Test() void {
	discard self
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	discard, ok := fn.Body.Statements[0].(*ast.DiscardStatement)
	if !ok {
		t.Fatalf("statement is not DiscardStatement. got=%T", fn.Body.Statements[0])
	}
	if discard.Name.Value != "self" {
		t.Fatalf("wrong discard name. got=%q want=%q", discard.Name.Value, "self")
	}
	if discard.Value == nil || discard.Value.String() != "self" {
		t.Fatalf("wrong discard value. got=%#v", discard.Value)
	}
}

// rules/errors/panic.md § 15.1 locks the two ordinary Sec 0.1 assertion forms.
func TestParseAssertStatements(t *testing.T) {
	input := `
fn Check(ready: bool, count: int) void {
	assert ready
	assert count > 0, "count must be positive"
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 2 {
		t.Fatalf("assert statement count = %d, want 2", len(fn.Body.Statements))
	}
	plain, ok := fn.Body.Statements[0].(*ast.AssertStatement)
	if !ok || plain.Condition == nil || plain.Condition.String() != "ready" || plain.Message != nil {
		t.Fatalf("plain assertion = %#v", fn.Body.Statements[0])
	}
	withMessage, ok := fn.Body.Statements[1].(*ast.AssertStatement)
	if !ok || withMessage.Condition == nil || withMessage.Condition.String() != "(count > 0)" {
		t.Fatalf("message assertion = %#v", fn.Body.Statements[1])
	}
	if withMessage.Message == nil || withMessage.Message.Value != "count must be positive" {
		t.Fatalf("assertion message = %#v", withMessage.Message)
	}
}

// rules/errors/panic.md § 15.1 requires a comma and a literal message, and
// deliberately excludes function-like assertion spelling.
func TestParseRejectsInvalidAssertSyntax(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{name: "missing comma", line: `assert ready "message"`, want: "assert message requires ',' before the string literal"},
		{name: "dynamic message", line: `assert ready, BuildMessage()`, want: "assert message must be a string literal"},
		{name: "function like", line: `assert(ready)`, want: "function-like assert(...) is not valid; write assert condition"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(lexer.New("fn Check(ready: bool) void {\n" + tt.line + "\n}\n"))
			p.ParseProgram()
			if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], tt.want) {
				t.Fatalf("parser errors = %v, want one containing %q", p.Errors(), tt.want)
			}
		})
	}
}

func TestParseGenericFunctionDeclaration(t *testing.T) {
	input := `
fn Identity[T](value: T) T {
	return value
}

fn Save[T: Serializable](value: T) Result[void, IOError] {
	return Ok()
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	identity := program.Statements[0].(*ast.FunctionDeclaration)
	if identity.Name.Value != "Identity" || len(identity.GenericParameters) != 1 {
		t.Fatalf("wrong Identity generics: %+v", identity.GenericParameters)
	}
	if identity.GenericParameters[0].Name.Value != "T" {
		t.Fatalf("wrong Identity parameter: %+v", identity.GenericParameters[0])
	}
	if identity.Parameters[0].Type.Name != "T" || identity.ReturnType.Name != "T" {
		t.Fatalf("generic type parameter not used in signature: params=%+v return=%+v", identity.Parameters, identity.ReturnType)
	}

	save := program.Statements[1].(*ast.FunctionDeclaration)
	if len(save.GenericParameters) != 1 {
		t.Fatalf("wrong Save generics: %+v", save.GenericParameters)
	}
	constraints := save.GenericParameters[0].Constraints
	if len(constraints) != 1 || constraints[0].Name != "Serializable" {
		t.Fatalf("wrong Save constraints: %+v", constraints)
	}
}

// Rules:
//   - rules/declarations/generics.md — §12 "Multiple constraints"
//   - rules/declarations/generics.md — §32 "Parser requirements"
func TestParseMultipleGenericConstraintsInSourceOrder(t *testing.T) {
	input := `
fn Process[T: Serializable & Comparable & Printable, U: Printable](value: T) U {
	return value
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.GenericParameters) != 2 {
		t.Fatalf("generic parameters = %+v", fn.GenericParameters)
	}
	want := []string{"Serializable", "Comparable", "Printable"}
	constraints := fn.GenericParameters[0].Constraints
	if len(constraints) != len(want) {
		t.Fatalf("T constraints = %+v", constraints)
	}
	for index, name := range want {
		if constraints[index].Name != name {
			t.Fatalf("T constraint %d = %q, want %q", index, constraints[index].Name, name)
		}
	}
	operators := fn.GenericParameters[0].ConstraintOperators
	if len(operators) != 2 || operators[0].Type != lexer.BIT_AND || operators[1].Type != lexer.BIT_AND {
		t.Fatalf("T constraint operators = %+v, want two concrete & tokens", operators)
	}
	if constraints := fn.GenericParameters[1].Constraints; len(constraints) != 1 || constraints[0].Name != "Printable" {
		t.Fatalf("U constraints = %+v", constraints)
	}
}

func TestParseExplicitGenericCallExpression(t *testing.T) {
	input := `
fn Test() void {
	let value := Identity[int](10)
	let other := pkg.Make[Box[string]]("hello")
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	first := fn.Body.Statements[0].(*ast.LetStatement)
	call, ok := first.Value.(*ast.CallExpression)
	if !ok {
		t.Fatalf("first value is not CallExpression. got=%T", first.Value)
	}
	if call.Function.Value != "Identity" || len(call.GenericArguments) != 1 || call.GenericArguments[0].Name != "int" {
		t.Fatalf("wrong explicit generic call: %+v", call)
	}

	second := fn.Body.Statements[1].(*ast.LetStatement)
	memberCall, ok := second.Value.(*ast.CallExpression)
	if !ok {
		t.Fatalf("second value is not CallExpression. got=%T", second.Value)
	}
	if memberCall.String() != `pkg.Make[Box]("hello")` {
		t.Fatalf("wrong member generic call string: %s", memberCall.String())
	}
	if len(memberCall.GenericArguments) != 1 || memberCall.GenericArguments[0].Name != "Box" || len(memberCall.GenericArguments[0].TypeArgs) != 1 {
		t.Fatalf("wrong member generic arguments: %+v", memberCall.GenericArguments)
	}
}

func TestParseTargetDirective(t *testing.T) {
	input := `#target(os: "linux", arch: "amd64")
module main
`

	l := lexer.New(input)
	p := New(l)

	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 2 {
		t.Fatalf("wrong statement count. got=%d want=2", len(program.Statements))
	}

	target, ok := program.Statements[0].(*ast.TargetDirective)
	if !ok {
		t.Fatalf("statement 0 is not TargetDirective. got=%T", program.Statements[0])
	}
	if target.OS != "linux" || target.Arch != "amd64" {
		t.Fatalf("wrong target. got=%s/%s", target.OS, target.Arch)
	}
}

func TestParseNoCopyNominalTypeAttributes(t *testing.T) {
	input := `@noCopy
// The comment remains attached to the declaration in source.
type SessionID struct {
    value: uint64,
}

@noCopy
enum State {
    Ready,
}

@noCopy
type Code int

@noCopy
type Flags register[8] {
    Enabled: bit,
    _: bit[7],
}

@noCopy
type Choice union {
    None,
    Some(int),
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 5 {
		t.Fatalf("wrong statement count. got=%d want=5", len(program.Statements))
	}
	for i, stmt := range program.Statements {
		var attributes []*ast.Attribute
		switch stmt := stmt.(type) {
		case *ast.TypeDeclStatement:
			attributes = stmt.Attributes
		case *ast.EnumDeclaration:
			attributes = stmt.Attributes
		default:
			t.Fatalf("statement %d cannot carry @noCopy. got=%T", i, stmt)
		}
		if len(attributes) != 1 || attributes[0].Name == nil || attributes[0].Name.Value != "noCopy" {
			t.Fatalf("statement %d has wrong attributes: %+v", i, attributes)
		}
	}
}

func TestParseNoPanicFunctionAndMethodAttributes(t *testing.T) {
	input := `
module main

@noPanic
fn Read(values: int[4]) int {
    return values[0]
}

type Reader struct {}

impl Reader {
    @noPanic
    fn Read(values: int[4]) int {
        return values[0]
    }
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn, ok := program.Statements[1].(*ast.FunctionDeclaration)
	if !ok || len(fn.Attributes) != 1 || fn.Attributes[0].Name.Value != "noPanic" {
		t.Fatalf("top-level function attributes = %#v", fn)
	}
	impl, ok := program.Statements[3].(*ast.ImplStatement)
	if !ok || len(impl.Members) != 1 {
		t.Fatalf("impl = %#v", program.Statements[3])
	}
	method, ok := impl.Members[0].(*ast.FunctionDeclaration)
	if !ok || len(method.Attributes) != 1 || method.Attributes[0].Name.Value != "noPanic" {
		t.Fatalf("method attributes = %#v", impl.Members[0])
	}
}

func TestParseUnionDefaultVariantMarkers(t *testing.T) {
	input := `type State union {
    Idle default
    Running
    Position {
        x: int,
        y: int,
    } default
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	declaration := program.Statements[0].(*ast.TypeDeclStatement)
	if len(declaration.UnionVariants) != 3 {
		t.Fatalf("union variant count = %d, want 3", len(declaration.UnionVariants))
	}
	if !declaration.UnionVariants[0].Default || declaration.UnionVariants[0].DefaultToken.Lexeme != "default" {
		t.Fatalf("payload-less default marker not retained: %+v", declaration.UnionVariants[0])
	}
	if declaration.UnionVariants[1].Default {
		t.Fatalf("unmarked variant became default: %+v", declaration.UnionVariants[1])
	}
	if !declaration.UnionVariants[2].Default {
		t.Fatalf("struct-like default marker not retained: %+v", declaration.UnionVariants[2])
	}
}

func TestParseNoCopyAttributeErrors(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "arguments",
			input: "@noCopy()\ntype ID int\n",
			want:  "@noCopy does not take arguments at 1:8",
		},
		{
			name:  "duplicate",
			input: "@noCopy\n@noCopy\ntype ID int\n",
			want:  "duplicate attribute @noCopy at 2:1; first declared at 1:1",
		},
		{
			name:  "wrong target",
			input: "@noCopy\nfn Work() void {}\n",
			want:  "@noCopy may only annotate a nominal type declaration at 2:1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(lexer.New(tt.input))
			p.ParseProgram()
			if len(p.Errors()) != 1 || p.Errors()[0] != tt.want {
				t.Fatalf("parser errors = %v, want %q", p.Errors(), tt.want)
			}
		})
	}
}

// TestUnknownAttributeUsesCanonicalDiagnostic verifies that an unregistered
// declaration attribute is not reinterpreted as a runtime @call and that the
// attached declaration remains available after recovery.
//
// Rules:
//   - rules/foundations/attributes.md — "Closed attribute set"
//   - rules/foundations/attributes.md — "Diagnostics", attribute.unknown
func TestUnknownAttributeUsesCanonicalDiagnostic(t *testing.T) {
	p := New(lexer.New(`
@audit(category: "finance")
fn PostInvoice() void {}
`))
	program := p.ParseProgram()
	foundDiagnostics := p.Diagnostics()
	if len(foundDiagnostics) != 1 || foundDiagnostics[0].ID != diagnostics.UnknownAttribute || foundDiagnostics[0].Message != "unknown attribute @audit at 2:1" {
		t.Fatalf("unknown attribute diagnostics = %+v", foundDiagnostics)
	}
	if len(program.Statements) != 2 {
		t.Fatalf("statement count = %d, want invalid attribute plus recovered function", len(program.Statements))
	}
	invalid, ok := program.Statements[0].(*ast.InvalidStatement)
	if !ok || invalid.Recovery == nil || invalid.Recovery.DiagnosticID != diagnostics.UnknownAttribute {
		t.Fatalf("unknown attribute statement = %#v", program.Statements[0])
	}
	if fn, ok := program.Statements[1].(*ast.FunctionDeclaration); !ok || fn.Name.Value != "PostInvoice" {
		t.Fatalf("recovered declaration = %#v", program.Statements[1])
	}
}

func TestUnknownAttributeDiagnosticDoesNotCaptureLocalRuntimeCall(t *testing.T) {
	p := New(lexer.New(`
fn Work() void {
	@runtime.Trace()
}
`))
	p.ParseProgram()
	checkParserErrors(t, p)
}

func TestUnknownAttributeDiagnosticDoesNotMislabelKnownPendingAttribute(t *testing.T) {
	p := New(lexer.New(`
@interrupt(Uart0)
fn Handle() void {}
`))
	p.ParseProgram()
	for _, diagnostic := range p.Diagnostics() {
		if diagnostic.ID == diagnostics.UnknownAttribute {
			t.Fatalf("known pending attribute was labeled unknown: %+v", diagnostic)
		}
	}
}

// TestUnattachedAttributeSetAtEOFUsesCanonicalDiagnostic verifies that a
// complete compiler-known attribute set cannot disappear at end of file and
// that unknown attributes retain their more specific diagnostic ownership.
//
// Rules:
//   - rules/foundations/attributes.md — "Comments and whitespace"
//   - rules/foundations/attributes.md — "Diagnostics", attribute.unattached
func TestUnattachedAttributeSetAtEOFUsesCanonicalDiagnostic(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantID    string
		wantError string
	}{
		{name: "single", input: "@noPanic\n", wantID: diagnostics.UnattachedAttribute, wantError: "attribute @noPanic is not attached to a statement at 1:2"},
		{name: "arguments and comment", input: "@target(os: \"linux\")\n// pending target\n", wantID: diagnostics.UnattachedAttribute, wantError: "attribute @target is not attached to a statement at 1:2"},
		{name: "mixed set", input: "@noAlloc\n@noBlock\n", wantID: diagnostics.UnattachedAttribute, wantError: "attribute @noAlloc is not attached to a statement at 1:2"},
		{name: "unknown remains unknown", input: "@audit\n", wantID: diagnostics.UnknownAttribute, wantError: "unknown attribute @audit at 1:1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(lexer.New(tt.input))
			program := p.ParseProgram()
			foundDiagnostics := p.Diagnostics()
			if len(foundDiagnostics) != 1 || foundDiagnostics[0].ID != tt.wantID || foundDiagnostics[0].Message != tt.wantError {
				t.Fatalf("diagnostics = %+v, want %s %q", foundDiagnostics, tt.wantID, tt.wantError)
			}
			if len(program.Statements) != 1 {
				t.Fatalf("statement count = %d, want one retained invalid attribute node", len(program.Statements))
			}
			invalid, ok := program.Statements[0].(*ast.InvalidStatement)
			if !ok || invalid.Recovery == nil || invalid.Recovery.DiagnosticID != tt.wantID {
				t.Fatalf("invalid attribute statement = %#v", program.Statements[0])
			}
		})
	}
}

func TestTargetDirectiveMustBeFirst(t *testing.T) {
	input := `module main
#target(os: "linux", arch: "amd64")
`

	l := lexer.New(input)
	p := New(l)

	p.ParseProgram()

	expected := `#target directive must appear before any code or declarations at 2:1`
	if len(p.Errors()) != 1 || p.Errors()[0] != expected {
		t.Fatalf("wrong errors. got=%v want=%q", p.Errors(), expected)
	}
}

func TestParseModuleRequiresName(t *testing.T) {
	l := lexer.New("module")
	p := New(l)

	p.ParseProgram()

	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
	}

	expected := "module declaration missing name at 1:1"
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}
}

func TestParseRejectsDottedModuleName(t *testing.T) {
	p := New(lexer.New("module domain.orders\n"))
	p.ParseProgram()
	if len(p.Errors()) != 1 {
		t.Fatalf("errors = %v, want one dotted module diagnostic", p.Errors())
	}
	want := `module declaration must contain one identifier, got "domain.orders" at 1:8`
	if p.Errors()[0] != want {
		t.Fatalf("error = %q, want %q", p.Errors()[0], want)
	}
}

func TestParseModuleNameAllowsSnakeCamelAndPlainText(t *testing.T) {
	// One source file declares exactly one module (grammar.md "Source file"),
	// so each spelling is its own source.
	for _, want := range []string{"plain", "snake_case", "camelCase", "raspberry_Matter", "i2c_sensor_driver"} {
		p := New(lexer.New("module " + want + "\n"))
		program := p.ParseProgram()
		checkParserErrors(t, p)
		if len(program.Statements) != 1 {
			t.Fatalf("%s: wrong statement count. got=%d want=1", want, len(program.Statements))
		}
		stmt, ok := program.Statements[0].(*ast.ModuleStatement)
		if !ok || stmt.Path != want {
			t.Fatalf("%s: statement = %#v", want, program.Statements[0])
		}
	}
}

func assertTypeDecl(
	t *testing.T,
	stmt ast.Statement,
	name string,
	baseType string,
	unit string,
	min any,
	max any,
) {
	t.Helper()

	typeDecl, ok := stmt.(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement is not TypeDeclStatement. got=%T", stmt)
	}

	if typeDecl.Name.Value != name {
		t.Fatalf("wrong type name. got=%q want=%q", typeDecl.Name.Value, name)
	}

	if typeDecl.BaseType.Name != baseType {
		t.Fatalf("wrong base type. got=%q want=%q", typeDecl.BaseType.Name, baseType)
	}

	if typeDecl.BaseType.Unit != unit {
		t.Fatalf("wrong unit. got=%q want=%q", typeDecl.BaseType.Unit, unit)
	}

	if min == nil && max == nil {
		if typeDecl.Contract != nil {
			t.Fatalf("expected no contract, got=%T", typeDecl.Contract)
		}
		return
	}

	rangeContract, ok := typeDecl.Contract.(*ast.RangeContract)
	if !ok {
		t.Fatalf("expected RangeContract, got=%T", typeDecl.Contract)
	}

	assertLiteralValue(t, rangeContract.Min, min)
	assertLiteralValue(t, rangeContract.Max, max)
}

func TestStructuralUnitExpressionRetainsASTAndSourceOrder(t *testing.T) {
	input := `type Flux decimal<(kg*m)/(s^2*A)>`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	decl := program.Statements[0].(*ast.TypeDeclStatement)
	unit := decl.BaseType.UnitExpression
	if unit == nil || unit.Kind != ast.UnitExpressionDivide || unit.Source != "(kg*m)/(s^2*A)" {
		t.Fatalf("wrong structural unit root: %+v", unit)
	}
	if unit.Left == nil || unit.Left.Kind != ast.UnitExpressionGroup || unit.Right == nil || unit.Right.Kind != ast.UnitExpressionGroup {
		t.Fatalf("grouping was not retained: %+v", unit)
	}
	if got := unit.String(); got != "(kg*m)/(s^2*A)" {
		t.Fatalf("unit AST string = %q", got)
	}
}

func assertLetDecl(t *testing.T, stmt ast.Statement, name string, typeName string, mutable bool) {
	t.Helper()

	letStmt, ok := stmt.(*ast.LetStatement)
	if !ok {
		t.Fatalf("statement is not LetStatement. got=%T", stmt)
	}

	if letStmt.Name.Value != name {
		t.Fatalf("wrong let name. got=%q want=%q", letStmt.Name.Value, name)
	}

	if typeName == "" {
		if letStmt.Type != nil {
			t.Fatalf("expected no let type, got=%T", letStmt.Type)
		}
	} else {
		if letStmt.Type == nil {
			t.Fatalf("expected let type %q, got nil", typeName)
		}

		if letStmt.Type.Name != typeName {
			t.Fatalf("wrong let type. got=%q want=%q", letStmt.Type.Name, typeName)
		}
	}

	if letStmt.Mutable != mutable {
		t.Fatalf("wrong mutability. got=%v want=%v", letStmt.Mutable, mutable)
	}
}

func assertLiteralValue(t *testing.T, expr ast.Expression, expected any) {
	t.Helper()

	switch expectedValue := expected.(type) {
	case int:
		lit, ok := expr.(*ast.IntegerLiteral)
		if !ok {
			t.Fatalf("expected IntegerLiteral, got=%T", expr)
		}

		if lit.Value != int64(expectedValue) {
			t.Fatalf("wrong integer value. got=%d want=%d", lit.Value, expectedValue)
		}

	default:
		t.Fatalf("unsupported expected literal type %T", expected)
	}
}

// expectSingleParserDiagnostic asserts that parsing produced exactly one
// structured diagnostic with the given ID and message fragment.
func expectSingleParserDiagnostic(t *testing.T, p *Parser, id string, fragment string) {
	t.Helper()
	found := p.Diagnostics()
	if len(found) != 1 || found[0].ID != id || !strings.Contains(found[0].Message, fragment) {
		t.Fatalf("diagnostics = %+v, want one %s containing %q", found, id, fragment)
	}
}

func checkParserErrors(t *testing.T, p *Parser) {
	t.Helper()

	errors := p.Errors()
	if len(p.Diagnostics()) != len(errors) {
		t.Fatalf("structured diagnostics = %d, compatibility errors = %d", len(p.Diagnostics()), len(errors))
	}
	if len(errors) == 0 {
		return
	}

	t.Fatalf("parser had errors: %v", errors)
}

func TestParseLetInitializer(t *testing.T) {
	input := `let a := 123`

	l := lexer.New(input)
	p := New(l)

	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 1 {
		t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
	}

	letStmt, ok := program.Statements[0].(*ast.LetStatement)
	if !ok {
		t.Fatalf("statement is not LetStatement. got=%T", program.Statements[0])
	}

	if letStmt.Name.Value != "a" {
		t.Fatalf("wrong let name. got=%q want=%q", letStmt.Name.Value, "a")
	}

	if letStmt.Type != nil {
		t.Fatalf("expected no type annotation, got %T", letStmt.Type)
	}

	intLit, ok := letStmt.Value.(*ast.IntegerLiteral)
	if !ok {
		t.Fatalf("expected IntegerLiteral, got=%T", letStmt.Value)
	}

	if intLit.Value != 123 {
		t.Fatalf("wrong integer value. got=%d want=%d", intLit.Value, 123)
	}
}

// Rules: rules/foundations/lexical_structure.md — §12.5 "Exponent notation"
// and §20 "Lexical errors".
func TestMalformedScientificExponentHasFocusedDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/missing_exponent_digits_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "missing_exponent_digits_invalid.sec")).Parse()
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.LexerMissingExponentDigits {
			count++
		}
	}
	if !result.HasErrors || len(result.Diagnostics) != 5 || count != 5 {
		t.Fatalf("missing exponent diagnostics = %+v", result.Diagnostics)
	}
}

func TestParseExplicitMoveOwnership(t *testing.T) {
	input := `let inferred :<- source
let typed: int <- other
target <- replacement`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 3 {
		t.Fatalf("wrong statement count. got=%d want=3", len(program.Statements))
	}

	inferred, ok := program.Statements[0].(*ast.LetStatement)
	if !ok {
		t.Fatalf("first statement is not LetStatement. got=%T", program.Statements[0])
	}
	if inferred.Ownership != ast.OwnershipMove || inferred.Type != nil || inferred.Value.String() != "source" {
		t.Fatalf("wrong inferred move declaration: ownership=%q type=%T value=%v", inferred.Ownership, inferred.Type, inferred.Value)
	}

	typed, ok := program.Statements[1].(*ast.LetStatement)
	if !ok {
		t.Fatalf("second statement is not LetStatement. got=%T", program.Statements[1])
	}
	if typed.Ownership != ast.OwnershipMove || typed.Type == nil || typed.Value.String() != "other" {
		t.Fatalf("wrong typed move declaration: ownership=%q type=%T value=%v", typed.Ownership, typed.Type, typed.Value)
	}

	assignment, ok := program.Statements[2].(*ast.AssignmentStatement)
	if !ok {
		t.Fatalf("third statement is not AssignmentStatement. got=%T", program.Statements[2])
	}
	if assignment.Ownership != ast.OwnershipMove || assignment.Operator != "<-" || assignment.Value.String() != "replacement" {
		t.Fatalf("wrong move assignment: ownership=%q operator=%q value=%v", assignment.Ownership, assignment.Operator, assignment.Value)
	}
}

func TestParseExplicitMoveCallArgument(t *testing.T) {
	p := New(lexer.New(`Consume(<-resource)`))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	statement, ok := program.Statements[0].(*ast.ExpressionStatement)
	if !ok {
		t.Fatalf("statement = %T, want ExpressionStatement", program.Statements[0])
	}
	call, ok := statement.Expression.(*ast.CallExpression)
	if !ok || len(call.Arguments) != 1 {
		t.Fatalf("expression = %#v, want one-argument call", statement.Expression)
	}
	move, ok := call.Arguments[0].(*ast.PrefixExpression)
	if !ok || move.Operator != "<-" || move.Right.String() != "resource" {
		t.Fatalf("argument = %#v, want <-resource", call.Arguments[0])
	}
}

func TestMoveDeclarationsRequireCanonicalOperator(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "inferred declaration",
			input:    `let inferred <- source`,
			expected: "inferred move initializer must use ':<-'",
		},
		{
			name:     "typed declaration",
			input:    `let typed: int :<- source`,
			expected: "typed move initializer must use '<-'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(lexer.New(tt.input))
			p.ParseProgram()
			if len(p.Errors()) != 1 {
				t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
			}
			if !strings.Contains(p.Errors()[0], tt.expected) {
				t.Fatalf("wrong parser error. got=%q want substring=%q", p.Errors()[0], tt.expected)
			}
		})
	}
}

// The legacy word form is also rejected in a call argument or union payload
// with one focused diagnostic, and the rest of the argument list still
// parses; `move` as an ordinary argument name stays valid.
//
// Rules:
//   - rules/memory/copy_move.md — § 10.4(2) "Union construction"
func TestRejectLegacyWordFormMoveArgument(t *testing.T) {
	legacy := New(lexer.New(`fn F(r: int) void {
	let o := Some(move r)
	Use(move r, 2)
}`))
	program := legacy.ParseProgram()
	if len(legacy.Errors()) != 2 {
		t.Fatalf("legacy argument diagnostics = %v", legacy.Errors())
	}
	for _, message := range legacy.Errors() {
		if !strings.Contains(message, "legacy word-form move syntax is not supported; write '<-' before the source, as in '<-r'") {
			t.Fatalf("legacy argument diagnostic = %q", message)
		}
	}
	call := program.Statements[0].(*ast.FunctionDeclaration).Body.Statements[1].(*ast.ExpressionStatement).Expression.(*ast.CallExpression)
	if len(call.Arguments) != 2 || call.Arguments[0].String() != "r" {
		t.Fatalf("recovered arguments = %v", call.Arguments)
	}

	ordinary := New(lexer.New(`fn F(move: int) int {
	return Id(move) + Id(move + 1) + Id(move, move)
}`))
	ordinary.ParseProgram()
	checkParserErrors(t, ordinary)
}

// Legacy word-form union moves must be rejected rather than being recovered as
// two adjacent expression statements. The word `move` itself remains an
// ordinary identifier when it is the complete initializer expression.
//
// Rules:
//   - rules/corrections/applied/unions-ownership-v2-correction-20260826.md — "Canonical move syntax"
func TestRejectLegacyWordFormMoveInitializer(t *testing.T) {
	legacy := New(lexer.New(`
type Choice union {
	None
}

fn Transfer(source: Choice) void {
	let target := move source
	discard target
}
`))
	legacy.ParseProgram()
	if len(legacy.Errors()) != 1 || !strings.Contains(legacy.Errors()[0], "legacy word-form move syntax is not supported") {
		t.Fatalf("legacy move diagnostics = %v", legacy.Errors())
	}

	identifier := New(lexer.New(`let move := 1
let target := move`))
	identifier.ParseProgram()
	checkParserErrors(t, identifier)
}

func TestParseCharAndRuneNumericSuffixes(t *testing.T) {
	input := `let ch: char := 65t
let ru: rune := 0x41r`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 2 {
		t.Fatalf("wrong statement count. got=%d want=2", len(program.Statements))
	}

	for index, suffix := range []string{"t", "r"} {
		stmt, ok := program.Statements[index].(*ast.LetStatement)
		if !ok {
			t.Fatalf("statement %d is not LetStatement. got=%T", index, program.Statements[index])
		}
		literal, ok := stmt.Value.(*ast.IntegerLiteral)
		if !ok {
			t.Fatalf("statement %d has wrong initializer. got=%T", index, stmt.Value)
		}
		if literal.Suffix() != suffix {
			t.Fatalf("statement %d: wrong suffix. got=%q want=%q", index, literal.Suffix(), suffix)
		}
	}
}

func TestLegacyNumericSuffixMigrationDiagnostics(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"65c", "literal suffix 'c' was replaced by 't' for char at 1:1"},
		{"1.5d", "literal suffix 'd' was replaced by 'm' for decimal at 1:1"},
		{"1e3f", "literal suffix 'f' was replaced by 'g' for binary float at 1:1"},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			p := New(lexer.New(test.input))
			p.ParseProgram()
			if len(p.Errors()) == 0 || !strings.Contains(p.Errors()[0], test.want) {
				t.Fatalf("errors = %v, want %q", p.Errors(), test.want)
			}
		})
	}
}

func TestParseNumericDigitSeparatorsPreservesLexemesAndValues(t *testing.T) {
	input := `let decimal := 1_000_000
let binary := 0b1111_0000
let hex := 0xFFFF_FFFF
let fraction := 1_234.5_678`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	if len(program.Statements) != 4 {
		t.Fatalf("wrong statement count. got=%d want=4", len(program.Statements))
	}

	wantIntegers := []struct {
		lexeme string
		value  int64
	}{
		{"1_000_000", 1_000_000},
		{"0b1111_0000", 240},
		{"0xFFFF_FFFF", 4_294_967_295},
	}
	for index, want := range wantIntegers {
		stmt := program.Statements[index].(*ast.LetStatement)
		literal := stmt.Value.(*ast.IntegerLiteral)
		if literal.Token.Lexeme != want.lexeme || literal.BigValue.Int64() != want.value {
			t.Fatalf("statement %d = %q/%s, want %q/%d", index, literal.Token.Lexeme, literal.BigValue, want.lexeme, want.value)
		}
	}
	stmt := program.Statements[3].(*ast.LetStatement)
	fraction := stmt.Value.(*ast.FloatLiteral)
	if fraction.Token.Lexeme != "1_234.5_678" || fraction.Value != 1234.5678 {
		t.Fatalf("fraction = %q/%v, want preserved lexeme and value 1234.5678", fraction.Token.Lexeme, fraction.Value)
	}
}

func TestParseLetExpressionString(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{`let f := !!enabled`, `(!(!enabled))`},
		{`let x := (1 + 2) * 3`, `((1 + 2) * 3)`},
	}

	for _, tt := range tests {
		l := lexer.New(tt.input)
		p := New(l)

		program := p.ParseProgram()
		checkParserErrors(t, p)

		if len(program.Statements) != 1 {
			t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
		}

		letStmt, ok := program.Statements[0].(*ast.LetStatement)
		if !ok {
			t.Fatalf("statement is not LetStatement. got=%T", program.Statements[0])
		}

		if letStmt.Value == nil {
			t.Fatal("expected let initializer, got nil")
		}

		if got := letStmt.Value.String(); got != tt.want {
			t.Fatalf("wrong expression string for %q. got=%q want=%q", tt.input, got, tt.want)
		}
	}
}

func TestParseAssignmentStatement(t *testing.T) {
	tests := []struct {
		input    string
		target   string
		operator string
		value    string
	}{
		{input: `a = u - 6`, target: "a", operator: "=", value: "(u - 6)"},
		{input: `p += .1`, target: "p", operator: "+=", value: ".1"},
		{input: `p += 0.1`, target: "p", operator: "+=", value: "0.1"},
		{input: `precent = Percent(_a)`, target: "precent", operator: "=", value: "Percent(_a)"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			l := lexer.New(tt.input)
			p := New(l)

			program := p.ParseProgram()
			checkParserErrors(t, p)

			if len(program.Statements) != 1 {
				t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
			}

			stmt, ok := program.Statements[0].(*ast.AssignmentStatement)
			if !ok {
				t.Fatalf("statement is not AssignmentStatement. got=%T", program.Statements[0])
			}

			if stmt.Target.String() != tt.target {
				t.Fatalf("wrong assignment target. got=%q want=%q", stmt.Target.String(), tt.target)
			}

			if stmt.Operator != tt.operator {
				t.Fatalf("wrong assignment operator. got=%q want=%q", stmt.Operator, tt.operator)
			}

			if got := stmt.Value.String(); got != tt.value {
				t.Fatalf("wrong assignment value. got=%q want=%q", got, tt.value)
			}
		})
	}
}

// rules/foundations/operators.md "Increment and decrement aliases" requires
// statement aliases to enter the existing compound-assignment semantic path.
func TestParseIncrementAndDecrementAliases(t *testing.T) {
	input, err := os.ReadFile("../../testdata/parser/increment_decrement_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := New(lexer.New(string(input)))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	fn := program.Statements[1].(*ast.FunctionDeclaration)
	for index, want := range []struct {
		operator string
		alias    lexer.TokenType
	}{{"+=", lexer.INCREMENT}, {"-=", lexer.DECREMENT}} {
		assignment, ok := fn.Body.Statements[index+1].(*ast.AssignmentStatement)
		if !ok {
			t.Fatalf("statement %d = %T, want AssignmentStatement", index+1, fn.Body.Statements[index+1])
		}
		if assignment.Operator != want.operator || assignment.Value.String() != "1" || assignment.PostfixAlias.Type != want.alias {
			t.Fatalf("alias assignment %d = %+v", index, assignment)
		}
	}
}

func TestRejectIncrementAndDecrementExpressionUse(t *testing.T) {
	input, err := os.ReadFile("../../testdata/parser/increment_decrement_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := New(lexer.New(string(input)))
	p.ParseProgram()
	if len(p.Errors()) != 2 {
		t.Fatalf("parser errors = %v, want two statement-only alias errors", p.Errors())
	}
	for _, message := range p.Errors() {
		if !strings.Contains(message, "statement-only") {
			t.Fatalf("missing focused postfix-alias diagnostic: %q", message)
		}
	}
}

// TestParseTryAssignmentWithoutHandlerBlock fixes the grammar boundary between
// a naked propagating assignment and the following statement.
//
// Rules:
//   - rules/foundations/grammar.md — TryAssignmentStatement
//   - rules/errors/errorhandling.md — §23 "Fallible assignment"
func TestParseTryAssignmentWithoutHandlerBlock(t *testing.T) {
	l := lexer.New("try p += 1\ndiscard p")
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 2 {
		t.Fatalf("statement count = %d, want 2", len(program.Statements))
	}
	stmt, ok := program.Statements[0].(*ast.TryAssignmentStatement)
	if !ok || stmt.Assignment == nil {
		t.Fatalf("first statement = %T, want TryAssignmentStatement", program.Statements[0])
	}
	if stmt.Assignment.Operator != "+=" || stmt.Assignment.Value.String() != "1" || len(stmt.Handlers) != 0 {
		t.Fatalf("naked try assignment = %+v", stmt)
	}
	if _, ok := program.Statements[1].(*ast.DiscardStatement); !ok {
		t.Fatalf("second statement = %T, want DiscardStatement", program.Statements[1])
	}
}

func TestParseTryAssignmentHandlers(t *testing.T) {
	input := `
try car.TopSpeed = current_speed {
	Err(error) => fmt.println("failed")
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	stmt, ok := program.Statements[0].(*ast.TryAssignmentStatement)
	if !ok {
		t.Fatalf("statement is not TryAssignmentStatement. got=%T", program.Statements[0])
	}
	if stmt.Assignment == nil {
		t.Fatal("expected nested assignment")
	}
	if len(stmt.Handlers) != 1 {
		t.Fatalf("wrong handler count. got=%d want=1", len(stmt.Handlers))
	}
	if stmt.Handlers[0].Body == nil {
		t.Fatal("expected expression handler body")
	}
}

func TestParseLetGroups(t *testing.T) {
	tests := []struct {
		input    string
		count    int
		mutable  bool
		typeName string
	}{
		{input: `int mut: a, b, c`, count: 3, mutable: true, typeName: "int"},
		{input: `float: a := 5.4, pi := 3.14`, count: 2, mutable: false, typeName: "float"},
		{input: `TokenType (
ILLEGAL := "ILLEGAL",
EOF := "EOF",
IDENT := "IDENT",
)`, count: 3, mutable: false, typeName: "TokenType"},
		{input: `let a := 9, b := "hello", c := true`, count: 3, mutable: false, typeName: ""},
		{input: `let mut a := 9, b := "hello", c := false`, count: 3, mutable: true, typeName: ""},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			l := lexer.New(tt.input)
			p := New(l)
			program := p.ParseProgram()
			checkParserErrors(t, p)

			if len(program.Statements) != 1 {
				t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
			}

			group, ok := program.Statements[0].(*ast.LetGroupStatement)
			if !ok {
				t.Fatalf("statement is not LetGroupStatement. got=%T", program.Statements[0])
			}

			if len(group.Lets) != tt.count {
				t.Fatalf("wrong let count. got=%d want=%d", len(group.Lets), tt.count)
			}

			for _, let := range group.Lets {
				if let.Mutable != tt.mutable {
					t.Fatalf("wrong mutability for %s. got=%v want=%v", let.Name.Value, let.Mutable, tt.mutable)
				}
				if tt.typeName == "" {
					if let.Type != nil {
						t.Fatalf("expected no type for %s, got %s", let.Name.Value, let.Type.Name)
					}
					continue
				}
				if let.Type == nil || let.Type.Name != tt.typeName {
					t.Fatalf("wrong type for %s. got=%v want=%q", let.Name.Value, let.Type, tt.typeName)
				}
			}
		})
	}
}

func TestRejectImmutableTypedDeclarationWithoutInitializer(t *testing.T) {
	tests := []struct {
		input string
		want  string
		id    string
	}{
		{input: `int: a, b, c`, want: `immutable binding "a" requires an initializer at 1:6`, id: diagnostics.ImmutableRequiresInitializer},
		{input: `TokenType (
VALID := 0,
ILLEGAL
)`, want: `immutable binding "ILLEGAL" requires an initializer at 3:1`, id: diagnostics.ImmutableRequiresInitializer},
		{input: `int mut a, b, c`, want: `typed mutable declaration requires ':' after mut; write int mut: a at 1:9`, id: diagnostics.ParserSyntaxError},
		{input: `let mut a`, want: `let declaration requires initializer for "a" at 1:9`, id: diagnostics.ParserSyntaxError},
	}

	for _, tt := range tests {
		l := lexer.New(tt.input)
		p := New(l)
		p.ParseProgram()

		if len(p.Errors()) != 1 {
			t.Fatalf("wrong parser error count for %q. got=%d want=1 errors=%v", tt.input, len(p.Errors()), p.Errors())
		}
		if p.Errors()[0] != tt.want {
			t.Fatalf("wrong parser error for %q. got=%q want=%q", tt.input, p.Errors()[0], tt.want)
		}
		foundDiagnostics := p.Diagnostics()
		if len(foundDiagnostics) != 1 || foundDiagnostics[0].ID != tt.id {
			t.Fatalf("parser diagnostics for %q = %+v, want ID %s", tt.input, foundDiagnostics, tt.id)
		}
	}
}

func TestCallExpressionIsNotParsedAsTypedDeclarationGroup(t *testing.T) {
	l := lexer.New(`Foo(bar)`)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 1 {
		t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
	}
	if _, ok := program.Statements[0].(*ast.ExpressionStatement); !ok {
		t.Fatalf("statement is not ExpressionStatement. got=%T", program.Statements[0])
	}
}

func TestParseOpenRangeContracts(t *testing.T) {
	input := `
type Max100 int range ..100
type Min0 int range 0..
type Celsius float range -273.1..
type NegativeMax int range ..-1
type Exclusive int range 1..<10
`

	l := lexer.New(input)
	p := New(l)

	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 5 {
		t.Fatalf("wrong statement count. got=%d want=5", len(program.Statements))
	}

	maxType, ok := program.Statements[0].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement 0 is not TypeDeclStatement. got=%T", program.Statements[0])
	}
	maxRange, ok := maxType.Contract.(*ast.RangeContract)
	if !ok {
		t.Fatalf("expected RangeContract for Max100, got=%T", maxType.Contract)
	}
	if maxRange.Min != nil {
		t.Fatalf("expected nil min for Max100, got=%T", maxRange.Min)
	}
	assertLiteralValue(t, maxRange.Max, 100)

	minType, ok := program.Statements[1].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement 1 is not TypeDeclStatement. got=%T", program.Statements[1])
	}
	minRange, ok := minType.Contract.(*ast.RangeContract)
	if !ok {
		t.Fatalf("expected RangeContract for Min0, got=%T", minType.Contract)
	}
	assertLiteralValue(t, minRange.Min, 0)
	if minRange.Max != nil {
		t.Fatalf("expected nil max for Min0, got=%T", minRange.Max)
	}

	celsiusType, ok := program.Statements[2].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement 2 is not TypeDeclStatement. got=%T", program.Statements[2])
	}
	celsiusRange, ok := celsiusType.Contract.(*ast.RangeContract)
	if !ok {
		t.Fatalf("expected RangeContract for Celsius, got=%T", celsiusType.Contract)
	}
	assertPrefixExpression(t, celsiusRange.Min, "-", "273.1")
	if celsiusRange.Max != nil {
		t.Fatalf("expected nil max for Celsius, got=%T", celsiusRange.Max)
	}

	negativeMaxType, ok := program.Statements[3].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement 3 is not TypeDeclStatement. got=%T", program.Statements[3])
	}
	negativeMaxRange, ok := negativeMaxType.Contract.(*ast.RangeContract)
	if !ok {
		t.Fatalf("expected RangeContract for NegativeMax, got=%T", negativeMaxType.Contract)
	}
	if negativeMaxRange.Min != nil {
		t.Fatalf("expected nil min for NegativeMax, got=%T", negativeMaxRange.Min)
	}
	assertPrefixExpression(t, negativeMaxRange.Max, "-", "1")

	exclusiveType, ok := program.Statements[4].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement 4 is not TypeDeclStatement. got=%T", program.Statements[4])
	}
	exclusiveRange, ok := exclusiveType.Contract.(*ast.RangeContract)
	if !ok {
		t.Fatalf("expected RangeContract for Exclusive, got=%T", exclusiveType.Contract)
	}
	if !exclusiveRange.Exclusive {
		t.Fatal("expected exclusive range")
	}
	assertLiteralValue(t, exclusiveRange.Min, 1)
	assertLiteralValue(t, exclusiveRange.Max, 10)
}

func TestInvalidRangeOperatorReportsOneError(t *testing.T) {
	input := `type Range int range 1...`

	l := lexer.New(input)
	p := New(l)

	p.ParseProgram()

	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
	}

	expected := `expected range operator ('..' or '..<'), got "..." at 1:23`
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}
}

func TestParseSliceTypeReferences(t *testing.T) {
	input := `
ref byte[] mut: data
Vec[byte[]] mut: chunks
type Packet struct { payload: ref byte[] }
type ByteSlice ref byte[]
`

	l := lexer.New(input)
	p := New(l)

	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 4 {
		t.Fatalf("wrong statement count. got=%d want=4", len(program.Statements))
	}

	letStmt, ok := program.Statements[0].(*ast.LetStatement)
	if !ok {
		t.Fatalf("statement 0 is not LetStatement. got=%T", program.Statements[0])
	}
	assertSliceType(t, letStmt.Type, "byte")
	if !letStmt.Type.Ref {
		t.Fatalf("expected slice variable type to be ref")
	}

	letStmt, ok = program.Statements[1].(*ast.LetStatement)
	if !ok {
		t.Fatalf("statement 1 is not LetStatement. got=%T", program.Statements[1])
	}
	if letStmt.Type.Name != "Vec" {
		t.Fatalf("wrong generic type name. got=%q want=%q", letStmt.Type.Name, "Vec")
	}
	if len(letStmt.Type.TypeArgs) != 1 {
		t.Fatalf("wrong type arg count. got=%d want=1", len(letStmt.Type.TypeArgs))
	}
	assertSliceType(t, letStmt.Type.TypeArgs[0], "byte")

	structDecl, ok := program.Statements[2].(*ast.TypeDeclStatement)
	if !ok || structDecl.StructType == nil {
		t.Fatalf("statement 2 is not a struct TypeDeclStatement. got=%T", program.Statements[2])
	}
	if len(structDecl.StructType.Fields) != 1 {
		t.Fatalf("wrong field count. got=%d want=1", len(structDecl.StructType.Fields))
	}
	assertSliceType(t, structDecl.StructType.Fields[0].Type, "byte")

	typeDecl, ok := program.Statements[3].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement 3 is not TypeDeclStatement. got=%T", program.Statements[3])
	}
	assertSliceType(t, typeDecl.BaseType, "byte")
}

func TestParseFixedArrayTypeReference(t *testing.T) {
	input := `
fn ArrayLoop(values: int[3]) void {
	for value in values {
		let copy: int := value
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	paramType := fn.Parameters[0].Type
	if paramType.ElementType == nil {
		t.Fatalf("expected array element type, got %+v", paramType)
	}
	if paramType.ArrayLength != 3 {
		t.Fatalf("wrong array length. got=%d want=3", paramType.ArrayLength)
	}
	if paramType.ElementType.Name != "int" {
		t.Fatalf("wrong array element type. got=%q want=int", paramType.ElementType.Name)
	}
}

func TestParseFixedArrayTypeReferenceWithHexLength(t *testing.T) {
	input := `fn Test(values: int[0x3]) void {}`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	paramType := fn.Parameters[0].Type
	if paramType.ArrayLength != 3 {
		t.Fatalf("wrong array length. got=%d want=3", paramType.ArrayLength)
	}
}

func TestParseNestedPostfixArrayTypeReference(t *testing.T) {
	input := `fn Matrix(values: int[3][4]) void {}`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	paramType := fn.Parameters[0].Type
	if paramType.ArrayLength != 3 {
		t.Fatalf("wrong outer array length. got=%d want=3", paramType.ArrayLength)
	}
	if paramType.ElementType == nil || paramType.ElementType.ArrayLength != 4 {
		t.Fatalf("wrong inner array type. got=%+v", paramType.ElementType)
	}
	if paramType.ElementType.ElementType == nil || paramType.ElementType.ElementType.Name != "int" {
		t.Fatalf("wrong nested array element. got=%+v", paramType.ElementType)
	}
}

func TestParseContractSequence(t *testing.T) {
	input := `
type PageSize int range 10..100 multipleOf 10
type OddNumber int odd
type EvenNumber int even
type Role string in ["admin", "user", "guest"]
type Tags string[] notEmpty unique
type Measurement float finite
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	pageSize := program.Statements[0].(*ast.TypeDeclStatement)
	pageContracts, ok := pageSize.Contract.(*ast.ContractList)
	if !ok || len(pageContracts.Contracts) != 2 {
		t.Fatalf("wrong PageSize contracts: %#v", pageSize.Contract)
	}
	if _, ok := pageContracts.Contracts[0].(*ast.RangeContract); !ok {
		t.Fatalf("first PageSize contract is not range: %#v", pageContracts.Contracts[0])
	}
	multiple, ok := pageContracts.Contracts[1].(*ast.MarkerContract)
	if !ok || multiple.Name != "multipleOf" || multiple.Value.String() != "10" {
		t.Fatalf("wrong multipleOf contract: %#v", pageContracts.Contracts[1])
	}

	odd := program.Statements[1].(*ast.TypeDeclStatement)
	oddContract, ok := odd.Contract.(*ast.MarkerContract)
	if !ok || oddContract.Name != "odd" {
		t.Fatalf("wrong OddNumber contract: %#v", odd.Contract)
	}

	even := program.Statements[2].(*ast.TypeDeclStatement)
	evenContract, ok := even.Contract.(*ast.MarkerContract)
	if !ok || evenContract.Name != "even" {
		t.Fatalf("wrong EvenNumber contract: %#v", even.Contract)
	}

	role := program.Statements[3].(*ast.TypeDeclStatement)
	membership, ok := role.Contract.(*ast.MembershipContract)
	if !ok || len(membership.Values) != 3 {
		t.Fatalf("wrong Role contract: %#v", role.Contract)
	}

	tags := program.Statements[4].(*ast.TypeDeclStatement)
	tagContracts, ok := tags.Contract.(*ast.ContractList)
	if !ok || len(tagContracts.Contracts) != 2 {
		t.Fatalf("wrong Tags contracts: %#v", tags.Contract)
	}
	for i, name := range []string{"notEmpty", "unique"} {
		marker, ok := tagContracts.Contracts[i].(*ast.MarkerContract)
		if !ok || marker.Name != name {
			t.Fatalf("wrong Tags contract %d: %#v", i, tagContracts.Contracts[i])
		}
	}

	measurement := program.Statements[5].(*ast.TypeDeclStatement)
	finite, ok := measurement.Contract.(*ast.MarkerContract)
	if !ok || finite.Name != "finite" {
		t.Fatalf("wrong Measurement contract: %#v", measurement.Contract)
	}
}

// rules/types/contracts.md — minLen, maxLen, and exactLen are contextual
// integer-valued contracts, retained in source order by the contract AST.
func TestParseLengthContracts(t *testing.T) {
	input := `
type Label string minLen 2 maxLen 12
type Code string exactLen 4
type Values int[] minLen 1 maxLen 8
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	tests := []struct {
		statement int
		names     []string
		values    []string
	}{
		{statement: 0, names: []string{"minLen", "maxLen"}, values: []string{"2", "12"}},
		{statement: 1, names: []string{"exactLen"}, values: []string{"4"}},
		{statement: 2, names: []string{"minLen", "maxLen"}, values: []string{"1", "8"}},
	}
	for _, test := range tests {
		declaration := program.Statements[test.statement].(*ast.TypeDeclStatement)
		contracts := flattenParserTestContracts(declaration.Contract)
		if len(contracts) != len(test.names) {
			t.Fatalf("statement %d contract count = %d, want %d", test.statement, len(contracts), len(test.names))
		}
		for index, contract := range contracts {
			marker, ok := contract.(*ast.MarkerContract)
			if !ok || marker.Name != test.names[index] || marker.Value == nil || marker.Value.String() != test.values[index] {
				t.Fatalf("statement %d contract %d = %#v, want %s %s", test.statement, index, contract, test.names[index], test.values[index])
			}
		}
	}
}

func flattenParserTestContracts(contract ast.Contract) []ast.Contract {
	if list, ok := contract.(*ast.ContractList); ok {
		return list.Contracts
	}
	return []ast.Contract{contract}
}

// Inline variable contracts are legacy syntax: rejected with P2025 while the
// contract is retained for recovery.
//
// Rules:
//   - rules/foundations/grammar.md — "Field contracts"
//   - rules/types/contracts.md — inline field contracts
func TestParseLetVariableContractIsRejectedLegacySyntax(t *testing.T) {
	input := `let mut percentage: int range 0..100 := 50`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	expectSingleParserDiagnostic(t, p, diagnostics.ParserLegacyInlineContract, "inline contract on variable percentage")

	letStmt, ok := program.Statements[0].(*ast.LetStatement)
	if !ok {
		t.Fatalf("statement is not LetStatement. got=%T", program.Statements[0])
	}
	if letStmt.Contract == nil {
		t.Fatal("expected let contract")
	}
	if _, ok := letStmt.Contract.(*ast.RangeContract); !ok {
		t.Fatalf("let contract is not RangeContract. got=%T", letStmt.Contract)
	}
}

func TestRejectIncompleteDeclarations(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{`let bad:`, `let statement missing type after ':' at 1:8`},
		{`type Broken`, `type declaration missing base type after "Broken" at 1:12`},
		{`let u: uint = 5`, `let initializer must use ':=', got '=' at 1:13`},
	}

	for _, input := range tests {
		l := lexer.New(input.input)
		p := New(l)

		p.ParseProgram()

		if len(p.Errors()) == 0 {
			t.Fatalf("expected parser error for %q, got none", input.input)
		}

		if p.Errors()[0] != input.want {
			t.Fatalf("wrong parser error for %q. got=%q want=%q", input.input, p.Errors()[0], input.want)
		}
	}
}

func assertPrefixExpression(t *testing.T, expr ast.Expression, operator string, right string) {
	t.Helper()

	prefix, ok := expr.(*ast.PrefixExpression)
	if !ok {
		t.Fatalf("expected PrefixExpression, got=%T", expr)
	}

	if prefix.Operator != operator {
		t.Fatalf("wrong prefix operator. got=%q want=%q", prefix.Operator, operator)
	}

	if prefix.Right == nil {
		t.Fatal("expected prefix right expression, got nil")
	}

	if got := prefix.Right.String(); got != right {
		t.Fatalf("wrong prefix right expression. got=%q want=%q", got, right)
	}
}

func TestParseContextualMatrixMultiplyPrecedence(t *testing.T) {
	input := `
fn Test(a: int, b: int, c: int, d: int) int {
	let x := 10
	return a + b x c x d
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	let := fn.Body.Statements[0].(*ast.LetStatement)
	if let.Name.Value != "x" {
		t.Fatalf("ordinary x binding was not preserved: %+v", let.Name)
	}
	ret := fn.Body.Statements[1].(*ast.ReturnStatement)
	if got, want := ret.Value.String(), "(a + ((b x c) x d))"; got != want {
		t.Fatalf("matrix multiplication precedence = %q, want %q", got, want)
	}
}

func TestContextualXDoesNotConsumeFollowingAssignment(t *testing.T) {
	input := `
fn Test(a: int, b: int) void {
	discard a
	x = b
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 2 {
		t.Fatalf("statement count = %d, want 2", len(fn.Body.Statements))
	}
	assignment, ok := fn.Body.Statements[1].(*ast.AssignmentStatement)
	if !ok {
		t.Fatalf("second statement = %T, want AssignmentStatement", fn.Body.Statements[1])
	}
	if target, ok := assignment.Target.(*ast.Identifier); !ok || target.Value != "x" {
		t.Fatalf("assignment target = %#v, want identifier x", assignment.Target)
	}
}

func assertSliceType(t *testing.T, ref *ast.TypeReference, elementName string) {
	t.Helper()

	if ref == nil {
		t.Fatal("expected slice type, got nil")
	}

	if ref.ElementType == nil {
		t.Fatalf("expected slice element type, got %+v", ref)
	}
	if !ref.Slice {
		t.Fatalf("expected slice marker, got %+v", ref)
	}

	if ref.ElementType.Name != elementName {
		t.Fatalf("wrong slice element type. got=%q want=%q", ref.ElementType.Name, elementName)
	}
}

// Standalone `struct Name` is planned Sec 0.2 syntax: rejected with P2027
// while the declaration is retained for recovery.
//
// Rules:
//   - rules/foundations/grammar.md — "Standalone `struct Name`"
func TestParseStructStatementIsRejectedFutureSyntax(t *testing.T) {
	input := `struct Vehicle { _speed: Speed }`

	l := lexer.New(input)
	p := New(l)

	program := p.ParseProgram()
	expectSingleParserDiagnostic(t, p, diagnostics.ParserFutureStructDeclaration, "type Vehicle struct")

	if len(program.Statements) != 1 {
		t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
	}

	structStmt, ok := program.Statements[0].(*ast.StructStatement)
	if !ok {
		t.Fatalf("statement is not StructStatement. got=%T", program.Statements[0])
	}

	if structStmt.Name.Value != "Vehicle" {
		t.Fatalf("wrong struct name. got=%q want=%q", structStmt.Name.Value, "Vehicle")
	}

	if len(structStmt.Fields) != 1 {
		t.Fatalf("wrong field count. got=%d want=1", len(structStmt.Fields))
	}

	if structStmt.Fields[0].Name.Value != "_speed" {
		t.Fatalf("wrong field name. got=%q want=%q", structStmt.Fields[0].Name.Value, "_speed")
	}

	if structStmt.Fields[0].Type.Name != "Speed" {
		t.Fatalf("wrong field type. got=%q want=%q", structStmt.Fields[0].Type.Name, "Speed")
	}
}

func TestParseCommaSeparatedStructFields(t *testing.T) {
	tests := []string{
		`
type Coordinate struct {
	x: Meter,
	y: Meter,
	z: Meter,
}
`,
		`type Coordinate struct { x: Meter, y: Meter, z: Meter }`,
	}

	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			l := lexer.New(input)
			p := New(l)

			program := p.ParseProgram()
			checkParserErrors(t, p)

			if len(program.Statements) != 1 {
				t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
			}

			typeDecl, ok := program.Statements[0].(*ast.TypeDeclStatement)
			if !ok {
				t.Fatalf("statement is not TypeDeclStatement. got=%T", program.Statements[0])
			}

			if typeDecl.StructType == nil {
				t.Fatal("expected struct type")
			}

			if len(typeDecl.StructType.Fields) != 3 {
				t.Fatalf("wrong field count. got=%d want=3", len(typeDecl.StructType.Fields))
			}
		})
	}
}

func TestParseStructFieldsRequireCommas(t *testing.T) {
	input := `
type Bad struct {
	x: Meter
	y: Meter
}
`

	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()

	expected := "expected ',' or '}' after struct field at 4:2"
	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
	}
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}
}

// Inline field contracts are legacy syntax: rejected with P2025 while the
// contract is retained for recovery.
//
// Rules:
//   - rules/foundations/grammar.md — "Field contracts"
func TestParseStructFieldRangeContractIsRejectedLegacySyntax(t *testing.T) {
	input := `
type User struct {
	Active: bool,
	Name: string,
	Age: int range 0..130,
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	expectSingleParserDiagnostic(t, p, diagnostics.ParserLegacyInlineContract, "inline contract on field Age")

	typeDecl := program.Statements[0].(*ast.TypeDeclStatement)
	age := typeDecl.StructType.Fields[2]
	if age.Contract == nil {
		t.Fatal("expected field range contract")
	}
	rangeContract, ok := age.Contract.(*ast.RangeContract)
	if !ok {
		t.Fatalf("contract is not RangeContract. got=%T", age.Contract)
	}
	assertLiteralValue(t, rangeContract.Min, 0)
	assertLiteralValue(t, rangeContract.Max, 130)
}

func TestParseMalformedStructFieldMissingColonRecovery(t *testing.T) {
	input := `
type B struct {
	y int,
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()

	expected := "missing ':' after struct field name \"y\" at 3:2"
	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
	}
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}
	if len(program.Statements) != 1 {
		t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
	}
	typeDecl := program.Statements[0].(*ast.TypeDeclStatement)
	if len(typeDecl.StructType.Fields) != 1 || typeDecl.StructType.Fields[0].Name.Value != "y" || typeDecl.StructType.Fields[0].Type.Name != "int" {
		t.Fatalf("missing-colon recovery did not retain field y: %+v", typeDecl.StructType.Fields)
	}
}

func TestParseMalformedStructFieldContinuesAfterComma(t *testing.T) {
	input := `
type B struct {
	y int,
	z: int,
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()

	expected := "missing ':' after struct field name \"y\" at 3:2"
	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
	}
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}

	typeDecl, ok := program.Statements[0].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement is not TypeDeclStatement. got=%T", program.Statements[0])
	}
	if len(typeDecl.StructType.Fields) != 2 {
		t.Fatalf("wrong field count. got=%d want=2", len(typeDecl.StructType.Fields))
	}
	if typeDecl.StructType.Fields[0].Name.Value != "y" || typeDecl.StructType.Fields[0].Type.Name != "int" || typeDecl.StructType.Fields[1].Name.Value != "z" {
		t.Fatalf("wrong recovered fields: %+v", typeDecl.StructType.Fields)
	}
}

func TestParseContinuesAfterMalformedStructField(t *testing.T) {
	input := `
type B struct {
	y int,
}

type C struct {
	z: int,
}

let a := 10
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()

	expected := "missing ':' after struct field name \"y\" at 3:2"
	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
	}
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}
	if len(program.Statements) != 3 {
		t.Fatalf("wrong statement count. got=%d want=3", len(program.Statements))
	}

	b, ok := program.Statements[0].(*ast.TypeDeclStatement)
	if !ok || b.Name.Value != "B" || b.StructType == nil {
		t.Fatalf("first statement is not struct type B. got=%T %+v", program.Statements[0], program.Statements[0])
	}

	c, ok := program.Statements[1].(*ast.TypeDeclStatement)
	if !ok || c.Name.Value != "C" || c.StructType == nil {
		t.Fatalf("second statement is not struct type C. got=%T %+v", program.Statements[1], program.Statements[1])
	}
	if len(c.StructType.Fields) != 1 || c.StructType.Fields[0].Name.Value != "z" {
		t.Fatalf("wrong C fields: %+v", c.StructType.Fields)
	}

	letStmt, ok := program.Statements[2].(*ast.LetStatement)
	if !ok || letStmt.Name.Value != "a" {
		t.Fatalf("third statement is not let a. got=%T %+v", program.Statements[2], program.Statements[2])
	}
}

func TestParseStructFieldTags(t *testing.T) {
	input := `
type User struct {
	ID: int ` + "`json:\"id\" xml:\"id\"`" + `,
	Name: string ` + "`json:\"name\"`" + `,
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	typeDecl := program.Statements[0].(*ast.TypeDeclStatement)
	fields := typeDecl.StructType.Fields
	if len(fields[0].Tags) != 2 {
		t.Fatalf("wrong tag count. got=%d want=2", len(fields[0].Tags))
	}
	if fields[0].Tags[0].Key != "json" || fields[0].Tags[0].Value != "id" {
		t.Fatalf("wrong first tag: %+v", fields[0].Tags[0])
	}
}

func TestParseInvalidStructFieldTag(t *testing.T) {
	input := "type User struct { ID: int `json:id`, }"

	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()

	expected := "invalid struct field tag"
	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
	}
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}
}

// rules/declarations/struct.md, Field tags; correction16.md.
func TestParseStructFieldTagsKeepsQuotedWhitespaceAndEscapes(t *testing.T) {
	input := "type Item struct { Label: string `ui:\"hello world\" empty:\"\" custom:\"a \\\"quoted\\\" value\"`, }"

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	decl := program.Statements[0].(*ast.TypeDeclStatement)
	tags := decl.StructType.Fields[0].Tags
	if len(tags) != 3 {
		t.Fatalf("tags = %+v, want three", tags)
	}
	if tags[0].Key != "ui" || tags[0].Value != "hello world" {
		t.Fatalf("first tag = %+v", tags[0])
	}
	if tags[1].Key != "empty" || tags[1].Value != "" {
		t.Fatalf("second tag = %+v", tags[1])
	}
	if tags[2].Key != "custom" || tags[2].Value != `a \"quoted\" value` {
		t.Fatalf("third tag = %+v", tags[2])
	}
}

// rules/declarations/struct.md, Field-tag recovery; correction16.md.
func TestInvalidStructFieldTagRecoversAtNextField(t *testing.T) {
	input := "type Item struct { ID: int `json:\"id\"`, Broken: int `json:\"\"id\"\"`, Label: string `ui:\"hello world\"`, }"

	p := New(lexer.New(input))
	program := p.ParseProgram()
	if len(p.Errors()) != 1 || p.Errors()[0] != "invalid struct field tag" {
		t.Fatalf("parser errors = %v", p.Errors())
	}

	decl := program.Statements[0].(*ast.TypeDeclStatement)
	fields := decl.StructType.Fields
	if len(fields) != 3 || fields[0].Name.Value != "ID" || fields[1].Name.Value != "Broken" || fields[2].Name.Value != "Label" {
		t.Fatalf("recovered fields = %+v", fields)
	}
	if len(fields[2].Tags) != 1 || fields[2].Tags[0].Value != "hello world" {
		t.Fatalf("recovered field tags = %+v", fields[2].Tags)
	}
}

// rules/declarations/struct.md, Field-tag quoted values; correction16.md.
func TestUnterminatedStructFieldTagValueIsRejected(t *testing.T) {
	input := "type Item struct { ID: int `json:\"id`, Label: string, }"

	p := New(lexer.New(input))
	p.ParseProgram()
	if len(p.Errors()) != 1 || p.Errors()[0] != "invalid struct field tag" {
		t.Fatalf("parser errors = %v", p.Errors())
	}
}

func TestParseImplWithProperty(t *testing.T) {
	input := `
impl Vehicle {
	property TopSpeed: Speed {
		get {
			return _speed
		}

		try set value error {
			_speed = value
		}
	}
}

`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	implStmt, ok := program.Statements[0].(*ast.ImplStatement)
	if !ok {
		t.Fatalf("statement is not ImplStatement. got=%T", program.Statements[0])
	}
	if implStmt.Target.Name != "Vehicle" {
		t.Fatalf("wrong impl target. got=%q want=Vehicle", implStmt.Target.Name)
	}
	if len(implStmt.Members) != 1 {
		t.Fatalf("wrong impl member count. got=%d want=1", len(implStmt.Members))
	}
	property := implStmt.Members[0].(*ast.PropertyDeclaration)
	if property.Name.Value != "TopSpeed" || property.Type.Name != "Speed" {
		t.Fatalf("wrong property: %+v", property)
	}
	if property.Getter == nil || property.Setter == nil || !property.Setter.Fallible {
		t.Fatalf("expected getter and fallible setter, got %+v", property)
	}
}

// rules/declarations/static.md, sections 11-12; properties.md, section 10.
func TestParseStaticImplAndInterfaceProperties(t *testing.T) {
	input := `
interface Source {
    static property Current: int { get set value }
}

impl Counter {
    static property Current: int {
        get { return Counter.Value }
        set value { Counter.Value = value }
    }
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	iface := program.Statements[0].(*ast.InterfaceDeclaration)
	if len(iface.Properties) != 1 || !iface.Properties[0].Static || iface.Properties[0].SetterParameter.Value != "value" {
		t.Fatalf("wrong static interface property: %+v", iface.Properties)
	}
	impl := program.Statements[1].(*ast.ImplStatement)
	property := impl.Members[0].(*ast.PropertyDeclaration)
	if !property.Static || property.Getter == nil || property.Setter == nil || property.Setter.Parameter.Value != "value" {
		t.Fatalf("wrong static impl property: %+v", property)
	}
}

func TestParseExplicitImplExtension(t *testing.T) {
	input := `
impl extends Vehicle {
	fn Stop() void {
	}
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	impl, ok := program.Statements[0].(*ast.ImplStatement)
	if !ok {
		t.Fatalf("statement is not ImplStatement. got=%T", program.Statements[0])
	}
	if !impl.Extends || impl.Target == nil || impl.Target.Name != "Vehicle" {
		t.Fatalf("wrong impl extension AST: %+v", impl)
	}
}

func TestParseInitAndNewLifecycleSyntax(t *testing.T) {
	input := `
type Buffer struct {
    size: uint,
}

impl Buffer {
    init(size: uint) AllocationError {
        self.size = size
    }
}

fn Make() Result[Buffer, AllocationError] {
    return Ok(try new Buffer(4096))
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	impl := program.Statements[1].(*ast.ImplStatement)
	initializer, ok := impl.Members[0].(*ast.InitDeclaration)
	if !ok || len(initializer.Parameters) != 1 || initializer.ErrorType == nil || initializer.ErrorType.Name != "AllocationError" {
		t.Fatalf("wrong init declaration: %#v", impl.Members[0])
	}
	fn := program.Statements[2].(*ast.FunctionDeclaration)
	ret := fn.Body.Statements[0].(*ast.ReturnStatement)
	okExpr := ret.Value.(*ast.OkExpression)
	tryExpr := okExpr.Value.(*ast.TryExpression)
	construction, ok := tryExpr.Expression.(*ast.NewExpression)
	if !ok || construction.Type.Name != "Buffer" || len(construction.Arguments) != 1 {
		t.Fatalf("wrong new expression: %#v", tryExpr.Expression)
	}
}

func TestParseImplAndInterfaceEvents(t *testing.T) {
	input := `
interface PressSource {
	event ButtonPressed[ButtonPressData]
}

type Button struct {
	ButtonPressed: Event[ButtonPressData, 8],
	buttonPressedStorage: EventStorage[ButtonPressData, 8],
}

impl Button {
	event Pressed using buttonPressedStorage
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	iface, ok := program.Statements[0].(*ast.InterfaceDeclaration)
	if !ok {
		t.Fatalf("statement 0 is not InterfaceDeclaration. got=%T", program.Statements[0])
	}
	if len(iface.Events) != 1 || iface.Events[0].Name.Value != "ButtonPressed" || iface.Events[0].Payload.Name != "ButtonPressData" {
		t.Fatalf("wrong interface event: %+v", iface.Events)
	}

	typeDecl := program.Statements[1].(*ast.TypeDeclStatement)
	eventField := typeDecl.StructType.Fields[0]
	if eventField.Type.Name != "Event" || len(eventField.Type.TypeArgs) != 1 || eventField.Type.TypeArgs[0].Name != "ButtonPressData" || !eventField.Type.EventCapacitySet || eventField.Type.EventCapacityExpression == nil || eventField.Type.EventCapacityExpression.String() != "8" {
		t.Fatalf("wrong event field type: %+v", eventField.Type)
	}

	implStmt := program.Statements[2].(*ast.ImplStatement)
	event, ok := implStmt.Members[0].(*ast.EventDeclaration)
	if !ok {
		t.Fatalf("impl member is not EventDeclaration. got=%T", implStmt.Members[0])
	}
	if event.Name.Value != "Pressed" || event.Storage.Value != "buttonPressedStorage" {
		t.Fatalf("wrong impl event declaration: %+v", event)
	}
}

func TestParseInterfaceDeclarationAndImplements(t *testing.T) {
	input := `
interface Vehicle {
	fn Start() void
	fn Stop() void

	property IsRunning: bool {
		get
	}
}

type Car struct {
	running: bool,
}

impl Car implements Vehicle {
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	iface, ok := program.Statements[0].(*ast.InterfaceDeclaration)
	if !ok {
		t.Fatalf("statement 0 is not InterfaceDeclaration. got=%T", program.Statements[0])
	}
	if iface.Name.Value != "Vehicle" || len(iface.Methods) != 2 || len(iface.Properties) != 1 {
		t.Fatalf("wrong interface declaration: %+v", iface)
	}
	if len(iface.Methods[0].Parameters) != 0 {
		t.Fatalf("expected no explicit self parameter: %+v", iface.Methods[0].Parameters)
	}

	typeDecl, ok := program.Statements[1].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement 1 is not TypeDeclStatement. got=%T", program.Statements[1])
	}
	if len(typeDecl.Implements) != 0 {
		t.Fatalf("type declaration retained obsolete implements list: %+v", typeDecl.Implements)
	}
	impl, ok := program.Statements[2].(*ast.ImplStatement)
	if !ok || len(impl.Implements) != 1 || impl.Implements[0].Name != "Vehicle" {
		t.Fatalf("wrong primary impl conformance list: %+v", impl)
	}
}

func TestParseInterfaceReceiverCapabilities(t *testing.T) {
	input := `
interface Resource {
	fn Inspect() int
	mut fn Update() void
	fn Take(-> item: int) void
	static fn Create() int
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	iface := program.Statements[0].(*ast.InterfaceDeclaration)
	if len(iface.Methods) != 4 {
		t.Fatalf("methods = %d, want 4", len(iface.Methods))
	}
	if iface.Methods[0].ReceiverCapability != "" || iface.Methods[1].ReceiverCapability != ast.ReceiverMutable || iface.Methods[2].ReceiverCapability != "" || !iface.Methods[2].Parameters[0].Consuming || !iface.Methods[3].Static {
		t.Fatalf("receiver capabilities = %#v", iface.Methods)
	}
}

func TestParseInterfacePropertyExplicitSetters(t *testing.T) {
	input := `
interface Configurable {
	property Mode: int {
		get
		try set mode
	}
	property Name: string {
		set banana
	}
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	iface := program.Statements[0].(*ast.InterfaceDeclaration)
	if len(iface.Properties) != 2 {
		t.Fatalf("property count = %d, want 2", len(iface.Properties))
	}
	mode := iface.Properties[0]
	if !mode.RequiresGet || !mode.RequiresSet || !mode.SetterFallible || mode.SetterParameter == nil || mode.SetterParameter.Value != "mode" {
		t.Fatalf("wrong fallible property requirement: %#v", mode)
	}
	name := iface.Properties[1]
	if name.RequiresGet || !name.RequiresSet || name.SetterFallible || name.SetterParameter == nil || name.SetterParameter.Value != "banana" {
		t.Fatalf("wrong infallible property requirement: %#v", name)
	}
}

func TestRejectsInterfacePropertySetterWithoutParameter(t *testing.T) {
	input := `
interface Configurable {
	property Mode: int {
		set
	}
}
`

	p := New(lexer.New(input))
	p.ParseProgram()
	if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], "setter for Mode must declare value parameter") {
		t.Fatalf("unexpected parser errors: %v", p.Errors())
	}
}

func TestRejectsTypeLevelInterfaceConformance(t *testing.T) {
	p := New(lexer.New(`type Car struct implements Vehicle {}`))
	_ = p.ParseProgram()
	if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], "interface conformance for Car belongs on its primary impl") {
		t.Fatalf("errors = %v", p.Errors())
	}
}

func TestRejectsConformanceOnImplExtension(t *testing.T) {
	p := New(lexer.New(`impl extends Car implements Vehicle {}`))
	program := p.ParseProgram()
	if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], "impl extends Car cannot declare interface conformance") {
		t.Fatalf("errors = %v", p.Errors())
	}
	impl := program.Statements[0].(*ast.ImplStatement)
	if !impl.Extends || len(impl.Implements) != 1 {
		t.Fatalf("recovered impl = %+v", impl)
	}
}

func TestRejectsStoredFieldRequirementInInterface(t *testing.T) {
	p := New(lexer.New("interface Positioned {\nposition: Point\n}\n"))
	_ = p.ParseProgram()
	if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], `interfaces cannot require stored field "position"; use a property or method`) {
		t.Fatalf("errors = %v", p.Errors())
	}
}

func TestParseImplWithNestedTypeAndEnum(t *testing.T) {
	input := `
impl Vehicle {
	type Engine struct {
		power: Kilowatt,
	}

	enum FuelType {
		petrol,
		diesel,
		electric,
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	implStmt, ok := program.Statements[0].(*ast.ImplStatement)
	if !ok {
		t.Fatalf("statement is not ImplStatement. got=%T", program.Statements[0])
	}
	if len(implStmt.Members) != 2 {
		t.Fatalf("wrong impl member count. got=%d want=2", len(implStmt.Members))
	}
	if _, ok := implStmt.Members[0].(*ast.TypeDeclStatement); !ok {
		t.Fatalf("first impl member is not TypeDeclStatement. got=%T", implStmt.Members[0])
	}
	enumDecl, ok := implStmt.Members[1].(*ast.EnumDeclaration)
	if !ok {
		t.Fatalf("second impl member is not EnumDeclaration. got=%T", implStmt.Members[1])
	}
	if enumDecl.Name.Value != "FuelType" || len(enumDecl.Values) != 3 {
		t.Fatalf("wrong enum declaration: %+v", enumDecl)
	}
}

func TestParseEnumWithUnderlyingTypeAndInitializers(t *testing.T) {
	input := `
enum Status int {
	unknown = 0,
	active = 10,
	paused,
	disabled = 99,
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	enumDecl, ok := program.Statements[0].(*ast.EnumDeclaration)
	if !ok {
		t.Fatalf("statement is not EnumDeclaration. got=%T", program.Statements[0])
	}
	if enumDecl.Name.Value != "Status" {
		t.Fatalf("wrong enum name. got=%q want=Status", enumDecl.Name.Value)
	}
	if enumDecl.UnderlyingType == nil || enumDecl.UnderlyingType.Name != "int" {
		t.Fatalf("wrong underlying type: %+v", enumDecl.UnderlyingType)
	}
	if len(enumDecl.Values) != 4 {
		t.Fatalf("wrong value count. got=%d want=4", len(enumDecl.Values))
	}
	if enumDecl.Values[0].Initializer == nil || enumDecl.Values[2].Initializer != nil {
		t.Fatalf("wrong enum initializers: %+v", enumDecl.Values)
	}
}

func TestParseErrorEnumMarkerAfterNameOrRepresentation(t *testing.T) {
	input := `
enum ParseError error { Invalid }
enum ProtocolError uint16 error { Invalid = 1 }
enum WireError bit[3] error { Invalid = 1 }
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	for index, statement := range program.Statements {
		enum := statement.(*ast.EnumDeclaration)
		if !enum.ErrorType || enum.ErrorToken.Lexeme != "error" {
			t.Fatalf("enum %d lost error marker: %#v", index, enum)
		}
	}
	if got := program.Statements[1].(*ast.EnumDeclaration).UnderlyingType.Name; got != "uint16" {
		t.Fatalf("ProtocolError underlying type = %q", got)
	}
	if got := program.Statements[2].(*ast.EnumDeclaration).UnderlyingBitWidth; got != 3 {
		t.Fatalf("WireError bit width = %d", got)
	}
}

func TestParsePayloadUnionErrorMarker(t *testing.T) {
	input := `
type DetailedError union error {
    Open { Path: string, Code: int }
    Read(string)
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	declaration, ok := program.Statements[0].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement is not TypeDeclStatement. got=%T", program.Statements[0])
	}
	if !declaration.Union || !declaration.ErrorType || declaration.ErrorToken.Lexeme != "error" {
		t.Fatalf("error union marker was not preserved: %#v", declaration)
	}
	if len(declaration.UnionVariants) != 2 || len(declaration.UnionVariants[0].PayloadFields) != 2 || declaration.UnionVariants[1].Payload == nil {
		t.Fatalf("payload-bearing variants were not preserved: %#v", declaration.UnionVariants)
	}
}

func TestParseFunctionDeclaration(t *testing.T) {
	input := `
fn add(a: int, b: int,) int {
	return a + b
}

fn noop() void {
	return
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 2 {
		t.Fatalf("wrong statement count. got=%d want=2", len(program.Statements))
	}

	add, ok := program.Statements[0].(*ast.FunctionDeclaration)
	if !ok {
		t.Fatalf("first statement is not FunctionDeclaration. got=%T", program.Statements[0])
	}
	if add.Name.Value != "add" || len(add.Parameters) != 2 || add.ReturnType.Name != "int" {
		t.Fatalf("wrong add function: %+v", add)
	}
	if len(add.Body.Statements) != 1 {
		t.Fatalf("wrong add body statement count. got=%d want=1", len(add.Body.Statements))
	}
	if _, ok := add.Body.Statements[0].(*ast.ReturnStatement); !ok {
		t.Fatalf("add body is not return statement. got=%T", add.Body.Statements[0])
	}

	noop := program.Statements[1].(*ast.FunctionDeclaration)
	if noop.Name.Value != "noop" || len(noop.Parameters) != 0 || noop.ReturnType.Name != "void" {
		t.Fatalf("wrong noop function: %+v", noop)
	}
	returnStmt := noop.Body.Statements[0].(*ast.ReturnStatement)
	if returnStmt.Value != nil {
		t.Fatalf("expected void return without value, got %+v", returnStmt.Value)
	}
}

func TestParseConsumingFunctionParameter(t *testing.T) {
	program := New(lexer.New(`fn Test(-> a: int, b: string) void {}`)).ParseProgram()
	if len(program.Statements) != 1 {
		t.Fatalf("wrong statement count: %d", len(program.Statements))
	}
	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.Parameters) != 2 || !fn.Parameters[0].Consuming || fn.Parameters[1].Consuming {
		t.Fatalf("wrong consuming parameter metadata: %+v", fn.Parameters)
	}
	if fn.Parameters[0].Name.Value != "a" || fn.Parameters[0].Type.Name != "int" {
		t.Fatalf("wrong consuming parameter: %+v", fn.Parameters[0])
	}
}

func TestParseOkErrExpressions(t *testing.T) {
	input := `
fn Foo() Result[int, IOError] {
	return Ok(1)
}

fn VoidOk() Result[void, IOError] {
	return Ok()
}

fn Bar() Result[int, IOError] {
	return Err(IOError.InvalidValue)
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	foo := program.Statements[0].(*ast.FunctionDeclaration)
	fooReturn := foo.Body.Statements[0].(*ast.ReturnStatement)
	if _, ok := fooReturn.Value.(*ast.OkExpression); !ok {
		t.Fatalf("Foo return is not OkExpression. got=%T", fooReturn.Value)
	}

	voidOk := program.Statements[1].(*ast.FunctionDeclaration)
	voidOkReturn := voidOk.Body.Statements[0].(*ast.ReturnStatement)
	okExpr, ok := voidOkReturn.Value.(*ast.OkExpression)
	if !ok {
		t.Fatalf("VoidOk return is not OkExpression. got=%T", voidOkReturn.Value)
	}
	if okExpr.Value != nil {
		t.Fatalf("VoidOk Ok() should not have value. got=%T", okExpr.Value)
	}

	bar := program.Statements[2].(*ast.FunctionDeclaration)
	barReturn := bar.Body.Statements[0].(*ast.ReturnStatement)
	if _, ok := barReturn.Value.(*ast.ErrExpression); !ok {
		t.Fatalf("Bar return is not ErrExpression. got=%T", barReturn.Value)
	}
}

func TestParseTryExpression(t *testing.T) {
	input := `
fn UseResult() Result[int, IOError] {
	let value := try Calculate()
	return Ok(value)
}

`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[0].(*ast.LetStatement)
	if _, ok := letStmt.Value.(*ast.TryExpression); !ok {
		t.Fatalf("let value is not TryExpression. got=%T", letStmt.Value)
	}
}

func TestParseTryCoversFollowingArithmeticExpression(t *testing.T) {
	p := New(lexer.New(`fn Add(left: int, right: int) Result[int, ArithmeticError] {
	let value := try left + right
	return Ok(value)
}`))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	letStmt := program.Statements[0].(*ast.FunctionDeclaration).Body.Statements[0].(*ast.LetStatement)
	tryExpr, ok := letStmt.Value.(*ast.TryExpression)
	if !ok {
		t.Fatalf("initializer is %T, want TryExpression", letStmt.Value)
	}
	if infix, ok := tryExpr.Expression.(*ast.InfixExpression); !ok || infix.Operator != "+" {
		t.Fatalf("try operand is %#v, want complete addition", tryExpr.Expression)
	}
}

func TestParseTryExpressionHandlers(t *testing.T) {
	input := `
fn UseResult() Result[int, IOError] {
	let value := try Calculate() {
		Err(IOError.InvalidValue) => 0
		Err(error) => return Err(error)
	}
	return Ok(value)
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[0].(*ast.LetStatement)
	tryExpr, ok := letStmt.Value.(*ast.TryExpression)
	if !ok {
		t.Fatalf("let value is not TryExpression. got=%T", letStmt.Value)
	}
	if len(tryExpr.Handlers) != 2 {
		t.Fatalf("wrong handler count. got=%d want=2", len(tryExpr.Handlers))
	}
	if tryExpr.Handlers[0].Body == nil {
		t.Fatal("first handler should have expression body")
	}
	if tryExpr.Handlers[1].ReturnBody == nil {
		t.Fatal("second handler should have return body")
	}
}

// TestParseObsoleteTryMatchWrapperRetainsHandlers verifies that the removed
// wrapper is rejected while its inner handlers remain available to tooling.
// Rules: rules/errors/errorhandling.md — §15.2 "No nested match wrapper syntax";
// rules/compiler/parser_recovery.md — "Recovery goals".
func TestParseObsoleteTryMatchWrapperRetainsHandlers(t *testing.T) {
	path := "../../testdata/parser/obsolete_try_match_wrapper_invalid.sec"
	input, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	l := lexer.NewWithFile(string(input), path)
	p := New(l)
	program := p.ParseProgram()
	diagnosticsFound := p.Diagnostics()
	if len(diagnosticsFound) != 1 || diagnosticsFound[0].ID != diagnostics.ParserLegacyTryMatchWrapper ||
		diagnosticsFound[0].Primary.Type != lexer.MATCH || !strings.Contains(diagnosticsFound[0].Message, "remove the nested match") ||
		!strings.Contains(diagnosticsFound[0].Help, "Err(error) =>") {
		t.Fatalf("wrapper diagnostics = %+v", diagnosticsFound)
	}
	if len(program.Statements) != 3 {
		t.Fatalf("recovery lost a later declaration: %#v", program.Statements)
	}

	fn := program.Statements[1].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[0].(*ast.LetStatement)
	tryExpr, ok := letStmt.Value.(*ast.TryExpression)
	if !ok {
		t.Fatalf("let value is not TryExpression. got=%T", letStmt.Value)
	}
	if len(tryExpr.Handlers) != 2 {
		t.Fatalf("wrong handler count. got=%d want=2", len(tryExpr.Handlers))
	}
	if tryExpr.Handlers[0].Body == nil {
		t.Fatal("first handler should have expression body")
	}
	if tryExpr.Handlers[1].ReturnBody == nil {
		t.Fatal("second handler should have return body")
	}
}

func TestParseTryExpressionHandlerAllowsTrailingComment(t *testing.T) {
	path := "../../testdata/parser/try_handler_comment_valid.sec"
	input, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	l := lexer.NewWithFile(string(input), path)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[1].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[0].(*ast.LetStatement)
	tryExpr, ok := letStmt.Value.(*ast.TryExpression)
	if !ok {
		t.Fatalf("let value is not TryExpression. got=%T", letStmt.Value)
	}
	if len(tryExpr.Handlers) != 2 {
		t.Fatalf("wrong handler count. got=%d want=2", len(tryExpr.Handlers))
	}
}

func TestParseTryHandlerBlockMissingClosingBraceRecovery(t *testing.T) {
	input := `
fn MissingClosingBrace() Speed {
	let speed := try ReadSpeed() {
		Err(error) => Speed(0)

	return speed
}
`

	l := lexer.New(input)
	p := New(l)

	program := p.ParseProgram()

	expected := []string{
		`expected '}' after try handler block before "return" at 6:2`,
	}

	if len(p.Errors()) != len(expected) {
		t.Fatalf("wrong parser error count. got=%d want=%d errors=%v", len(p.Errors()), len(expected), p.Errors())
	}
	for i, want := range expected {
		if p.Errors()[i] != want {
			t.Fatalf("wrong parser error %d. got=%q want=%q", i, p.Errors()[i], want)
		}
	}

	if len(program.Statements) != 1 {
		t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
	}
	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 2 {
		t.Fatalf("wrong function body statement count. got=%d want=2", len(fn.Body.Statements))
	}
	if _, ok := fn.Body.Statements[1].(*ast.ReturnStatement); !ok {
		t.Fatalf("second function body statement is not ReturnStatement. got=%T", fn.Body.Statements[1])
	}
}

func TestParseIfElseIfElseStatement(t *testing.T) {
	input := `
fn Grade(score: int) int {
	let mut result := 0
	if score >= 90 {
		result = 1
	} else if score >= 80 {
		result = 2
	} else {
		result = 3
	}
	return result
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	ifStmt, ok := fn.Body.Statements[1].(*ast.IfStatement)
	if !ok {
		t.Fatalf("statement is not IfStatement. got=%T", fn.Body.Statements[1])
	}
	if len(ifStmt.Consequence.Statements) != 1 {
		t.Fatalf("wrong then statement count. got=%d want=1", len(ifStmt.Consequence.Statements))
	}
	if ifStmt.Alternative == nil || len(ifStmt.Alternative.Statements) != 1 {
		t.Fatalf("expected else-if alternative")
	}
	if _, ok := ifStmt.Alternative.Statements[0].(*ast.IfStatement); !ok {
		t.Fatalf("else-if alternative is not IfStatement. got=%T", ifStmt.Alternative.Statements[0])
	}
}

func TestParseIfRangeMembershipCondition(t *testing.T) {
	input := `
fn Test(score: int) void {
	if score in 80..<100 {
	}
	return
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	ifStmt := fn.Body.Statements[0].(*ast.IfStatement)
	condition, ok := ifStmt.Condition.(*ast.InfixExpression)
	if !ok {
		t.Fatalf("condition is not InfixExpression. got=%T", ifStmt.Condition)
	}
	if condition.Operator != "in" {
		t.Fatalf("wrong operator. got=%q want=in", condition.Operator)
	}
	rangeExpr, ok := condition.Right.(*ast.RangeExpression)
	if !ok {
		t.Fatalf("right side is not RangeExpression. got=%T", condition.Right)
	}
	if !rangeExpr.Exclusive {
		t.Fatal("range should be exclusive")
	}
}

func TestParseContextualNotInMembership(t *testing.T) {
	input, err := os.ReadFile("../../testdata/sema/in_not_in.sec")
	if err != nil {
		t.Fatal(err)
	}

	p := New(lexer.New(string(input)))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[1].(*ast.FunctionDeclaration)
	var condition ast.Expression
	for _, statement := range fn.Body.Statements {
		if branch, ok := statement.(*ast.IfStatement); ok {
			if membership, ok := branch.Condition.(*ast.InfixExpression); ok && membership.Operator == "not in" {
				condition = branch.Condition
			}
		}
	}
	membership, ok := condition.(*ast.InfixExpression)
	if !ok {
		t.Fatalf("condition is not InfixExpression. got=%T", condition)
	}
	if membership.Operator != "not in" || membership.Token.Lexeme != "not" {
		t.Fatalf("wrong contextual membership operator: %+v", membership)
	}
}

func TestNotRemainsIdentifierOutsideMembership(t *testing.T) {
	input := `
fn Select(not: bool, value: int, values: int[]) bool {
	return not || value not in values
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	logical := fn.Body.Statements[0].(*ast.ReturnStatement).Value.(*ast.InfixExpression)
	identifier, ok := logical.Left.(*ast.Identifier)
	if !ok || identifier.Value != "not" {
		t.Fatalf("standalone not did not remain an identifier: %+v", logical.Left)
	}
	if membership, ok := logical.Right.(*ast.InfixExpression); !ok || membership.Operator != "not in" {
		t.Fatalf("right side did not parse as not-in membership: %+v", logical.Right)
	}
}

func TestParseIfOptionNoneConditionAsExhaustiveMatch(t *testing.T) {
	input := `
fn Test(value: Option[uint]) void {
	if value is None {
		return
	}
	if value is not None {
		return
	}
}
`
	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	ifStmt := fn.Body.Statements[0].(*ast.IfStatement)
	condition, ok := ifStmt.Condition.(*ast.MatchExpression)
	if !ok {
		t.Fatalf("condition is not MatchExpression. got=%T", ifStmt.Condition)
	}
	if len(condition.Arms) != 2 || condition.Arms[0].Pattern.Name != "None" || condition.Arms[1].Pattern.Kind != ast.MatchPatternCatchAll {
		t.Fatalf("wrong Option absence match: %+v", condition.Arms)
	}
	negated := fn.Body.Statements[1].(*ast.IfStatement).Condition.(*ast.MatchExpression)
	if negated.Arms[0].Body.(*ast.BooleanLiteral).Value || !negated.Arms[1].Body.(*ast.BooleanLiteral).Value {
		t.Fatalf("is not None did not invert match results: %+v", negated.Arms)
	}
}

func TestParseIfMissingConditionReportsOneError(t *testing.T) {
	input := `
fn MissingCondition() void {
	if {
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()

	expected := []string{
		"if statement missing condition at 3:5",
	}
	if len(p.Errors()) != len(expected) {
		t.Fatalf("wrong parser error count. got=%d want=%d errors=%v", len(p.Errors()), len(expected), p.Errors())
	}
	for i, want := range expected {
		if p.Errors()[i] != want {
			t.Fatalf("wrong parser error %d. got=%q want=%q", i, p.Errors()[i], want)
		}
	}

	if len(program.Statements) != 1 {
		t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
	}
	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 1 {
		t.Fatalf("wrong function body count. got=%d want=1", len(fn.Body.Statements))
	}
	ifStmt := fn.Body.Statements[0].(*ast.IfStatement)
	if invalid, ok := ifStmt.Condition.(*ast.InvalidExpression); !ok || invalid.Recovery == nil {
		t.Fatalf("condition should be an InvalidExpression after recovery, got=%#v", ifStmt.Condition)
	}
}

func TestParseInvalidIfFormsReportOneError(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name: "missing condition",
			input: `
fn MissingCondition() void {
	if {
	}
}
`,
			expected: "if statement missing condition at 3:5",
		},
		{
			name: "missing block",
			input: `
fn MissingBlock(value: bool) void {
	if value
}
`,
			expected: "expected '{' after if condition at 4:1",
		},
		{
			name: "missing closing brace",
			input: `
fn MissingClosingBrace(value: bool) void {
	if value {
}
`,
			expected: "unterminated function body",
		},
		{
			name: "else without if",
			input: `
fn ElseWithoutIf() void {
	else {
	}
}
`,
			expected: "else without matching if at 3:2",
		},
		{
			name: "else if without condition",
			input: `
fn ElseIfWithoutCondition(value: bool) void {
	if value {
	} else if {
	}
}
`,
			expected: "if statement missing condition at 4:12",
		},
		{
			name: "statement without braces",
			input: `
fn StatementWithoutBraces(value: bool) void {
	if value
		return
}
`,
			expected: "expected '{' after if condition at 4:3",
		},
		{
			name: "duplicate else",
			input: `
fn DuplicateElse(value: bool) void {
	if value {
	} else {
	} else {
	}
}
`,
			expected: "else without matching if at 5:4",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := lexer.New(tt.input)
			p := New(l)
			p.ParseProgram()

			if len(p.Errors()) != 1 {
				t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
			}
			if p.Errors()[0] != tt.expected {
				t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], tt.expected)
			}
		})
	}
}

func TestParseCallExpressionStatement(t *testing.T) {
	input := `
fn ScopeTest(value: bool) void {
	if value {
		let local: int := 10
	}

	println(local)
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 2 {
		t.Fatalf("wrong statement count. got=%d want=2", len(fn.Body.Statements))
	}
	if _, ok := fn.Body.Statements[1].(*ast.ExpressionStatement); !ok {
		t.Fatalf("second statement is not ExpressionStatement. got=%T", fn.Body.Statements[1])
	}
}

// rules/declarations/static.md section 6: immutable impl let is canonical
// associated-value syntax and mutable let is retained for a Sema diagnostic.
func TestParseImplAssociatedLets(t *testing.T) {
	input := `
impl Vehicle {
	let x := 1
	let mut shared := 2
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	impl, ok := program.Statements[0].(*ast.ImplStatement)
	if !ok {
		t.Fatalf("statement 0 is not ImplStatement. got=%T", program.Statements[0])
	}
	if len(impl.Members) != 2 {
		t.Fatalf("wrong impl member count. got=%d want=2", len(impl.Members))
	}
	immutable, ok := impl.Members[0].(*ast.LetStatement)
	if !ok || immutable.Static || immutable.Mutable || immutable.Name.Value != "x" {
		t.Fatalf("first impl member is not canonical immutable let: %#v", impl.Members[0])
	}
	mutable, ok := impl.Members[1].(*ast.LetStatement)
	if !ok || mutable.Static || !mutable.Mutable || mutable.Name.Value != "shared" {
		t.Fatalf("second impl member is not retained mutable let: %#v", impl.Members[1])
	}
}

// `free` is a parameterless lifecycle member of an impl. Malformed forms,
// top-level free, and member access `value.free` keep focused recovery.
//
// Rules:
//   - rules/declarations/impl.md — §19 "`free`"
//   - rules/foundations/grammar.md — FreeDeclaration
//   - rules/memory/destruction.md — §15.2 "Lifecycle status"
func TestParseImplFreeDeclaration(t *testing.T) {
	input := `
impl File {
	free {
		Close()
	}

	fn Done() void {
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	impl, ok := program.Statements[0].(*ast.ImplStatement)
	if !ok {
		t.Fatalf("statement 0 is not ImplStatement. got=%T", program.Statements[0])
	}
	if len(impl.Members) != 2 {
		t.Fatalf("wrong impl member count. got=%d want=2", len(impl.Members))
	}
	free, ok := impl.Members[0].(*ast.FreeDeclaration)
	if !ok || free.Body == nil || len(free.Body.Statements) != 1 {
		t.Fatalf("impl member 0 is not a FreeDeclaration with its body. got=%#v", impl.Members[0])
	}
	if _, ok := impl.Members[1].(*ast.FunctionDeclaration); !ok {
		t.Fatalf("impl member 1 should be a function declaration. got=%T", impl.Members[1])
	}

	for _, test := range []struct {
		name  string
		input string
		want  string
	}{
		{name: "parameters", input: "impl File {\n\tfree() {\n\t}\n\n\tfn Done() void {\n\t}\n}\n", want: "free declarations take no parameters or return type; write free { ... }"},
		{name: "top level", input: "free {\n}\n", want: "free is a lifecycle member and is only valid inside an impl block"},
		{name: "member access", input: "fn Use(file: File) void {\n\tfile.free()\n}\n", want: "free is a lifecycle member and cannot be called or accessed at 2:7"},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := New(lexer.New(test.input))
			program := p.ParseProgram()
			message := strings.Join(p.Errors(), "\n")
			switch statement := program.Statements[0].(type) {
			case *ast.InvalidStatement:
				message = statement.Message
			case *ast.ImplStatement:
				invalid, ok := statement.Members[0].(*ast.InvalidMember)
				if !ok {
					t.Fatalf("malformed free is not retained as InvalidMember: %T", statement.Members[0])
				}
				if _, ok := statement.Members[1].(*ast.FunctionDeclaration); !ok {
					t.Fatalf("recovery lost the following method: %T", statement.Members[1])
				}
				message = invalid.Message
			}
			if !strings.Contains(message, test.want) {
				t.Fatalf("message = %q, want %q", message, test.want)
			}
		})
	}
}

func TestParsePropertySetterMissingValueParameter(t *testing.T) {
	input := `
impl Vehicle {
	property Gustaf: Speed {
		set {
		}
	}
}
`

	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()

	expected := "setter for Gustaf must declare value parameter at 4:7"
	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
	}
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}
}

func TestParseInvalidPropertyDeclarationRecovery(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name: "missing colon after property name",
			input: `
impl Vehicle {
	property NoType {
		get {
			return _speed
		}
	}
}
`,
			expected: "expected ':' after property name NoType at 3:18",
		},
		{
			name: "missing property name",
			input: `
impl Vehicle {
	property {
	}
}
`,
			expected: "property declaration missing name at 3:11",
		},
		{
			name: "missing property type",
			input: `
impl Vehicle {
	property Name: {
	}
}
`,
			expected: "property Name missing type after ':' at 3:17",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := lexer.New(tt.input)
			p := New(l)
			p.ParseProgram()

			if len(p.Errors()) != 1 {
				t.Fatalf("wrong parser error count. got=%d want=1 errors=%v", len(p.Errors()), p.Errors())
			}
			if p.Errors()[0] != tt.expected {
				t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], tt.expected)
			}
		})
	}
}

func TestParseUnitsInvalidFixtureRecovery(t *testing.T) {
	input, err := os.ReadFile("../../testdata/units_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}

	l := lexer.New(string(input))
	p := New(l)
	p.ParseProgram()

	if len(p.Errors()) == 0 {
		t.Fatal("expected units_invalid.sec to produce parser errors")
	}
	if p.Errors()[0] != `unit InvalidCategory category must be physical, currency, information, ratio, or other, got "experimental" at 271:30` {
		t.Fatalf("wrong first parser error. got=%q errors=%v", p.Errors()[0], p.Errors())
	}
}

func TestParsePropertiesInvalidFixtureRecovery(t *testing.T) {
	input, err := os.ReadFile("../../testdata/properties_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}

	l := lexer.New(string(input))
	p := New(l)
	p.ParseProgram()

	if len(p.Errors()) == 0 {
		t.Fatal("expected properties_invalid.sec to produce parser errors")
	}
	for _, err := range p.Errors() {
		if strings.Contains(err, `unexpected token "}"`) {
			t.Fatalf("unexpected cascading parser error: %q errors=%v", err, p.Errors())
		}
	}
}

func TestParseStructLiteralAndMemberAccess(t *testing.T) {
	input := `
let speed := Speed(10)
let vehicle := Vehicle{ _speed: speed }
let current := vehicle._speed
vehicle.TopSpeed = speed
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 4 {
		t.Fatalf("wrong statement count. got=%d want=4", len(program.Statements))
	}

	letStmt := program.Statements[1].(*ast.LetStatement)
	lit, ok := letStmt.Value.(*ast.StructLiteral)
	if !ok {
		t.Fatalf("expected StructLiteral, got=%T", letStmt.Value)
	}
	if lit.Type.Name != "Vehicle" || len(lit.Fields) != 1 {
		t.Fatalf("wrong struct literal: %+v", lit)
	}

	memberLet := program.Statements[2].(*ast.LetStatement)
	if _, ok := memberLet.Value.(*ast.MemberExpression); !ok {
		t.Fatalf("expected MemberExpression, got=%T", memberLet.Value)
	}

	assign := program.Statements[3].(*ast.AssignmentStatement)
	if assign.Target.String() != "vehicle.TopSpeed" {
		t.Fatalf("wrong assignment target. got=%q", assign.Target.String())
	}
}

func TestParseStructLiteralWithTrailingFieldComments(t *testing.T) {
	input := `
type Config struct {
	Polynomial: uint32,
	InitialValue: uint32,
	Enabled: bool,
}

fn Build() Config {
	return Config {
		// The first field may also have a leading comment.
		Polynomial: 0xED888320, // trailing comment after comma
		InitialValue: 0xFFFFFFFF // line layout remains a valid separator
		Enabled: true,
	}
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[1].(*ast.FunctionDeclaration)
	literal := fn.Body.Statements[0].(*ast.ReturnStatement).Value.(*ast.StructLiteral)
	if len(literal.Fields) != 3 {
		t.Fatalf("struct literal fields = %d, want 3", len(literal.Fields))
	}
	for index, want := range []string{"Polynomial", "InitialValue", "Enabled"} {
		if literal.Fields[index].Name == nil || literal.Fields[index].Name.Value != want {
			t.Fatalf("field %d = %#v, want %s", index, literal.Fields[index], want)
		}
	}
}

func TestParseExplicitTypeDefault(t *testing.T) {
	p := New(lexer.New(`type Port int range 1..65535 default 8080`))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	declaration, ok := program.Statements[0].(*ast.TypeDeclStatement)
	if !ok || declaration.Default == nil || declaration.Default.String() != "8080" {
		t.Fatalf("explicit default was not retained: %#v", program.Statements[0])
	}
}

func TestParseUnaryPlusAndCanonicalExpressionStarts(t *testing.T) {
	input := `module main

type Port int range +1..65535 default +8080

fn Value() int {
    return +1
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	decl := program.Statements[1].(*ast.TypeDeclStatement)
	assertPrefixExpression(t, decl.Default, "+", "8080")
	fn := program.Statements[2].(*ast.FunctionDeclaration)
	ret := fn.Body.Statements[0].(*ast.ReturnStatement)
	assertPrefixExpression(t, ret.Value, "+", "1")

	for _, tokenType := range []lexer.TokenType{
		lexer.IDENT, lexer.SELF, lexer.INT, lexer.FLOAT, lexer.STRING, lexer.CHAR,
		lexer.INTERPSTRING, lexer.TRUE, lexer.FALSE, lexer.PLUS, lexer.MINUS,
		lexer.NOT, lexer.BIT_NOT, lexer.TRY, lexer.SPAWN, lexer.AWAIT, lexer.MATCH,
		lexer.FN, lexer.CAPTURE, lexer.AT, lexer.LBRACKET, lexer.REF, lexer.LPAREN,
	} {
		if !p.isExpressionStart(tokenType) {
			t.Errorf("prefix token %q is missing from expression-start classification", tokenType)
		}
	}
}

func TestParseTryThenMultilineStructLiteralWithoutCommas(t *testing.T) {
	input := `
fn NewWithFile(input: string, file: string) Result[Lexer, AllocationError] {
    let runes := try input.ToRuneArray()

    return Ok(Lexer {
        input: runes
        file: file
        pos: 0
        line: 1
        column: 1
    })
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[0].(*ast.LetStatement)
	if _, ok := letStmt.Value.(*ast.TryExpression); !ok {
		t.Fatalf("let value is not TryExpression. got=%T", letStmt.Value)
	}
	returnStmt := fn.Body.Statements[1].(*ast.ReturnStatement)
	okExpr := returnStmt.Value.(*ast.OkExpression)
	literal, ok := okExpr.Value.(*ast.StructLiteral)
	if !ok {
		t.Fatalf("Ok value is not StructLiteral. got=%T", okExpr.Value)
	}
	if len(literal.Fields) != 5 {
		t.Fatalf("struct literal field count = %d, want 5", len(literal.Fields))
	}
}

func TestParseTryCallWithStructLiteralArgumentAndFollowingHandlers(t *testing.T) {
	input := `
fn AppendDiagnostic(diagnostics: Diagnostic[]) Result[Diagnostic[], CollectionError] {
    return try diagnostics.Append(Diagnostic {
        ID: "L1002",
        Message: "unexpected byte-order mark",
    }) {
        Err(error) => return Err(error)
    }
}
`

	p := New(lexer.NewWithFile(input, "try-struct-argument.sec"))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	tryExpr := fn.Body.Statements[0].(*ast.ReturnStatement).Value.(*ast.TryExpression)
	call, ok := tryExpr.Expression.(*ast.CallExpression)
	if !ok {
		t.Fatalf("try operand is %T, want CallExpression", tryExpr.Expression)
	}
	if len(call.Arguments) != 1 {
		t.Fatalf("call arguments = %d, want 1", len(call.Arguments))
	}
	literal, ok := call.Arguments[0].(*ast.StructLiteral)
	if !ok || literal.Type.Name != "Diagnostic" || len(literal.Fields) != 2 {
		t.Fatalf("call argument = %#v, want Diagnostic struct literal", call.Arguments[0])
	}
	if len(tryExpr.Handlers) != 1 {
		t.Fatalf("try handlers = %d, want 1", len(tryExpr.Handlers))
	}
}

func TestParseTryCallStatementWithFollowingHandlers(t *testing.T) {
	input := `
fn Process(header: Header) void {
    try RoutePacket(header) {
        Err(IpError.InvalidVersion) => {
            return
        }
        Err(error) => {
            return
        }
    }
}
`

	p := New(lexer.NewWithFile(input, "try-call-statement.sec"))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	statement := fn.Body.Statements[0].(*ast.ExpressionStatement)
	tryExpr, ok := statement.Expression.(*ast.TryExpression)
	if !ok || len(tryExpr.Handlers) != 2 {
		t.Fatalf("statement expression = %#v, want try with two handlers", statement.Expression)
	}
	if _, ok := tryExpr.Expression.(*ast.CallExpression); !ok {
		t.Fatalf("try operand is %T, want CallExpression", tryExpr.Expression)
	}
	for index, handler := range tryExpr.Handlers {
		if handler.BlockBody == nil || len(handler.BlockBody.Statements) != 1 {
			t.Fatalf("handler %d block = %#v, want one statement", index, handler.BlockBody)
		}
		if _, ok := handler.BlockBody.Statements[0].(*ast.ReturnStatement); !ok {
			t.Fatalf("handler %d statement is %T, want ReturnStatement", index, handler.BlockBody.Statements[0])
		}
	}
}

func TestParseNakedTryAppendWithStructLiteralArgument(t *testing.T) {
	input := `
fn AppendDiagnostic(diagnostics: Diagnostic[]) Result[void, CollectionError] {
    try diagnostics.Append(Diagnostic {
        ID: "L1002",
        Message: "unexpected byte-order mark",
    })
}
`

	p := New(lexer.NewWithFile(input, "naked-try-struct-argument.sec"))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	statement := fn.Body.Statements[0].(*ast.ExpressionStatement)
	tryExpr, ok := statement.Expression.(*ast.TryExpression)
	if !ok {
		t.Fatalf("expression is %T, want TryExpression", statement.Expression)
	}
	call, ok := tryExpr.Expression.(*ast.CallExpression)
	if !ok || len(call.Arguments) != 1 {
		t.Fatalf("try operand = %#v, want one-argument call", tryExpr.Expression)
	}
	if _, ok := call.Arguments[0].(*ast.StructLiteral); !ok {
		t.Fatalf("call argument is %T, want StructLiteral", call.Arguments[0])
	}
}

// The legacy compact variant form is rejected with P2023 while its variants
// are retained for recovery.
//
// Rules:
//   - rules/foundations/grammar.md — "Legacy assigned and compact variant forms"
func TestParseTypeDeclWithStructAndLegacyVariants(t *testing.T) {
	input := `
type FileReader struct { handle: void }
type IOError = FileNotFound AccessDenied InvalidValue
`

	l := lexer.New(input)
	p := New(l)

	program := p.ParseProgram()
	expectSingleParserDiagnostic(t, p, diagnostics.ParserLegacyAssignedType, "declare the alternatives with enum or union")

	if len(program.Statements) != 2 {
		t.Fatalf("wrong statement count. got=%d want=2", len(program.Statements))
	}

	typeDecl, ok := program.Statements[0].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement 0 is not TypeDeclStatement. got=%T", program.Statements[0])
	}

	if typeDecl.Name.Value != "FileReader" {
		t.Fatalf("wrong type name. got=%q want=%q", typeDecl.Name.Value, "FileReader")
	}

	if typeDecl.StructType == nil {
		t.Fatal("expected StructType for FileReader")
	}

	if len(typeDecl.StructType.Fields) != 1 {
		t.Fatalf("wrong struct field count. got=%d want=1", len(typeDecl.StructType.Fields))
	}

	if typeDecl.StructType.Fields[0].Name.Value != "handle" {
		t.Fatalf("wrong struct field name. got=%q want=%q", typeDecl.StructType.Fields[0].Name.Value, "handle")
	}

	if typeDecl.StructType.Fields[0].Type.Name != "void" {
		t.Fatalf("wrong struct field type. got=%q want=%q", typeDecl.StructType.Fields[0].Type.Name, "void")
	}

	typeDecl, ok = program.Statements[1].(*ast.TypeDeclStatement)
	if !ok {
		t.Fatalf("statement 1 is not TypeDeclStatement. got=%T", program.Statements[1])
	}

	if typeDecl.Name.Value != "IOError" {
		t.Fatalf("wrong type name. got=%q want=%q", typeDecl.Name.Value, "IOError")
	}

	if typeDecl.AssignedType != nil {
		t.Fatalf("expected AssignedType to be nil for variant type, got=%T", typeDecl.AssignedType)
	}

	if len(typeDecl.Variants) != 3 {
		t.Fatalf("wrong variant count. got=%d want=3", len(typeDecl.Variants))
	}

	if typeDecl.Variants[0].Value != "FileNotFound" || typeDecl.Variants[1].Value != "AccessDenied" || typeDecl.Variants[2].Value != "InvalidValue" {
		t.Fatalf("wrong variant names. got=%v", []string{typeDecl.Variants[0].Value, typeDecl.Variants[1].Value, typeDecl.Variants[2].Value})
	}
}

func TestParseTypesFile(t *testing.T) {
	data, err := os.ReadFile("../../testdata/types.sec")
	if err != nil {
		t.Fatal(err)
	}

	l := lexer.New(string(data))
	p := New(l)

	program := p.ParseProgram()

	expectedErrors := []string{}
	if len(p.Errors()) != len(expectedErrors) {
		t.Fatalf("wrong parser error count. got=%d want=%d errors=%v", len(p.Errors()), len(expectedErrors), p.Errors())
	}
	for i, expected := range expectedErrors {
		if p.Errors()[i] != expected {
			t.Fatalf("wrong parser error %d. got=%q want=%q", i, p.Errors()[i], expected)
		}
	}

	if len(program.Statements) != 44 {
		t.Fatalf("expected 44 statements, got %d", len(program.Statements))
	}
}

func TestParseSwitchStatement(t *testing.T) {
	input := `
fn Test(value: int) void {
	switch value {
	case < 0:
		return
	case 0, 1, 2..<10:
		fallthrough
	default:
		return
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	switchStmt, ok := fn.Body.Statements[0].(*ast.SwitchStatement)
	if !ok {
		t.Fatalf("statement is not SwitchStatement. got=%T", fn.Body.Statements[0])
	}
	if switchStmt.Subject == nil {
		t.Fatal("expected switch subject")
	}
	if len(switchStmt.Cases) != 2 {
		t.Fatalf("wrong case count. got=%d want=2", len(switchStmt.Cases))
	}
	if len(switchStmt.Cases[0].Items) != 1 {
		t.Fatalf("wrong first case item count. got=%d want=1", len(switchStmt.Cases[0].Items))
	}
	if _, ok := switchStmt.Cases[0].Items[0].(*ast.SwitchRelationalCase); !ok {
		t.Fatalf("first case item is not SwitchRelationalCase. got=%T", switchStmt.Cases[0].Items[0])
	}
	if len(switchStmt.Cases[1].Items) != 3 {
		t.Fatalf("wrong second case item count. got=%d want=3", len(switchStmt.Cases[1].Items))
	}
	if _, ok := switchStmt.Cases[1].Items[2].(*ast.SwitchRangeCase); !ok {
		t.Fatalf("third second-case item is not SwitchRangeCase. got=%T", switchStmt.Cases[1].Items[2])
	}
	if switchStmt.Default == nil {
		t.Fatal("expected default clause")
	}
}

func TestSwitchCaseLogicalOrSuggestsComma(t *testing.T) {
	input := `
fn Test(value: int) void {
	switch value {
	case 1 || 2:
		return
	default:
		return
	}
}
`

	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()

	expected := "use ',' between switch case values; '||' creates a boolean expression at 4:9"
	if len(p.Errors()) != 1 || p.Errors()[0] != expected {
		t.Fatalf("parser errors = %#v, want %#v", p.Errors(), []string{expected})
	}
}

func TestParseSubjectlessSwitchStatement(t *testing.T) {
	input := `
fn Test(value: int) void {
	switch {
	case value < 0:
		return
	default:
		return
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	switchStmt, ok := fn.Body.Statements[0].(*ast.SwitchStatement)
	if !ok {
		t.Fatalf("statement is not SwitchStatement. got=%T", fn.Body.Statements[0])
	}
	if switchStmt.Subject != nil {
		t.Fatalf("expected subjectless switch, got=%T", switchStmt.Subject)
	}
	if len(switchStmt.Cases) != 1 || switchStmt.Default == nil {
		t.Fatalf("wrong switch clauses. cases=%d default=%v", len(switchStmt.Cases), switchStmt.Default != nil)
	}
}

func TestParseSelectStatement(t *testing.T) {
	input := `
fn Test(rx: Receiver[int], tx: Sender[int], task: Task[int]) void {
	select {
		value := rx.Receive() => {
			discard value
		}
		tx.Send(1) => {
		}
		result := await task => {
			discard result
		}
		after 10 => {
		}
		default => {
		}
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	selectStmt, ok := fn.Body.Statements[0].(*ast.SelectStatement)
	if !ok {
		t.Fatalf("statement is not SelectStatement. got=%T", fn.Body.Statements[0])
	}
	if len(selectStmt.Branches) != 5 {
		t.Fatalf("wrong select branch count. got=%d want=5", len(selectStmt.Branches))
	}
	if selectStmt.Branches[0].Kind != ast.SelectOperationBranch || selectStmt.Branches[0].Binding == nil || selectStmt.Branches[0].Binding.Value != "value" {
		t.Fatalf("wrong receive branch: %+v", selectStmt.Branches[0])
	}
	if selectStmt.Branches[1].Kind != ast.SelectOperationBranch || selectStmt.Branches[1].Binding != nil {
		t.Fatalf("wrong send branch: %+v", selectStmt.Branches[1])
	}
	if selectStmt.Branches[2].Kind != ast.SelectOperationBranch || selectStmt.Branches[2].Binding == nil || selectStmt.Branches[2].Binding.Value != "result" {
		t.Fatalf("wrong await branch: %+v", selectStmt.Branches[2])
	}
	if selectStmt.Branches[3].Kind != ast.SelectTimeoutBranch {
		t.Fatalf("wrong timeout branch: %+v", selectStmt.Branches[3])
	}
	if selectStmt.Branches[4].Kind != ast.SelectDefaultBranch {
		t.Fatalf("wrong default branch: %+v", selectStmt.Branches[4])
	}
}

func TestParseUnsafeAsmStatement(t *testing.T) {
	input := `
fn Test() void {
	unsafe {
		asm "nop"
		asm("ret")
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	unsafeStmt, ok := fn.Body.Statements[0].(*ast.UnsafeStatement)
	if !ok {
		t.Fatalf("statement is not UnsafeStatement. got=%T", fn.Body.Statements[0])
	}
	if unsafeStmt.Body == nil || len(unsafeStmt.Body.Statements) != 2 {
		t.Fatalf("wrong unsafe body. got=%#v", unsafeStmt.Body)
	}
	first, ok := unsafeStmt.Body.Statements[0].(*ast.AsmStatement)
	if !ok {
		t.Fatalf("first unsafe body statement is not AsmStatement. got=%T", unsafeStmt.Body.Statements[0])
	}
	if first.Template == nil || first.Template.Value != "nop" {
		t.Fatalf("wrong first asm template. got=%#v", first.Template)
	}
	second, ok := unsafeStmt.Body.Statements[1].(*ast.AsmStatement)
	if !ok {
		t.Fatalf("second unsafe body statement is not AsmStatement. got=%T", unsafeStmt.Body.Statements[1])
	}
	if second.Template == nil || second.Template.Value != "ret" {
		t.Fatalf("wrong second asm template. got=%#v", second.Template)
	}
}

func TestParseInlineAsmBlock(t *testing.T) {
	input := `
fn _sysWrite(fd: int64, ptr: ref byte, len: int64) int64 {
	unsafe {
		asm {
			"syscall"
			inputs: rax(1), rdi(fd), rsi(ptr), rdx(len)
			outputs: rax
		}
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if !fn.Parameters[1].Type.Ref {
		t.Fatal("ptr parameter should be ref")
	}
	if fn.Parameters[1].Name.Value != "ptr" || fn.Parameters[1].Type.Name != "byte" {
		t.Fatalf("wrong ref parameter. got=%s: %s", fn.Parameters[1].Name.Value, fn.Parameters[1].Type.Name)
	}
	unsafeStmt := fn.Body.Statements[0].(*ast.UnsafeStatement)
	asmStmt := unsafeStmt.Body.Statements[0].(*ast.AsmStatement)
	if asmStmt.Block == nil {
		t.Fatal("expected asm block")
	}
	if asmStmt.Block.Template == nil || asmStmt.Block.Template.Value != "syscall" {
		t.Fatalf("wrong asm template. got=%#v", asmStmt.Block.Template)
	}
	if len(asmStmt.Block.Inputs) != 4 {
		t.Fatalf("wrong input count. got=%d want=4", len(asmStmt.Block.Inputs))
	}
	if len(asmStmt.Block.Outputs) != 1 || asmStmt.Block.Outputs[0].Register != "rax" {
		t.Fatalf("wrong outputs. got=%#v", asmStmt.Block.Outputs)
	}
}

func TestParseUnsafeFunctionWithAsmNamedOutputAndClobbers(t *testing.T) {
	input := `
unsafe fn _rawSyscall3(number: uint, arg1: uint, arg2: uint, arg3: uint) int {
	asm {
		"syscall"

		inputs:
			rax(number)
			rdi(arg1)
			rsi(arg2)
			rdx(arg3)

		outputs:
			rax(result: int)

		clobbers:
			rcx
			r11
			memory
	}

	return result
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if !fn.Unsafe {
		t.Fatal("function should be unsafe")
	}
	asmStmt := fn.Body.Statements[0].(*ast.AsmStatement)
	if len(asmStmt.Block.Inputs) != 4 {
		t.Fatalf("wrong input count. got=%d want=4", len(asmStmt.Block.Inputs))
	}
	if len(asmStmt.Block.Outputs) != 1 || asmStmt.Block.Outputs[0].Register != "rax" || asmStmt.Block.Outputs[0].Name != "result" {
		t.Fatalf("wrong outputs. got=%#v", asmStmt.Block.Outputs)
	}
	if len(asmStmt.Block.Clobbers) != 3 || asmStmt.Block.Clobbers[2] != "memory" {
		t.Fatalf("wrong clobbers. got=%#v", asmStmt.Block.Clobbers)
	}
}

func TestParseExternFunctionDeclaration(t *testing.T) {
	input := `
extern "C" fn write(fd: int32, buffer: RawPtr[byte], length: uint) int64

fn Use(value: ref mut int) void {
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 2 {
		t.Fatalf("wrong statement count. got=%d want=2", len(program.Statements))
	}

	externFn := program.Statements[0].(*ast.FunctionDeclaration)
	if !externFn.Extern || externFn.ABI != "C" {
		t.Fatalf("wrong extern function metadata: extern=%t abi=%q", externFn.Extern, externFn.ABI)
	}
	if externFn.Body != nil {
		t.Fatal("extern function should not have body")
	}
	if externFn.Parameters[1].Type.Name != "RawPtr" || len(externFn.Parameters[1].Type.TypeArgs) != 1 {
		t.Fatalf("wrong RawPtr parameter type: %+v", externFn.Parameters[1].Type)
	}

	useFn := program.Statements[1].(*ast.FunctionDeclaration)
	if !useFn.Parameters[0].Type.Ref || !useFn.Parameters[0].Type.MutableRef {
		t.Fatalf("expected ref mut parameter: %+v", useFn.Parameters[0])
	}
}

func TestParseExternLinkName(t *testing.T) {
	input := `
@link_name("c-write")
extern "C" fn write(fd: int32) int32
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 1 {
		t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
	}
	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if !fn.Extern || fn.ABI != "C" || fn.LinkName != "c-write" {
		t.Fatalf("wrong linked extern metadata: %+v", fn)
	}
}

func TestParseMutableSelfElementReferenceArgument(t *testing.T) {
	input := `
module fmt

type Buffer struct {
    data: byte[4],
}

fn Write(value: ref byte) void {
}

impl Buffer {
    fn Flush() void {
        Write(ref mut self.data[0])
    }
}
`

	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()
	checkParserErrors(t, p)
}

func TestParseUnsafeExternSystemFunctionDeclaration(t *testing.T) {
	input := `
unsafe extern "system" fn _rawSyscall(number: int64) int
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 1 {
		t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
	}

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if !fn.Unsafe || !fn.Extern || fn.ABI != "system" {
		t.Fatalf("wrong unsafe extern metadata: unsafe=%t extern=%t abi=%q", fn.Unsafe, fn.Extern, fn.ABI)
	}
	if fn.Body != nil {
		t.Fatalf("extern system function should be bodyless. got=%+v", fn.Body)
	}
}

func TestParseRejectsExternFunctionBody(t *testing.T) {
	p := New(lexer.New(`extern "C" fn imported() int { return 1 }`))
	p.ParseProgram()
	want := "extern function declarations may not have a Sec body at 1:1"
	if len(p.Errors()) != 1 || p.Errors()[0] != want {
		t.Fatalf("errors = %v, want %q", p.Errors(), want)
	}
}

func TestParseForRangeAndInfiniteLoops(t *testing.T) {
	input := `
fn Test() void {
	for i in 0..<10 {
		continue
	}

	for {
		break
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	rangeFor, ok := fn.Body.Statements[0].(*ast.ForStatement)
	if !ok {
		t.Fatalf("first statement is not ForStatement. got=%T", fn.Body.Statements[0])
	}
	if len(rangeFor.Bindings) != 1 || rangeFor.Bindings[0].Name != "i" {
		t.Fatalf("wrong for bindings. got=%#v", rangeFor.Bindings)
	}
	if _, ok := rangeFor.Iterable.(*ast.RangeExpression); !ok {
		t.Fatalf("iterable is not RangeExpression. got=%T", rangeFor.Iterable)
	}
	if _, ok := rangeFor.Body.Statements[0].(*ast.ContinueStatement); !ok {
		t.Fatalf("range body statement is not ContinueStatement. got=%T", rangeFor.Body.Statements[0])
	}

	infiniteFor, ok := fn.Body.Statements[1].(*ast.ForStatement)
	if !ok {
		t.Fatalf("second statement is not ForStatement. got=%T", fn.Body.Statements[1])
	}
	if len(infiniteFor.Bindings) != 0 || infiniteFor.Iterable != nil {
		t.Fatalf("infinite for should not have bindings or iterable. got=%#v %T", infiniteFor.Bindings, infiniteFor.Iterable)
	}
	if _, ok := infiniteFor.Body.Statements[0].(*ast.BreakStatement); !ok {
		t.Fatalf("infinite body statement is not BreakStatement. got=%T", infiniteFor.Body.Statements[0])
	}
}

func TestParseWhileStatement(t *testing.T) {
	input := `
fn Test(running: bool) void {
	while running {
		continue
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	whileStmt, ok := fn.Body.Statements[0].(*ast.WhileStatement)
	if !ok {
		t.Fatalf("statement is not WhileStatement. got=%T", fn.Body.Statements[0])
	}
	if _, ok := whileStmt.Condition.(*ast.Identifier); !ok {
		t.Fatalf("condition is not Identifier. got=%T", whileStmt.Condition)
	}
	if _, ok := whileStmt.Body.Statements[0].(*ast.ContinueStatement); !ok {
		t.Fatalf("body statement is not ContinueStatement. got=%T", whileStmt.Body.Statements[0])
	}
}

func TestParseWhileElseReportsFocusedErrorAndRecovers(t *testing.T) {
	input := `
fn Test(running: bool) void {
	while running {
		continue
	} else {
		return
	}
	let result: int := 1
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	want := "while ... else is not part of Sec 0.1; use explicit state after the loop at 5:4"
	if len(p.Errors()) != 1 || p.Errors()[0] != want {
		t.Fatalf("errors = %v, want %q", p.Errors(), want)
	}
	if len(program.Statements) != 1 {
		t.Fatalf("wrong statement count. got=%d want=1", len(program.Statements))
	}
	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 2 {
		t.Fatalf("function body statements = %d, want while plus recovered declaration", len(fn.Body.Statements))
	}
	if _, ok := fn.Body.Statements[0].(*ast.WhileStatement); !ok {
		t.Fatalf("first statement is not WhileStatement. got=%T", fn.Body.Statements[0])
	}
	if declaration, ok := fn.Body.Statements[1].(*ast.LetStatement); !ok || declaration.Name.Value != "result" {
		t.Fatalf("second statement = %#v, want recovered result declaration", fn.Body.Statements[1])
	}
}

func TestParseDoWhileReportsFocusedErrorAndPreservesDoIdentifierCalls(t *testing.T) {
	input := `
fn do() void {}

fn Test(running: bool) void {
	do {
		continue
	} while running
	do()
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	want := "do ... while is not part of Sec 0.1; execute the first iteration explicitly at 5:2"
	if len(p.Errors()) != 1 || p.Errors()[0] != want {
		t.Fatalf("errors = %v, want %q", p.Errors(), want)
	}
	if len(program.Statements) != 2 {
		t.Fatalf("wrong statement count. got=%d want=2", len(program.Statements))
	}
	fn := program.Statements[1].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 2 {
		t.Fatalf("function body statements = %d, want invalid do-while plus do call", len(fn.Body.Statements))
	}
	if _, ok := fn.Body.Statements[0].(*ast.InvalidStatement); !ok {
		t.Fatalf("first statement is not InvalidStatement. got=%T", fn.Body.Statements[0])
	}
	call, ok := fn.Body.Statements[1].(*ast.ExpressionStatement)
	if !ok || call.Expression.String() != "do()" {
		t.Fatalf("second statement = %#v, want preserved do() call", fn.Body.Statements[1])
	}
}

func TestParseLabeledLoopControlReportsFocusedErrors(t *testing.T) {
	input := `
fn Test(running: bool) void {
	while running {
		break outer
		continue inner
		break
		continue
	}
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	wants := []string{
		"labeled break is not part of Sec 0.1; remove label outer at 4:9",
		"labeled continue is not part of Sec 0.1; remove label inner at 5:12",
	}
	if len(p.Errors()) != len(wants) {
		t.Fatalf("errors = %v, want %v", p.Errors(), wants)
	}
	for i, want := range wants {
		if p.Errors()[i] != want {
			t.Fatalf("error %d = %q, want %q", i, p.Errors()[i], want)
		}
	}
	fn := program.Statements[0].(*ast.FunctionDeclaration)
	loop := fn.Body.Statements[0].(*ast.WhileStatement)
	if len(loop.Body.Statements) != 4 {
		t.Fatalf("loop body statements = %d, want 4", len(loop.Body.Statements))
	}
	if _, ok := loop.Body.Statements[0].(*ast.InvalidStatement); !ok {
		t.Fatalf("labeled break = %T, want InvalidStatement", loop.Body.Statements[0])
	}
	if _, ok := loop.Body.Statements[1].(*ast.InvalidStatement); !ok {
		t.Fatalf("labeled continue = %T, want InvalidStatement", loop.Body.Statements[1])
	}
	if _, ok := loop.Body.Statements[2].(*ast.BreakStatement); !ok {
		t.Fatalf("plain break = %T, want BreakStatement", loop.Body.Statements[2])
	}
	if _, ok := loop.Body.Statements[3].(*ast.ContinueStatement); !ok {
		t.Fatalf("plain continue = %T, want ContinueStatement", loop.Body.Statements[3])
	}
}

func TestParseWhileDeclarationHeadersReportFocusedErrorsAndRecover(t *testing.T) {
	input := `
fn Inferred() void {
	while let ready := true {
		return
	}
	let first: int := 1
}

fn Typed() void {
	while ready: bool := true {
		return
	}
	let second: int := 2
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	wants := []string{
		"declaration is not allowed in while condition; declare the value before the loop at 3:8",
		"declaration is not allowed in while condition; declare the value before the loop at 10:8",
	}
	if len(p.Errors()) != len(wants) {
		t.Fatalf("errors = %v, want %v", p.Errors(), wants)
	}
	for i, want := range wants {
		if p.Errors()[i] != want {
			t.Fatalf("error %d = %q, want %q", i, p.Errors()[i], want)
		}
	}
	if len(program.Statements) != 2 {
		t.Fatalf("program statements = %d, want two functions", len(program.Statements))
	}
	for i, name := range []string{"first", "second"} {
		fn := program.Statements[i].(*ast.FunctionDeclaration)
		if len(fn.Body.Statements) != 2 {
			t.Fatalf("function %d body statements = %d, want while plus following declaration", i, len(fn.Body.Statements))
		}
		declaration, ok := fn.Body.Statements[1].(*ast.LetStatement)
		if !ok || declaration.Name.Value != name {
			t.Fatalf("function %d following statement = %#v, want declaration %s", i, fn.Body.Statements[1], name)
		}
	}
}

func TestParseWhileRequiresCondition(t *testing.T) {
	input := `
fn Test() void {
	while {
	}
	return
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()

	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d errors=%v", len(p.Errors()), p.Errors())
	}
	expected := "while statement missing condition at 3:8"
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}
	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 2 {
		t.Fatalf("parser should recover after invalid while. got=%d statements", len(fn.Body.Statements))
	}
	whileStmt := fn.Body.Statements[0].(*ast.WhileStatement)
	if invalid, ok := whileStmt.Condition.(*ast.InvalidExpression); !ok || invalid.Recovery == nil {
		t.Fatalf("condition should be an InvalidExpression after recovery, got=%#v", whileStmt.Condition)
	}
}

func TestParseWhileAssignmentConditionErrorsAndRecovers(t *testing.T) {
	input := `
fn Test() void {
	let mut running: bool := false

	while running = true {
		break
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()

	expectedError := "assignment in while condition at 5:16"
	if len(p.Errors()) != 1 || p.Errors()[0] != expectedError {
		t.Fatalf("wrong parser errors. got=%v want=%q", p.Errors(), expectedError)
	}
	if len(p.Diagnostics()) != 1 || p.Diagnostics()[0].ID != diagnostics.AssignmentInCondition {
		t.Fatalf("wrong structured parser diagnostics: %+v", p.Diagnostics())
	}
	if len(p.Warnings()) != 0 {
		t.Fatalf("assignment condition must not remain a warning: %v", p.Warnings())
	}

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	whileStmt, ok := fn.Body.Statements[1].(*ast.WhileStatement)
	if !ok {
		t.Fatalf("statement is not WhileStatement. got=%T", fn.Body.Statements[1])
	}
	// The assignment-shaped condition is retained as an InvalidExpression
	// whose left side is the parsed target, so Sema adds no cascading
	// condition-type error.
	invalid, ok := whileStmt.Condition.(*ast.InvalidExpression)
	if !ok {
		t.Fatalf("wrong condition. got=%T %v", whileStmt.Condition, whileStmt.Condition)
	}
	if ident, ok := invalid.Left.(*ast.Identifier); !ok || ident.Value != "running" || invalid.Operator.Type != lexer.ASSIGN {
		t.Fatalf("wrong retained condition: %#v", invalid)
	}
	if _, ok := whileStmt.Body.Statements[0].(*ast.BreakStatement); !ok {
		t.Fatalf("body statement is not BreakStatement. got=%T", whileStmt.Body.Statements[0])
	}
}

func TestRecoveryPreservesNewlyCentralizedStatementStarts(t *testing.T) {
	input := `
? damaged
unit Metre decimal physical

fn Test() void {
	? damaged
	discard Work()
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	if len(p.Errors()) != 2 {
		t.Fatalf("parser errors = %v, want two primary errors", p.Errors())
	}
	if len(program.Statements) != 3 {
		t.Fatalf("top-level statement count = %d, want 3", len(program.Statements))
	}
	if _, ok := program.Statements[0].(*ast.InvalidStatement); !ok {
		t.Fatalf("first recovered statement = %T, want InvalidStatement", program.Statements[0])
	}
	if _, ok := program.Statements[1].(*ast.UnitDeclStatement); !ok {
		t.Fatalf("first preserved valid statement = %T, want UnitDeclStatement", program.Statements[1])
	}
	fn := program.Statements[2].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 2 {
		t.Fatalf("function statement count = %d, want 2", len(fn.Body.Statements))
	}
	if _, ok := fn.Body.Statements[0].(*ast.InvalidStatement); !ok {
		t.Fatalf("recovered body statement = %T, want InvalidStatement", fn.Body.Statements[0])
	}
	if _, ok := fn.Body.Statements[1].(*ast.DiscardStatement); !ok {
		t.Fatalf("preserved body statement = %T, want DiscardStatement", fn.Body.Statements[1])
	}
}

func TestFocusedRecoveryDiagnosticMetadata(t *testing.T) {
	tests := []struct {
		input      string
		id         string
		expected   lexer.TokenType
		unexpected lexer.TokenType
	}{
		{input: "? damaged", id: diagnostics.ParserReservedSyntax, unexpected: lexer.QUESTION},
		{input: "else {}", id: diagnostics.ParserMisplacedKeyword, unexpected: lexer.ELSE},
		{input: "type Broken struct (", id: diagnostics.ParserMissingToken, expected: lexer.LBRACE, unexpected: lexer.LPAREN},
	}

	for _, test := range tests {
		p := New(lexer.New(test.input))
		p.ParseProgram()
		if len(p.Diagnostics()) == 0 {
			t.Fatalf("%q produced no structured diagnostic", test.input)
		}
		got := p.Diagnostics()[0]
		if got.ID != test.id {
			t.Fatalf("%q diagnostic ID = %s, want %s", test.input, got.ID, test.id)
		}
		if got.Unexpected == nil || got.Unexpected.Type != test.unexpected {
			t.Fatalf("%q unexpected token = %+v, want %s", test.input, got.Unexpected, test.unexpected)
		}
		if test.expected != "" && (len(got.Expected) != 1 || got.Expected[0] != test.expected) {
			t.Fatalf("%q expected tokens = %v, want %s", test.input, got.Expected, test.expected)
		}
	}
}

func TestReservedQuestionMarkHasFocusedDiagnosticAndInvalidExpression(t *testing.T) {
	input := `
module main

fn Example() void {
	let value := ?
	discard value
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	if len(p.Diagnostics()) != 1 {
		t.Fatalf("diagnostics = %+v, want one focused question-mark diagnostic", p.Diagnostics())
	}
	diagnostic := p.Diagnostics()[0]
	if diagnostic.ID != diagnostics.ParserReservedSyntax || diagnostic.Message != reservedQuestionMarkMessage {
		t.Fatalf("question-mark diagnostic = %+v", diagnostic)
	}
	if diagnostic.Unexpected == nil || diagnostic.Unexpected.Type != lexer.QUESTION {
		t.Fatalf("unexpected token = %+v, want QUESTION", diagnostic.Unexpected)
	}
	fn := program.Statements[1].(*ast.FunctionDeclaration)
	let := fn.Body.Statements[0].(*ast.LetStatement)
	invalid, ok := let.Value.(*ast.InvalidExpression)
	if !ok || invalid.Recovery == nil || invalid.Recovery.DiagnosticID != diagnostics.ParserReservedSyntax {
		t.Fatalf("reserved question mark = %#v, want retained InvalidExpression", let.Value)
	}
}

func TestSemicolonDiagnosticPreservesFollowingStatements(t *testing.T) {
	input, err := os.ReadFile("../../testdata/parser/semicolon_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := New(lexer.NewWithFile(string(input), "semicolon_invalid.sec"))
	result := p.Parse()

	if len(result.Diagnostics) != 3 {
		t.Fatalf("diagnostics = %d, want one for each semicolon: %+v", len(result.Diagnostics), result.Diagnostics)
	}
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID != diagnostics.ParserReservedSyntax || diagnostic.Unexpected == nil || diagnostic.Unexpected.Type != lexer.SEMICOLON {
			t.Errorf("semicolon diagnostic = %+v", diagnostic)
		}
		if !strings.Contains(diagnostic.Message, "semicolon is not used as a statement terminator in Sec") {
			t.Errorf("semicolon diagnostic lacks focused text: %q", diagnostic.Message)
		}
	}
	if len(result.Recovery) != 3 {
		t.Fatalf("recovery events = %d, want 3: %+v", len(result.Recovery), result.Recovery)
	}
	for _, recovery := range result.Recovery {
		if recovery.Confidence != RecoveryExact || recovery.Skipped != 1 || recovery.Start.Type != lexer.SEMICOLON || recovery.End != recovery.Start {
			t.Errorf("semicolon recovery = %+v", recovery)
		}
	}

	if len(result.Program.Statements) != 6 {
		t.Fatalf("top-level statements = %d, want module, two lets, invalid semicolon, and two functions", len(result.Program.Statements))
	}
	if _, ok := result.Program.Statements[2].(*ast.InvalidStatement); !ok {
		t.Fatalf("top-level semicolon = %T, want InvalidStatement", result.Program.Statements[2])
	}
	example, ok := result.Program.Statements[4].(*ast.FunctionDeclaration)
	if !ok || example.Name == nil || example.Name.Value != "Example" {
		t.Fatalf("example declaration was not retained: %#v", result.Program.Statements[4])
	}
	if len(example.Body.Statements) != 5 {
		t.Fatalf("Example body statements = %d, want two lets, return, and two invalid semicolons", len(example.Body.Statements))
	}
	if following, ok := result.Program.Statements[5].(*ast.FunctionDeclaration); !ok || following.Name == nil || following.Name.Value != "Following" {
		t.Fatalf("following declaration was not retained: %#v", result.Program.Statements[5])
	}
}

func TestReversedTypeDeclarationOrderMentorDiagnostic(t *testing.T) {
	tests := []struct {
		input string
		kind  string
		name  string
	}{
		{input: "type struct User {\n    name: string,\n}\n", kind: "struct", name: "User"},
		{input: "type union State {\n    Ready\n}\n", kind: "union", name: "State"},
		{input: "type register Status[8] {\n    Ready: bit,\n    _: bit[7],\n}\n", kind: "register", name: "Status"},
	}

	for _, test := range tests {
		p := New(lexer.New(test.input))
		p.ParseProgram()
		gotDiagnostics := p.Diagnostics()
		if len(gotDiagnostics) == 0 {
			t.Fatalf("%q produced no parser diagnostic", test.input)
		}
		got := gotDiagnostics[0]
		if got.ID != diagnostics.ParserMisplacedKeyword {
			t.Fatalf("%s diagnostic ID = %s, want %s", test.kind, got.ID, diagnostics.ParserMisplacedKeyword)
		}
		want := "type declaration name must come before " + test.kind + "; write 'type " + test.name + " " + test.kind + "'"
		if !strings.Contains(got.Message, want) {
			t.Fatalf("%s diagnostic = %q, want mentor text %q", test.kind, got.Message, want)
		}
		if got.Unexpected == nil || got.Unexpected.Lexeme != test.kind {
			t.Fatalf("%s unexpected token = %+v", test.kind, got.Unexpected)
		}
	}
}

func TestParseResultRetainsRecoveryEventsAndInvalidNodes(t *testing.T) {
	input := `
? damaged
fn Valid() void {
	? damaged
	return
}
`

	result := New(lexer.New(input)).Parse()
	if !result.HasErrors || result.Fatal {
		t.Fatalf("wrong result flags: hasErrors=%t fatal=%t", result.HasErrors, result.Fatal)
	}
	if len(result.Diagnostics) != 2 || len(result.Recovery) != 2 {
		t.Fatalf("wrong recovery result: diagnostics=%d recovery=%d", len(result.Diagnostics), len(result.Recovery))
	}
	if result.Diagnostics[0].Context != RecoveryContextTopLevel || result.Diagnostics[1].Context != RecoveryContextBlock {
		t.Fatalf("wrong recovery contexts: %+v", result.Diagnostics)
	}
	if result.Diagnostics[0].Episode == 0 || result.Diagnostics[1].Episode == 0 || result.Diagnostics[0].Episode == result.Diagnostics[1].Episode {
		t.Fatalf("diagnostics did not get distinct recovery episodes: %+v", result.Diagnostics)
	}
	for index := range result.Recovery {
		if result.Recovery[index].Episode != result.Diagnostics[index].Episode || result.Recovery[index].Context != result.Diagnostics[index].Context {
			t.Fatalf("recovery event %d is detached from its diagnostic: diagnostic=%+v recovery=%+v", index, result.Diagnostics[index], result.Recovery[index])
		}
	}
	if len(result.Program.Statements) != 2 {
		t.Fatalf("statement count=%d, want 2", len(result.Program.Statements))
	}
	invalid, ok := result.Program.Statements[0].(*ast.InvalidStatement)
	if !ok || invalid.Recovery == nil || invalid.Recovery.Skipped == 0 {
		t.Fatalf("missing top-level invalid recovery node: %#v", result.Program.Statements[0])
	}
	fn := result.Program.Statements[1].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 2 {
		t.Fatalf("function statement count=%d, want 2", len(fn.Body.Statements))
	}
	if _, ok := fn.Body.Statements[0].(*ast.InvalidStatement); !ok {
		t.Fatalf("body recovery node=%T, want InvalidStatement", fn.Body.Statements[0])
	}
}

func TestUnterminatedStatementBlocksRetainPartialAST(t *testing.T) {
	for _, name := range []string{"function", "empty_block", "nested_blocks", "recovered_block"} {
		t.Run(name, func(t *testing.T) {
			input, err := os.ReadFile("../../testdata/parser/unterminated_" + name + "_invalid.sec")
			if err != nil {
				t.Fatal(err)
			}
			result := New(lexer.New(string(input))).Parse()
			if !result.HasErrors || result.Fatal {
				t.Fatalf("expected recoverable parse error: %+v", result)
			}
			foundUnterminated := false
			for _, diagnostic := range result.Diagnostics {
				if diagnostic.Primary.Type == lexer.EOF && strings.Contains(diagnostic.Message, "unterminated") {
					foundUnterminated = true
				}
			}
			if !foundUnterminated {
				t.Fatalf("missing unterminated-block diagnostic: %+v", result.Diagnostics)
			}
			if len(result.Program.Statements) != 1 {
				t.Fatalf("expected retained function, got %#v", result.Program.Statements)
			}
			fn, ok := result.Program.Statements[0].(*ast.FunctionDeclaration)
			if !ok || fn.Body == nil || fn.Name.Value != "Incomplete" {
				t.Fatalf("lost partial function: %#v", result.Program.Statements[0])
			}
			block := fn.Body
			switch name {
			case "empty_block":
				if len(block.Statements) != 0 {
					t.Fatalf("fabricated statements in empty block: %#v", block.Statements)
				}
				return
			case "nested_blocks":
				if len(block.Statements) != 1 {
					t.Fatalf("lost while statement: %#v", block.Statements)
				}
				loop, ok := block.Statements[0].(*ast.WhileStatement)
				if !ok || loop.Body == nil || len(loop.Body.Statements) != 1 {
					t.Fatalf("lost partial while body: %#v", block.Statements[0])
				}
				branch, ok := loop.Body.Statements[0].(*ast.IfStatement)
				if !ok || branch.Consequence == nil || len(branch.Consequence.Statements) != 1 {
					t.Fatalf("lost partial if body: %#v", loop.Body.Statements[0])
				}
				block = branch.Consequence
			default:
				if len(block.Statements) != 2 {
					t.Fatalf("lost body statements: %#v", block.Statements)
				}
				if name == "recovered_block" {
					invalid, ok := block.Statements[0].(*ast.InvalidStatement)
					if !ok || invalid.Recovery == nil || len(result.Recovery) == 0 {
						t.Fatalf("lost invalid statement recovery: %#v", block.Statements[0])
					}
				} else if _, ok := block.Statements[0].(*ast.LetStatement); !ok {
					t.Fatalf("lost local declaration: %T", block.Statements[0])
				}
			}
			if _, ok := block.Statements[len(block.Statements)-1].(*ast.ReturnStatement); !ok {
				t.Fatalf("lost final return: %#v", block.Statements)
			}
		})
	}
}

func TestParseResultRecordsVirtualMissingToken(t *testing.T) {
	result := New(lexer.New(`type Broken struct (`)).Parse()
	if !result.HasErrors {
		t.Fatal("missing-token source should have parser errors")
	}
	found := false
	for _, event := range result.Recovery {
		if event.Kind == RecoveryInsertMissingToken && len(event.Expected) == 1 && event.Expected[0] == lexer.LBRACE {
			found = true
			if event.Confidence != RecoveryUnambiguous {
				t.Fatalf("missing-token confidence=%s", event.Confidence)
			}
			if event.Context != RecoveryContextStruct || event.Episode == 0 {
				t.Fatalf("missing-token recovery lacks context or episode: %+v", event)
			}
			matchedDiagnostic := false
			for _, diagnostic := range result.Diagnostics {
				if diagnostic.ID == event.DiagnosticID && diagnostic.Context == event.Context && diagnostic.Episode == event.Episode {
					matchedDiagnostic = true
					break
				}
			}
			if !matchedDiagnostic {
				t.Fatalf("missing-token event is detached from diagnostics: %+v", event)
			}
		}
	}
	if !found {
		t.Fatalf("missing virtual-token recovery event: %+v", result.Recovery)
	}
}

func TestInvalidExpressionIsRetained(t *testing.T) {
	result := New(lexer.New(`fn Test() void { let value := ) }`)).Parse()
	if !result.HasErrors {
		t.Fatal("invalid expression should produce parser error")
	}
	fn := result.Program.Statements[0].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[0].(*ast.LetStatement)
	invalid, ok := letStmt.Value.(*ast.InvalidExpression)
	if !ok || invalid.Recovery == nil || invalid.Recovery.DiagnosticID != diagnostics.ParserInvalidExpression {
		t.Fatalf("invalid expression was not retained: %#v", letStmt.Value)
	}
}

func TestInvalidTypeReferenceIsRetained(t *testing.T) {
	result := New(lexer.New(`fn Test(value: ref) void {}`)).Parse()
	if !result.HasErrors {
		t.Fatal("invalid reference type should produce parser error")
	}
	fn := result.Program.Statements[0].(*ast.FunctionDeclaration)
	typ := fn.Parameters[0].Type
	if typ == nil || !typ.Invalid || typ.Recovery == nil || typ.Recovery.DiagnosticID != diagnostics.ParserInvalidTypeReference {
		t.Fatalf("invalid type reference was not retained: %#v", typ)
	}
}

func TestInvalidDeclarationIsRetained(t *testing.T) {
	result := New(lexer.New("fn Broken(\nfn Valid() void {}\n")).Parse()
	if !result.HasErrors {
		t.Fatal("invalid declaration should produce parser errors")
	}
	invalid, ok := result.Program.Statements[0].(*ast.InvalidDeclaration)
	if !ok || invalid.Recovery == nil || invalid.Recovery.DiagnosticID != diagnostics.ParserInvalidDeclaration {
		t.Fatalf("invalid declaration was not retained: %#v", result.Program.Statements[0])
	}
	if len(result.Program.Statements) != 2 {
		t.Fatalf("statement count=%d, want invalid declaration plus valid sibling", len(result.Program.Statements))
	}
	if _, ok := result.Program.Statements[1].(*ast.FunctionDeclaration); !ok {
		t.Fatalf("following declaration was not retained: %T", result.Program.Statements[1])
	}
}

func TestMatchRecoveryRetainsInvalidArmAndFollowingSibling(t *testing.T) {
	input := `fn Test(value: Choice) int {
	return match value {
		First 1
		Second => 2
	}
}`
	result := New(lexer.New(input)).Parse()
	if !result.HasErrors {
		t.Fatal("malformed match arm should produce parser errors")
	}
	fn := result.Program.Statements[0].(*ast.FunctionDeclaration)
	matchExpr := fn.Body.Statements[0].(*ast.ReturnStatement).Value.(*ast.MatchExpression)
	if len(matchExpr.Arms) != 2 {
		t.Fatalf("match arm count=%d, want invalid arm plus valid sibling", len(matchExpr.Arms))
	}
	if pattern := matchExpr.Arms[0].Pattern; pattern == nil || pattern.Kind != ast.MatchPatternInvalid || !matchExpr.Arms[0].Invalid || pattern.Recovery == nil {
		t.Fatalf("first arm did not retain invalid pattern: %#v", matchExpr.Arms[0])
	}
	if pattern := matchExpr.Arms[1].Pattern; pattern == nil || pattern.Kind != ast.MatchPatternVariant || pattern.Name != "Second" {
		t.Fatalf("following match sibling was not retained: %#v", matchExpr.Arms[1].Pattern)
	}
}

func TestTryRecoveryRetainsInvalidHandlerAndFollowingSibling(t *testing.T) {
	input := `fn Test() Result[int, IOError] {
	let value := try Calculate() {
		Err(first) 0
		Err(second) => 1
	}
	return Ok(value)
}`
	result := New(lexer.New(input)).Parse()
	if !result.HasErrors {
		t.Fatal("malformed try handler should produce parser errors")
	}
	fn := result.Program.Statements[0].(*ast.FunctionDeclaration)
	tryExpr := fn.Body.Statements[0].(*ast.LetStatement).Value.(*ast.TryExpression)
	if len(tryExpr.Handlers) != 2 {
		t.Fatalf("try handler count=%d, want invalid handler plus valid sibling", len(tryExpr.Handlers))
	}
	if pattern, ok := tryExpr.Handlers[0].Pattern.(*ast.InvalidPattern); !ok || !tryExpr.Handlers[0].Invalid || pattern.Recovery == nil {
		t.Fatalf("first handler did not retain invalid pattern: %#v", tryExpr.Handlers[0])
	}
	if _, ok := tryExpr.Handlers[1].Pattern.(*ast.ErrExpression); !ok {
		t.Fatalf("following try sibling was not retained: %#v", tryExpr.Handlers[1].Pattern)
	}
}

func TestDiagnosticDeduplicationUsesIDRangeAndRecoveryContext(t *testing.T) {
	p := New(lexer.New("?"))
	primary := p.curToken
	p.addDiagnostic(diagnostics.ParserUnexpectedToken, primary, nil, &primary, "first")
	p.addDiagnostic(diagnostics.ParserUnexpectedToken, primary, nil, &primary, "duplicate text may differ")
	p.addDiagnostic(diagnostics.ParserSyntaxError, primary, nil, &primary, "secondary diagnostic for the same local cause")
	if len(p.Diagnostics()) != 1 || len(p.Errors()) != 1 {
		t.Fatalf("same diagnostic or same-cause secondary was not suppressed: diagnostics=%d errors=%d", len(p.Diagnostics()), len(p.Errors()))
	}

	p.endRecoveryEpisode()
	p.recoveryContext = RecoveryContextBlock
	p.addDiagnostic(diagnostics.ParserUnexpectedToken, primary, nil, &primary, "same range in a distinct context")
	if len(p.Diagnostics()) != 2 {
		t.Fatalf("distinct recovery context was incorrectly deduplicated: %+v", p.Diagnostics())
	}
	if p.Diagnostics()[0].Episode == p.Diagnostics()[1].Episode {
		t.Fatalf("stable boundary did not start a new episode: %+v", p.Diagnostics())
	}
}

func TestDiagnosticRollbackRestoresDeduplicationAndEpisodeState(t *testing.T) {
	p := New(lexer.New("?"))
	primary := p.curToken
	p.addDiagnostic(diagnostics.ParserUnexpectedToken, primary, nil, &primary, "speculative")
	p.rollbackErrors(0)
	p.addDiagnostic(diagnostics.ParserUnexpectedToken, primary, nil, &primary, "committed")

	diagnosticsAfterRollback := p.Diagnostics()
	if len(diagnosticsAfterRollback) != 1 || diagnosticsAfterRollback[0].Message != "committed" {
		t.Fatalf("rollback left stale diagnostic or dedup key: %+v", diagnosticsAfterRollback)
	}
	if diagnosticsAfterRollback[0].Episode != 1 {
		t.Fatalf("rollback did not restore deterministic episode numbering: %+v", diagnosticsAfterRollback[0])
	}
}

func TestDelimiterStackPreservesMismatchedOuterCloser(t *testing.T) {
	delimiters := newDelimiterStack(lexer.RPAREN)
	if !delimiters.consume(lexer.LBRACKET) || delimiters.depth() != 2 {
		t.Fatalf("nested delimiter was not tracked: %#v", delimiters)
	}
	if delimiters.canConsume(lexer.RPAREN) || delimiters.consume(lexer.RPAREN) {
		t.Fatal("mismatched closer should be left to the outer recovery context")
	}
	if delimiters.depth() != 2 {
		t.Fatalf("mismatched closer mutated delimiter stack: %#v", delimiters)
	}
	if !delimiters.consume(lexer.RBRACKET) || !delimiters.consume(lexer.RPAREN) || !delimiters.empty() {
		t.Fatalf("matching closers did not unwind stack: %#v", delimiters)
	}
}

func TestMalformedStructFieldRecoveryIgnoresNestedComma(t *testing.T) {
	p := New(lexer.New("bad(foo, bar), next"))
	primary := p.curToken
	p.addDiagnostic(diagnostics.ParserSyntaxError, primary, nil, nil, "malformed field")
	if !p.skipMalformedStructField() {
		t.Fatal("outer field comma was not found")
	}
	if p.curToken.Type != lexer.COMMA || p.peekToken.Lexeme != "next" {
		t.Fatalf("recovery synchronized at nested comma: current=%+v peek=%+v", p.curToken, p.peekToken)
	}
	events := p.RecoveryEvents()
	if len(events) != 1 || events[0].Kind != RecoverySkipTokens || events[0].Skipped < 6 || events[0].Episode == 0 {
		t.Fatalf("malformed field skip was not retained: %+v", events)
	}
}

func TestBalancedBlockRecoveryUsesSharedDelimiterStack(t *testing.T) {
	p := New(lexer.New("{ Call([1]) } fn"))
	primary := p.curToken
	p.addDiagnostic(diagnostics.ParserSyntaxError, primary, nil, nil, "skip block")
	event := p.skipCurrentBlock()
	if p.curToken.Type != lexer.RBRACE || p.peekToken.Type != lexer.FN {
		t.Fatalf("balanced block recovery stopped at nested delimiter: current=%+v peek=%+v", p.curToken, p.peekToken)
	}
	if event.Kind != RecoverySkipTokens || event.End.Type != lexer.RBRACE || event.Episode == 0 {
		t.Fatalf("balanced block recovery event=%+v", event)
	}
}

func TestParserDiagnosticLimitIsStable(t *testing.T) {
	input := strings.Repeat("else {}\n", maxParserDiagnostics+25)
	result := New(lexer.New(input)).Parse()
	if len(result.Diagnostics) != maxParserDiagnostics {
		t.Fatalf("diagnostic count=%d, want %d", len(result.Diagnostics), maxParserDiagnostics)
	}
	last := result.Diagnostics[len(result.Diagnostics)-1]
	if last.ID != diagnostics.ParserRecoveryLimit {
		t.Fatalf("last diagnostic ID=%s, want %s", last.ID, diagnostics.ParserRecoveryLimit)
	}
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.ParserRecoveryLimit {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("recovery-limit diagnostic count=%d, want 1", count)
	}
}

func TestParseMatchDiscardCatchAllPattern(t *testing.T) {
	input := `
fn Test(value: bool) int {
	let result := match value {
		_ => 1
	}
	return result
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[0].(*ast.LetStatement)
	matchExpr, ok := letStmt.Value.(*ast.MatchExpression)
	if !ok {
		t.Fatalf("let value is not MatchExpression. got=%T", letStmt.Value)
	}
	pattern := matchExpr.Arms[0].Pattern
	if pattern == nil || pattern.Kind != ast.MatchPatternCatchAll {
		t.Fatalf("wrong match pattern. got=%T %#v", matchExpr.Arms[0].Pattern, matchExpr.Arms[0].Pattern)
	}
}

func TestParseMatchWhereGuard(t *testing.T) {
	input := `
fn Test(value: bool) int {
	let result := match value {
		_ where value => 1
		_ => 0
	}
	return result
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[0].(*ast.LetStatement)
	matchExpr := letStmt.Value.(*ast.MatchExpression)
	if matchExpr.Arms[0].Guard == nil {
		t.Fatal("expected first match arm to have guard")
	}
	guard, ok := matchExpr.Arms[0].Guard.(*ast.Identifier)
	if !ok || guard.Value != "value" {
		t.Fatalf("wrong guard. got=%T %#v", matchExpr.Arms[0].Guard, matchExpr.Arms[0].Guard)
	}
}

func TestParseNestedQualifiedMatchPayloadReportsCanonicalAlternative(t *testing.T) {
	input := `
fn Test(value: Option[bool]) void {
	match value {
		Option.Some(State.Ready) => {}
		Option.None => {}
	}
}
`

	p := New(lexer.New(input))
	p.ParseProgram()
	if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], "nested match patterns are not part of Sec 0.1; bind the payload and use a where guard or another match") {
		t.Fatalf("parser errors = %v, want focused nested-pattern diagnostic", p.Errors())
	}
}

func TestParseTupleMatchPayloadReportsCanonicalAlternativeOnce(t *testing.T) {
	input := `
fn Test(value: Option[Pair]) void {
	match value {
		Option.Some((left, right)) => {}
		Option.None => {}
	}
}
`

	p := New(lexer.New(input))
	p.ParseProgram()
	if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], "nested match patterns are not part of Sec 0.1; bind the payload and use another match") {
		t.Fatalf("parser errors = %v, want one focused nested-pattern diagnostic", p.Errors())
	}
}

func TestParseReturnMatchExpression(t *testing.T) {
	input := `
fn Test(value: bool) int {
	return match value {
		_ => 1
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	ret := fn.Body.Statements[0].(*ast.ReturnStatement)
	if _, ok := ret.Value.(*ast.MatchExpression); !ok {
		t.Fatalf("return value is not MatchExpression. got=%T", ret.Value)
	}
}

func TestParseMatchDiscardPayloadPattern(t *testing.T) {
	input := `
fn Test(result: Result[int, IOError]) int {
	return match result {
		Ok(_) => 1
		Err(_) => 0
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	ret := fn.Body.Statements[0].(*ast.ReturnStatement)
	matchExpr := ret.Value.(*ast.MatchExpression)
	okPattern := matchExpr.Arms[0].Pattern
	if okPattern.Kind != ast.MatchPatternVariant || okPattern.Name != "Ok" || okPattern.Binding == nil || okPattern.Binding.Name.Value != "_" {
		t.Fatalf("wrong Ok discard pattern: %#v", okPattern)
	}
	errPattern := matchExpr.Arms[1].Pattern
	if errPattern.Kind != ast.MatchPatternVariant || errPattern.Name != "Err" || errPattern.Binding == nil || errPattern.Binding.Name.Value != "_" {
		t.Fatalf("wrong Err discard pattern: %#v", errPattern)
	}
}

func TestParseCanonicalMatchPatternShapes(t *testing.T) {
	input := `fn Test(value: Shape) int {
	return match value {
		empty => 0
		Shape.Circle(circle) => 1
		Rectangle { width, height: h, data: ref payload, state: ref mut mutableState } => 2
		_ => 3
	}
}`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	matchExpr := program.Statements[0].(*ast.FunctionDeclaration).Body.Statements[0].(*ast.ReturnStatement).Value.(*ast.MatchExpression)
	if len(matchExpr.Arms) != 4 {
		t.Fatalf("arm count=%d", len(matchExpr.Arms))
	}
	if pattern := matchExpr.Arms[0].Pattern; pattern.Kind != ast.MatchPatternEmpty {
		t.Fatalf("empty pattern=%#v", pattern)
	}
	if pattern := matchExpr.Arms[1].Pattern; pattern.Kind != ast.MatchPatternVariant || pattern.Name != "Shape.Circle" || pattern.Binding.Name.Value != "circle" {
		t.Fatalf("whole payload pattern=%#v", pattern)
	}
	fields := matchExpr.Arms[2].Pattern
	if fields.Kind != ast.MatchPatternFields || fields.Name != "Rectangle" || len(fields.Fields) != 4 {
		t.Fatalf("field pattern=%#v", fields)
	}
	wants := []ast.MatchBindingMode{ast.MatchBindingValue, ast.MatchBindingValue, ast.MatchBindingSharedRef, ast.MatchBindingMutableRef}
	for index, want := range wants {
		if fields.Fields[index].Binding.Mode != want {
			t.Fatalf("field %d mode=%s want=%s", index, fields.Fields[index].Binding.Mode, want)
		}
	}
}

func TestRejectsNonCanonicalMatchExpressionPatternsAndRecovers(t *testing.T) {
	for name, pattern := range map[string]string{
		"bool":               "true",
		"integer":            "1",
		"character":          "'x'",
		"range":              "1..<4",
		"infix":              "A | B",
		"nested":             "Some(Ok(value))",
		"payload expression": "Some(value + 1)",
	} {
		t.Run(name, func(t *testing.T) {
			input := "fn Test(value: Choice) int { return match value { " + pattern + " => 1 _ => 0 } }"
			p := New(lexer.New(input))
			program := p.ParseProgram()
			if len(p.Errors()) == 0 {
				t.Fatal("non-canonical pattern should fail")
			}
			if len(program.Statements) == 0 {
				t.Fatal("recovery lost enclosing function")
			}
		})
	}
}

func TestRejectsEmptyMatchPayloadParenthesesWithVariantGuidance(t *testing.T) {
	for _, variant := range []string{"None", "Choice.Ready"} {
		t.Run(variant, func(t *testing.T) {
			input := "fn Test(value: Choice) int { return match value { " + variant + "() => 1 _ => 0 } }"
			p := New(lexer.New(input))
			program := p.ParseProgram()
			if len(program.Statements) == 0 {
				t.Fatal("recovery lost enclosing function")
			}
			want := "match variant " + variant + " cannot use empty payload parentheses; write " + variant + " for a payload-less variant or " + variant + "(binding) for a payload-bearing variant"
			found := false
			for _, diagnostic := range p.Diagnostics() {
				if strings.Contains(diagnostic.Message, want) {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("missing focused empty-payload diagnostic; got %v", p.Errors())
			}
		})
	}
}

func TestParseForRejectsConditionOnlySyntax(t *testing.T) {
	input := `
fn Test(running: bool) void {
	for running {
		break
	}

	return
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()

	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d errors=%v", len(p.Errors()), p.Errors())
	}
	expected := "condition-only for loops are not supported; use while at 3:6"
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 2 {
		t.Fatalf("parser should recover after invalid for. got=%d statements", len(fn.Body.Statements))
	}
}

func TestParseForRejectsCStyleSyntax(t *testing.T) {
	input := `
fn Test() void {
	for i := 0; i < 10; i += 1 {
	}
}
`

	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()

	if len(p.Errors()) != 1 {
		t.Fatalf("wrong parser error count. got=%d errors=%v", len(p.Errors()), p.Errors())
	}
	expected := "C-style for loops are not supported; use a range or while at 3:6"
	if p.Errors()[0] != expected {
		t.Fatalf("wrong parser error. got=%q want=%q", p.Errors()[0], expected)
	}
}

func TestParseForAllowsManyBindingsForSema(t *testing.T) {
	input := `
fn TooManyBindings(values: ref int[]) void {
	for a, b, c in values {
	}
}

fn Next() void {
	return
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	if len(program.Statements) != 2 {
		t.Fatalf("parser should continue after many-binding for. got=%d statements", len(program.Statements))
	}
	fn := program.Statements[0].(*ast.FunctionDeclaration)
	forStmt := fn.Body.Statements[0].(*ast.ForStatement)
	if len(forStmt.Bindings) != 3 {
		t.Fatalf("wrong binding count. got=%d want=3", len(forStmt.Bindings))
	}
}

func TestParseForRangeStep(t *testing.T) {
	input := `
fn Test() void {
	for i in 0..<10 step 2 {
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	forStmt := fn.Body.Statements[0].(*ast.ForStatement)
	if forStmt.Step == nil {
		t.Fatal("expected for step expression")
	}
	if forStmt.Step.String() != "2" {
		t.Fatalf("wrong step. got=%q want=2", forStmt.Step.String())
	}
}

func TestParseLambdaExpression(t *testing.T) {
	input := `
fn Test() int {
	let double := fn(value: int) int {
		return value * 2
	}

	return double(10)
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[0].(*ast.LetStatement)
	lambda, ok := letStmt.Value.(*ast.LambdaExpression)
	if !ok {
		t.Fatalf("let value is not LambdaExpression. got=%T", letStmt.Value)
	}
	if len(lambda.Parameters) != 1 {
		t.Fatalf("wrong lambda parameter count. got=%d", len(lambda.Parameters))
	}
	if lambda.Parameters[0].Name.Value != "value" {
		t.Fatalf("wrong parameter name. got=%q", lambda.Parameters[0].Name.Value)
	}
	if lambda.ReturnType.Name != "int" {
		t.Fatalf("wrong return type. got=%q", lambda.ReturnType.Name)
	}
}

// Capture syntax retains an explicit AST ownership mode, and the removed
// consuming-arrow spelling receives a targeted parser diagnostic.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§15–17 "Capture forms"
func TestParseExplicitMoveLambdaCapture(t *testing.T) {
	p := New(lexer.New(`
fn Test() void {
	let first := 1
	let second := 2
	let closure := capture(first, <-second) fn() int {
		return first + second
	}
}
`))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[2].(*ast.LetStatement)
	lambda, ok := letStmt.Value.(*ast.LambdaExpression)
	if !ok || len(lambda.Captures) != 2 {
		t.Fatalf("capture lambda = %#v", letStmt.Value)
	}
	if lambda.Captures[0].Mode != ast.LambdaCaptureCopy || lambda.Captures[1].Mode != ast.LambdaCaptureMove {
		t.Fatalf("capture modes = %#v", lambda.Captures)
	}
	if got := lambda.String(); !strings.Contains(got, "capture(first, <-second)") {
		t.Fatalf("lambda string = %q", got)
	}

	legacy := New(lexer.New(`fn Test(value: int) void {
	let closure := capture(-> value) fn() void {}
}`))
	legacy.ParseProgram()
	if len(legacy.Errors()) != 1 || !strings.Contains(legacy.Errors()[0], "use '<-'") {
		t.Fatalf("legacy capture diagnostics = %v", legacy.Errors())
	}
}

// TestParseBorrowLambdaCaptures retains `ref` and `ref mut` capture modes
// with their keyword tokens, and rejects a borrow keyword without a name.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§15, 19–20, 40–41
//   - rules/foundations/grammar.md — "CaptureEntry"
func TestParseBorrowLambdaCaptures(t *testing.T) {
	p := New(lexer.New(`
fn Test() void {
	let mut total := 1
	let base := 2
	let closure := capture(ref base, ref mut total, <-base,) fn() void {
		*total += *base
	}
}
`))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	lambda, ok := fn.Body.Statements[2].(*ast.LetStatement).Value.(*ast.LambdaExpression)
	if !ok || len(lambda.Captures) != 3 {
		t.Fatalf("capture lambda = %#v", fn.Body.Statements[2])
	}
	shared, mutable := lambda.Captures[0], lambda.Captures[1]
	if shared.Mode != ast.LambdaCaptureSharedBorrow || shared.Token.Type != lexer.REF || shared.MutToken.Type != "" || !shared.IsBorrow() {
		t.Fatalf("shared capture = %#v", shared)
	}
	if mutable.Mode != ast.LambdaCaptureMutableBorrow || mutable.MutToken.Type != lexer.MUT || mutable.Name.Value != "total" {
		t.Fatalf("mutable capture = %#v", mutable)
	}
	if lambda.Captures[2].Mode != ast.LambdaCaptureMove || lambda.Captures[2].IsBorrow() {
		t.Fatalf("move capture = %#v", lambda.Captures[2])
	}
	if got := lambda.String(); !strings.Contains(got, "capture(ref base, ref mut total, <-base)") {
		t.Fatalf("lambda string = %q", got)
	}

	for _, source := range []string{"capture(ref) fn() void {}", "capture(ref mut) fn() void {}", "capture(mut value) fn() void {}"} {
		invalid := New(lexer.New("fn Test(value: int) void {\n\tlet closure := " + source + "\n}"))
		invalid.ParseProgram()
		if len(invalid.Errors()) == 0 {
			t.Fatalf("%s: expected a parse error", source)
		}
	}
}

// Lambda forms outside Sec 0.1 each get one focused diagnostic and the
// parser keeps going: generic lambdas, attributes before a lambda,
// arbitrary capture expressions and expression bodies (lambda-functions.md
// §§ 2, 14, 31–32).
func TestParseRejectedLambdaFormsRecover(t *testing.T) {
	cases := map[string]struct{ source, want string }{
		"generic":            {"let f := fn[T](value: T) T {\n\t\treturn value\n\t}", "generic lambdas are not part of Sec 0.1"},
		"attribute":          {"let f := @inline fn(value: int) int {\n\t\treturn value\n\t}", "lambda expressions do not accept attributes; remove @inline"},
		"capture expression": {"let f := capture(v + 1, v) fn() int {\n\t\treturn v\n\t}", "arbitrary capture expressions are not part of Sec 0.1"},
		"expression body":    {"let f := fn(value: int) int => value * 2", "lambda expression bodies are not part of Sec 0.1"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			p := New(lexer.New("fn Test(v: int) void {\n\t" + test.source + "\n\tlet following := 1\n}\n"))
			program := p.ParseProgram()
			if len(p.Errors()) != 1 || !strings.Contains(p.Errors()[0], test.want) {
				t.Fatalf("diagnostics = %v, want one containing %q", p.Errors(), test.want)
			}
			fn := program.Statements[0].(*ast.FunctionDeclaration)
			last := fn.Body.Statements[len(fn.Body.Statements)-1].(*ast.LetStatement)
			if last.Name.Value != "following" {
				t.Fatalf("parsing did not continue after the lambda: %v", fn.Body.Statements)
			}
		})
	}
}

// `join worker` is a contextual join statement; `join(value)` and a binding
// named join stay ordinary expressions (grammar.md § 61A).
func TestParseJoinStatement(t *testing.T) {
	p := New(lexer.New("fn Test(worker: int) int {\n\tjoin worker\n\tlet value := join(2)\n\treturn value\n}\n"))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	body := program.Statements[0].(*ast.FunctionDeclaration).Body.Statements
	join, ok := body[0].(*ast.JoinStatement)
	if !ok || join.Value.String() != "worker" || join.String() != "join worker" {
		t.Fatalf("join statement = %#v", body[0])
	}
	if _, call := body[1].(*ast.LetStatement).Value.(*ast.CallExpression); !call {
		t.Fatalf("join(2) must stay a call: %#v", body[1])
	}
	selected := New(lexer.New("fn Test(worker: int) void {\n\tselect {\n\t\tjoin worker => {\n\t\t}\n\t}\n}\n"))
	selectProgram := selected.ParseProgram()
	checkParserErrors(t, selected)
	branch := selectProgram.Statements[0].(*ast.FunctionDeclaration).Body.Statements[0].(*ast.SelectStatement).Branches[0]
	if branch.Kind != ast.SelectJoinBranch || branch.Value.String() != "worker" || branch.Body == nil {
		t.Fatalf("select join branch = %#v", branch)
	}
}

func TestParseDeferStatement(t *testing.T) {
	input := `
fn Test() void {
	defer {
		Cleanup()
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	deferStmt, ok := fn.Body.Statements[0].(*ast.DeferStatement)
	if !ok {
		t.Fatalf("statement is not DeferStatement. got=%T", fn.Body.Statements[0])
	}
	if deferStmt.Body == nil || len(deferStmt.Body.Statements) != 1 {
		t.Fatalf("wrong defer body. got=%#v", deferStmt.Body)
	}
}

func TestRejectDeferReturnShorthand(t *testing.T) {
	input := `
fn Test() void {
	defer return
}
`

	l := lexer.New(input)
	p := New(l)
	p.ParseProgram()

	want := "defer requires a block at 3:8"
	if len(p.Errors()) != 1 || p.Errors()[0] != want {
		t.Fatalf("wrong parser errors. got=%v want=[%s]", p.Errors(), want)
	}
}

func TestParseDiscardStatement(t *testing.T) {
	input := `
fn Test(error: IOError) void {
	discard error
	discard Calculate()
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	stmt, ok := fn.Body.Statements[0].(*ast.DiscardStatement)
	if !ok {
		t.Fatalf("statement is not DiscardStatement. got=%T", fn.Body.Statements[0])
	}
	if stmt.Name == nil || stmt.Name.Value != "error" {
		t.Fatalf("wrong discard name. got=%#v", stmt.Name)
	}
	if stmt.Value == nil || stmt.Value.String() != "error" {
		t.Fatalf("wrong discard value. got=%#v", stmt.Value)
	}
	callStmt, ok := fn.Body.Statements[1].(*ast.DiscardStatement)
	if !ok {
		t.Fatalf("statement 1 is not DiscardStatement. got=%T", fn.Body.Statements[1])
	}
	if callStmt.Name != nil {
		t.Fatalf("discard call should not have Name. got=%#v", callStmt.Name)
	}
	if callStmt.Value == nil || callStmt.Value.String() != "Calculate()" {
		t.Fatalf("wrong discard call value. got=%#v", callStmt.Value)
	}
}

func TestParseCancelStatement(t *testing.T) {
	input := `
fn Test() void {
	cancel
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if _, ok := fn.Body.Statements[0].(*ast.CancelStatement); !ok {
		t.Fatalf("statement is not CancelStatement. got=%T", fn.Body.Statements[0])
	}
}

func TestParseSpawnKindModifiers(t *testing.T) {
	input := `
fn Test() void {
	let taskHandle := spawn task Work()
	let threadHandle := spawn thread Work()
	let processHandle := spawn process Work()
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	tests := []struct {
		index int
		kind  string
	}{
		{0, "task"},
		{1, "thread"},
		{2, "process"},
	}
	for _, tt := range tests {
		letStmt := fn.Body.Statements[tt.index].(*ast.LetStatement)
		spawn, ok := letStmt.Value.(*ast.SpawnExpression)
		if !ok {
			t.Fatalf("statement %d value is not SpawnExpression. got=%T", tt.index, letStmt.Value)
		}
		if spawn.Kind != tt.kind {
			t.Fatalf("statement %d wrong spawn kind. got=%q want=%q", tt.index, spawn.Kind, tt.kind)
		}
		call, ok := spawn.Value.(*ast.CallExpression)
		if !ok {
			t.Fatalf("statement %d spawn value is not CallExpression. got=%T", tt.index, spawn.Value)
		}
		if got := call.Callee.String(); got != "Work" {
			t.Fatalf("statement %d wrong callee. got=%q", tt.index, got)
		}
	}
}

func TestParseDetachStatement(t *testing.T) {
	input := `
fn Test() void {
	detach worker
	detach calculation discard
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	first, ok := fn.Body.Statements[0].(*ast.DetachStatement)
	if !ok {
		t.Fatalf("first statement is not DetachStatement. got=%T", fn.Body.Statements[0])
	}
	if first.Value == nil || first.Value.String() != "worker" || first.DiscardResult {
		t.Fatalf("wrong first detach statement: %+v", first)
	}
	second, ok := fn.Body.Statements[1].(*ast.DetachStatement)
	if !ok {
		t.Fatalf("second statement is not DetachStatement. got=%T", fn.Body.Statements[1])
	}
	if second.Value == nil || second.Value.String() != "calculation" || !second.DiscardResult {
		t.Fatalf("wrong second detach statement: %+v", second)
	}
}

func TestParseDeferRequiresBlock(t *testing.T) {
	input := `
fn Test() void {
	defer Cleanup()
}
`

	l := lexer.New(input)
	p := New(l)
	_ = p.ParseProgram()

	expected := `defer requires a block at 3:8`
	if len(p.Errors()) != 1 || p.Errors()[0] != expected {
		t.Fatalf("wrong parser errors. got=%v want=%q", p.Errors(), expected)
	}
}

func TestParseFunctionTypeReference(t *testing.T) {
	input := `
fn Test() void {
	let positive: fn(int) bool := fn(value: int) bool {
		return value > 0
	}
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	letStmt := fn.Body.Statements[0].(*ast.LetStatement)
	if letStmt.Type.Name != "fn" {
		t.Fatalf("wrong type name. got=%q", letStmt.Type.Name)
	}
	if len(letStmt.Type.FunctionParameterTypes) != 1 {
		t.Fatalf("wrong function parameter type count. got=%d", len(letStmt.Type.FunctionParameterTypes))
	}
	if letStmt.Type.FunctionParameterTypes[0].Name != "int" {
		t.Fatalf("wrong function parameter type. got=%q", letStmt.Type.FunctionParameterTypes[0].Name)
	}
	if letStmt.Type.FunctionReturnType.Name != "bool" {
		t.Fatalf("wrong function return type. got=%q", letStmt.Type.FunctionReturnType.Name)
	}
}

func TestParseCallableCapabilityTypeReferences(t *testing.T) {
	input := `
fn Test(
    shared: fn(int) int,
    mutable: mut fn(int) int,
    consuming: -> fn(int) int,
) void {
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	fn := program.Statements[0].(*ast.FunctionDeclaration)
	want := []ast.CallableCapability{ast.CallableShared, ast.CallableMutable, ast.CallableConsuming}
	for index, capability := range want {
		ref := fn.Parameters[index].Type
		if ref.Name != "fn" || ref.FunctionCapability != capability {
			t.Fatalf("parameter %d callable type = %#v, want fn capability %q", index, ref, capability)
		}
		if len(ref.FunctionParameterTypes) != 1 || ref.FunctionParameterTypes[0].Name != "int" || ref.FunctionReturnType.Name != "int" {
			t.Fatalf("parameter %d lost callable signature: %#v", index, ref)
		}
	}
}

func TestParseCollectionShapedTypeReferences(t *testing.T) {
	input := `
fn Test() void {
	let values: list[int, 8]
	let lookup: map[string, int, 16]
	let flags: set[string]
	let position: vector[float64, 3]
	let transform: matrix[float32, 4, 4]
	let image: tensor[float32, 3, 224, 224]
	let view: tensor_view[float32, 3]
	let shape: Shape[3]
	let strides: Strides[3]
	let layout: TensorLayout[3]
	let space: MemorySpace
}

`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	tests := []struct {
		index      int
		name       string
		typeArgs   int
		constArgs  []string
		firstType  string
		secondType string
	}{
		{0, "list", 1, []string{"8"}, "int", ""},
		{1, "map", 2, []string{"16"}, "string", "int"},
		{2, "set", 1, nil, "string", ""},
		{3, "vector", 1, []string{"3"}, "float64", ""},
		{4, "matrix", 1, []string{"4", "4"}, "float32", ""},
		{5, "tensor", 1, []string{"3", "224", "224"}, "float32", ""},
		{6, "tensor_view", 1, []string{"3"}, "float32", ""},
		{7, "Shape", 0, []string{"3"}, "", ""},
		{8, "Strides", 0, []string{"3"}, "", ""},
		{9, "TensorLayout", 0, []string{"3"}, "", ""},
		{10, "MemorySpace", 0, nil, "", ""},
	}

	for _, tt := range tests {
		letStmt := fn.Body.Statements[tt.index].(*ast.LetStatement)
		if letStmt.Type.Name != tt.name {
			t.Fatalf("statement %d wrong type name. got=%q want=%q", tt.index, letStmt.Type.Name, tt.name)
		}
		if len(letStmt.Type.TypeArgs) != tt.typeArgs {
			t.Fatalf("%s wrong type arg count. got=%d want=%d", tt.name, len(letStmt.Type.TypeArgs), tt.typeArgs)
		}
		if tt.firstType != "" && letStmt.Type.TypeArgs[0].Name != tt.firstType {
			t.Fatalf("%s wrong first type arg. got=%q want=%q", tt.name, letStmt.Type.TypeArgs[0].Name, tt.firstType)
		}
		if tt.secondType != "" && letStmt.Type.TypeArgs[1].Name != tt.secondType {
			t.Fatalf("%s wrong second type arg. got=%q want=%q", tt.name, letStmt.Type.TypeArgs[1].Name, tt.secondType)
		}
		if len(letStmt.Type.ConstArgs) != len(tt.constArgs) {
			t.Fatalf("%s wrong const arg count. got=%d want=%d", tt.name, len(letStmt.Type.ConstArgs), len(tt.constArgs))
		}
		for i, arg := range tt.constArgs {
			if letStmt.Type.ConstArgs[i].String() != arg {
				t.Fatalf("%s wrong const arg %d. got=%q want=%q", tt.name, i, letStmt.Type.ConstArgs[i].String(), arg)
			}
		}
	}
}

// Complete generic type references retain their concrete brackets so
// source-to-source tools do not have to infer them from array or index syntax.
//
// Rules:
//   - rules/tooling/formatter.md — §5 "Required syntax representation"
//   - rules/tooling/formatter.md — §15(6–8) multiline generic lists
func TestParseRetainsCompleteGenericTypeArgumentDelimiters(t *testing.T) {
	input := "fn Use(value: Result[Value, Error], array: Value[4]) void {\n}\n"
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	function := program.Statements[0].(*ast.FunctionDeclaration)
	generic := function.Parameters[0].Type
	if generic.TypeArgumentOpen.Type != lexer.LBRACKET || generic.TypeArgumentOpen.Lexeme != "[" ||
		generic.TypeArgumentClose.Type != lexer.RBRACKET || generic.TypeArgumentClose.Lexeme != "]" {
		t.Fatalf("generic delimiters were not retained: open=%+v close=%+v", generic.TypeArgumentOpen, generic.TypeArgumentClose)
	}
	array := function.Parameters[1].Type
	if array.TypeArgumentOpen != (lexer.Token{}) || array.TypeArgumentClose != (lexer.Token{}) {
		t.Fatalf("array brackets were claimed as generic delimiters: open=%+v close=%+v", array.TypeArgumentOpen, array.TypeArgumentClose)
	}
}

func TestSetIsContextualAcrossTypeAndIdentifierPositions(t *testing.T) {
	input := `
fn UseSet() void {
	let set := 10
	set[int] mut: values
	set = 11
}

impl Holder {
	property Value: int {
		get {
			return 0
		}
		set value {
			discard value
		}
	}
}
`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	declaration := fn.Body.Statements[0].(*ast.LetStatement)
	if declaration.Name.Value != "set" {
		t.Fatalf("ordinary identifier = %q, want set", declaration.Name.Value)
	}
	typed := fn.Body.Statements[1].(*ast.LetStatement)
	if typed.Type.Name != "set" || len(typed.Type.TypeArgs) != 1 || typed.Type.TypeArgs[0].Name != "int" {
		t.Fatalf("typed declaration = %#v, want set[int]", typed.Type)
	}
	assignment := fn.Body.Statements[2].(*ast.AssignmentStatement)
	if target, ok := assignment.Target.(*ast.Identifier); !ok || target.Value != "set" {
		t.Fatalf("assignment target = %#v, want identifier set", assignment.Target)
	}
	impl := program.Statements[1].(*ast.ImplStatement)
	property := impl.Members[0].(*ast.PropertyDeclaration)
	if property.Setter == nil || property.Setter.Parameter.Value != "value" {
		t.Fatalf("property setter = %#v", property.Setter)
	}
}

func TestParseUnitConversionExpression(t *testing.T) {
	input := `
fn Test(Amp: decimal<A>, Second: decimal<s>) decimal<C> {
	return decimal<C>(decimal(Amp) * decimal(Second))
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	returnStmt := fn.Body.Statements[0].(*ast.ReturnStatement)
	conversion, ok := returnStmt.Value.(*ast.ConversionExpression)
	if !ok {
		t.Fatalf("return value is not ConversionExpression. got=%T", returnStmt.Value)
	}
	if conversion.Type.Name != "decimal" || conversion.Type.Unit != "C" {
		t.Fatalf("wrong conversion target. got=%s<%s>", conversion.Type.Name, conversion.Type.Unit)
	}
	if _, ok := conversion.Value.(*ast.InfixExpression); !ok {
		t.Fatalf("conversion value is not InfixExpression. got=%T", conversion.Value)
	}
}

func TestUnitConversionLookaheadKeepsLessThanComparison(t *testing.T) {
	input := `
fn Less(left: int, right: int) bool {
	return left < right
}
`

	l := lexer.New(input)
	p := New(l)
	program := p.ParseProgram()
	checkParserErrors(t, p)

	fn := program.Statements[0].(*ast.FunctionDeclaration)
	returnStmt := fn.Body.Statements[0].(*ast.ReturnStatement)
	infix, ok := returnStmt.Value.(*ast.InfixExpression)
	if !ok {
		t.Fatalf("return value is not InfixExpression. got=%T", returnStmt.Value)
	}
	if infix.Operator != "<" {
		t.Fatalf("wrong operator. got=%q want=<", infix.Operator)
	}
}

func TestParserRetainsBalancedInterpolationTokens(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/interpolation_balanced_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.New(string(input))).Parse()
	if result.HasErrors {
		t.Fatalf("balanced interpolation failed parsing: %+v", result.Diagnostics)
	}
	fn := result.Program.Statements[1].(*ast.FunctionDeclaration)
	if len(fn.Body.Statements) != 9 {
		t.Fatalf("lost interpolation or following declaration: %#v", fn.Body.Statements)
	}
}

func TestParserRejectsNonNFCIdentifiers(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/identifier_nfc_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "identifier_nfc_invalid.sec")).Parse()
	if !result.HasErrors || result.Fatal {
		t.Fatalf("expected nonfatal lexical rejection: %+v", result)
	}
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.LexerNonNFCIdentifier {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("expected both NFC diagnostics: %+v", result.Diagnostics)
	}
}

func TestParserPreservesEscapeDiagnostics(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/escape_diagnostics_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "escapes.sec")).Parse()
	if !result.HasErrors || result.Fatal {
		t.Fatalf("expected lexical rejection: %+v", result)
	}
	counts := map[string]int{}
	for _, d := range result.Diagnostics {
		counts[d.ID]++
	}
	if len(result.Diagnostics) != 4 || counts[diagnostics.LexerUnknownEscape] != 2 || counts[diagnostics.LexerMalformedEscape] != 1 || counts[diagnostics.LexerInvalidUnicodeEscape] != 1 {
		t.Fatalf("duplicate or missing escape errors: %+v", result.Diagnostics)
	}
}

func TestParserPreservesMalformedBaseLiteralDiagnostics(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/malformed_base_literals_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "malformed_base_literals_invalid.sec")).Parse()
	counts := map[string]int{}
	for _, diagnostic := range result.Diagnostics {
		counts[diagnostic.ID]++
	}
	if !result.HasErrors || len(result.Diagnostics) != 5 || counts[diagnostics.LexerMalformedBaseLiteral] != 2 || counts[diagnostics.LexerInvalidBaseDigit] != 2 || counts[diagnostics.LexerInvalidDigitSeparator] != 1 {
		t.Fatalf("malformed base diagnostics = %+v", result.Diagnostics)
	}
}

func TestParserPreservesInvalidDigitSeparatorDiagnostics(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/digit_separators_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "digit_separators_invalid.sec")).Parse()
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.LexerInvalidDigitSeparator {
			count++
		}
	}
	if !result.HasErrors || len(result.Diagnostics) != 8 || count != 8 {
		t.Fatalf("digit separator diagnostics = %+v", result.Diagnostics)
	}
}

// Rules: rules/foundations/lexical_structure.md — §12.7 "Numeric family
// suffixes", §18 "Token boundaries", and §20 "Lexical errors".
func TestParserPreservesInvalidNumericSuffixDiagnostics(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/invalid_numeric_suffix_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "invalid_numeric_suffix_invalid.sec")).Parse()
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.LexerInvalidNumericSuffix {
			count++
		}
	}
	if !result.HasErrors || len(result.Diagnostics) != 6 || count != 6 {
		t.Fatalf("invalid numeric suffix diagnostics = %+v", result.Diagnostics)
	}
}

// TestParserPreservesMalformedDecimalCandidateDiagnostics verifies that lexer
// ownership survives parser recovery for every decimal literal shape.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §§12.2, 12.4–12.7 and §20
//   - rules/compiler/parser_recovery.md — "Lexer errors"
func TestParserPreservesMalformedDecimalCandidateDiagnostics(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/malformed_decimal_candidates_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "malformed_decimal_candidates_invalid.sec")).Parse()
	counts := map[string]int{}
	for _, diagnostic := range result.Diagnostics {
		counts[diagnostic.ID]++
	}
	if !result.HasErrors || len(result.Diagnostics) != 11 ||
		counts[diagnostics.LexerInvalidDigitSeparator] != 4 ||
		counts[diagnostics.LexerInvalidNumericSuffix] != 4 ||
		counts[diagnostics.LexerMissingExponentDigits] != 3 {
		t.Fatalf("malformed decimal diagnostics = %+v", result.Diagnostics)
	}
}

// TestDocumentationCommentsAttachToDeclarationAST verifies source-ordered AST
// attachment for top-level, member, field, variant, and local declarations.
// It also verifies blank-line detachment, grouped documentation blocks, and
// the ordinary-comment status of `///`.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §§5.4–5.5
//   - rules/tooling/formatter.md — "Documentation comment"
func TestDocumentationCommentsAttachToDeclarationAST(t *testing.T) {
	input, err := os.ReadFile("../../testdata/parser/documentation_attachment_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "documentation_attachment_valid.sec")).Parse()
	if result.HasErrors {
		t.Fatalf("documentation fixture errors = %v", result.Diagnostics)
	}

	wantTargets := []string{
		"module:documentation_attachment_valid",
		"type:Record", "field:Value",
		"enum:Mode", "enum-value:Active", "enum-value:Idle",
		"type:Choice", "union-variant:Item",
		"interface:Reader", "function:Read", "interface-property:Size",
		"impl:Record", "init", "function:Read", "property:Size", "let:Default",
		"function:Main", "let:value",
	}
	if len(result.Program.Documentation) != len(wantTargets) {
		t.Fatalf("documentation attachments = %d, want %d: %#v", len(result.Program.Documentation), len(wantTargets), result.Program.Documentation)
	}

	for index, attachment := range result.Program.Documentation {
		got := documentationTargetName(attachment.Declaration)
		if got != wantTargets[index] {
			t.Errorf("attachment %d target = %q, want %q", index, got, wantTargets[index])
		}
		if len(attachment.Comments) == 0 || !strings.HasPrefix(attachment.Comments[0].Lexeme, "/**") {
			t.Errorf("attachment %d does not preserve documentation tokens: %+v", index, attachment.Comments)
		}
		if index > 0 && attachment.Comments[0].Line <= result.Program.Documentation[index-1].Comments[0].Line {
			t.Errorf("attachments are not in source order at %d", index)
		}
	}

	mainAttachment := result.Program.Documentation[len(result.Program.Documentation)-2]
	if len(mainAttachment.Comments) != 2 {
		t.Fatalf("Main documentation group has %d comments, want 2", len(mainAttachment.Comments))
	}
	for _, attachment := range result.Program.Documentation {
		if target := documentationTargetName(attachment.Declaration); target == "field:Ignored" || target == "function:Undocumented" {
			t.Errorf("detached or ordinary comment attached to %s", target)
		}
	}
}

// rules/tooling/formatter.md "Comment attachment" requires parser-owned
// leading, trailing, detached, and documentation relationships.
func TestParserClassifiesAllCommentAttachments(t *testing.T) {
	result := New(lexer.New(`module comments
// leading
let first := 1
let second := 2 // trailing

// detached

let third := 3
/** documented */
fn Read() int { return third }
`)).Parse()
	if result.HasErrors {
		t.Fatalf("parse errors: %+v", result.Diagnostics)
	}
	if len(result.Program.Comments) != 4 {
		t.Fatalf("comment attachments = %#v", result.Program.Comments)
	}
	want := []ast.CommentPlacement{
		ast.CommentLeading,
		ast.CommentTrailing,
		ast.CommentDetached,
		ast.CommentDocumentation,
	}
	for index, placement := range want {
		attachment := result.Program.Comments[index]
		if attachment.Placement != placement {
			t.Errorf("attachment %d placement = %q, want %q", index, attachment.Placement, placement)
		}
		if attachment.Anchor.Type == "" {
			t.Errorf("attachment %d lacks lexical anchor", index)
		}
	}
	if result.Program.Comments[0].Target == nil || result.Program.Comments[3].Target == nil {
		t.Fatalf("attached comments lack AST targets: %#v", result.Program.Comments)
	}
	if result.Program.Comments[2].Target != nil {
		t.Fatalf("detached comment unexpectedly targets %T", result.Program.Comments[2].Target)
	}
}

func documentationTargetName(node ast.Node) string {
	switch node := node.(type) {
	case *ast.ModuleStatement:
		return "module:" + node.Path
	case *ast.TypeDeclStatement:
		return "type:" + node.Name.Value
	case *ast.StructField:
		return "field:" + node.Name.Value
	case *ast.EnumDeclaration:
		return "enum:" + node.Name.Value
	case *ast.EnumValue:
		return "enum-value:" + node.Name.Value
	case *ast.UnionVariant:
		return "union-variant:" + node.Name.Value
	case *ast.InterfaceDeclaration:
		return "interface:" + node.Name.Value
	case *ast.InterfaceProperty:
		return "interface-property:" + node.Name.Value
	case *ast.ImplStatement:
		return "impl:" + node.Target.Name
	case *ast.InitDeclaration:
		return "init"
	case *ast.FunctionDeclaration:
		return "function:" + node.Name.Value
	case *ast.PropertyDeclaration:
		return "property:" + node.Name.Value
	case *ast.LetStatement:
		return "let:" + node.Name.Value
	default:
		return fmt.Sprintf("%T", node)
	}
}

// Rules: rules/foundations/lexical_structure.md — §5.3 "Nested block
// comments" and §20 "Lexical errors".
func TestParserPreservesUnterminatedBlockCommentDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/unterminated_block_comment_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "unterminated_block_comment_invalid.sec")).Parse()
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.LexerUnterminatedBlockComment {
			count++
		}
	}
	if !result.HasErrors || len(result.Diagnostics) != 1 || count != 1 {
		t.Fatalf("unterminated block comment diagnostics = %+v", result.Diagnostics)
	}
}

// TestParserPreservesUnterminatedOrdinaryStringDiagnostic verifies that the
// lexer-owned error does not produce parser or Sema cascades and that parsing
// resumes on the next physical line.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §14.1 "Ordinary strings"
//   - rules/compiler/parser_recovery.md — "Lexer errors"
func TestParserPreservesUnterminatedOrdinaryStringDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/unterminated_ordinary_string_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "unterminated_ordinary_string_invalid.sec")).Parse()
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.LexerUnterminatedOrdinaryString {
			count++
		}
	}
	if !result.HasErrors || len(result.Diagnostics) != 1 || count != 1 {
		t.Fatalf("unterminated ordinary string diagnostics = %+v", result.Diagnostics)
	}
	if len(result.Program.Statements) != 3 {
		t.Fatalf("statements after recovery = %d, want module, invalid let, and following let", len(result.Program.Statements))
	}
}

// TestParserPreservesUnterminatedRawStringDiagnostic verifies that a
// lexer-owned multiline raw-string failure does not acquire parser or Sema
// cascades.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §14.2 "Raw strings"
//   - rules/compiler/parser_recovery.md — "Lexer errors"
func TestParserPreservesUnterminatedRawStringDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/unterminated_raw_string_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "unterminated_raw_string_invalid.sec")).Parse()
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.LexerUnterminatedRawString {
			count++
		}
	}
	if !result.HasErrors || len(result.Diagnostics) != 1 || count != 1 {
		t.Fatalf("unterminated raw string diagnostics = %+v", result.Diagnostics)
	}
}

// TestParserPreservesUnterminatedCharacterLiteralDiagnostic verifies that the
// lexer-owned error does not produce parser or Sema cascades and that parsing
// resumes on the next physical line.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §13 "Character literals"
//   - rules/compiler/parser_recovery.md — "Lexer errors"
func TestParserPreservesUnterminatedCharacterLiteralDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/unterminated_character_literal_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "unterminated_character_literal_invalid.sec")).Parse()
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.LexerUnterminatedCharacterLiteral {
			count++
		}
	}
	if !result.HasErrors || len(result.Diagnostics) != 1 || count != 1 {
		t.Fatalf("unterminated character literal diagnostics = %+v", result.Diagnostics)
	}
	if len(result.Program.Statements) != 3 {
		t.Fatalf("statements after recovery = %d, want module, invalid let, and following let", len(result.Program.Statements))
	}
}

// TestParserPreservesUnterminatedInterpolatedStringDiagnostic verifies that
// lexer-owned interpolation closure errors do not produce parser or Sema
// cascades and that parsing resumes on the next physical line.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §14.3 "Interpolated strings"
//   - rules/compiler/parser_recovery.md — "Lexer errors"
func TestParserPreservesUnterminatedInterpolatedStringDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/unterminated_interpolated_string_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "unterminated_interpolated_string_invalid.sec")).Parse()
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.LexerUnterminatedInterpolatedString {
			count++
		}
	}
	if !result.HasErrors || len(result.Diagnostics) != 1 || count != 1 {
		t.Fatalf("unterminated interpolated string diagnostics = %+v", result.Diagnostics)
	}
	if len(result.Program.Statements) != 3 {
		t.Fatalf("statements after recovery = %d, want module, invalid let, and following let", len(result.Program.Statements))
	}
}

// TestParserPreservesInvalidSourceCharacterDiagnostic verifies one-scalar
// lexer recovery without parser or Sema cascades.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §20 "Lexical errors"
//   - rules/compiler/parser_recovery.md — "Lexer errors"
func TestParserPreservesInvalidSourceCharacterDiagnostic(t *testing.T) {
	input, err := os.ReadFile("../../testdata/lexer/invalid_source_character_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	result := New(lexer.NewWithFile(string(input), "invalid_source_character_invalid.sec")).Parse()
	count := 0
	for _, diagnostic := range result.Diagnostics {
		if diagnostic.ID == diagnostics.LexerInvalidSourceCharacter {
			count++
		}
	}
	if !result.HasErrors || len(result.Diagnostics) != 2 || count != 2 {
		t.Fatalf("invalid source character diagnostics = %+v", result.Diagnostics)
	}
	if len(result.Program.Statements) != 4 {
		t.Fatalf("statements after recovery = %d, want module, invalid token, invalid let, and following let", len(result.Program.Statements))
	}
}

func TestParserPreservesLexerDiagnosticIDs(t *testing.T) {
	tests := []struct {
		name  string
		input string
		id    string
	}{
		{name: "invalid UTF-8", input: string([]byte{'m', 'o', 'd', 'u', 'l', 'e', ' ', 0xff}), id: diagnostics.LexerInvalidUTF8},
		{name: "unexpected BOM", input: "module main\n\uFEFFlet value := 1", id: diagnostics.LexerUnexpectedByteOrderMark},
		{name: "unsupported whitespace", input: "module\u00A0main", id: diagnostics.LexerUnsupportedWhitespace},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := New(lexer.NewWithFile(test.input, "invalid.sec")).Parse()
			for _, diagnostic := range result.Diagnostics {
				if diagnostic.ID == test.id {
					return
				}
			}
			t.Fatalf("missing lexer diagnostic %s in %+v", test.id, result.Diagnostics)
		})
	}
}

func TestInvalidIfInitializerRecoveryPreservesFollowingImplMethods(t *testing.T) {
	input := `module core

impl string {
    fn Compare(other: string) int {
        let minimum := if true {
            1
        } else {
            2
        }
        return 0
    }

    fn StartsWith(prefix: string) bool { return true }
    fn StartsWith(prefix: string) bool { return false }
}`

	result := New(lexer.NewWithFile(input, "sec/core/recovery.sec")).Parse()
	if !result.HasErrors {
		t.Fatal("invalid if initializer should produce a parser diagnostic")
	}
	if len(result.Program.Statements) != 2 {
		t.Fatalf("top-level statements = %d, want module plus impl", len(result.Program.Statements))
	}
	impl, ok := result.Program.Statements[1].(*ast.ImplStatement)
	if !ok {
		t.Fatalf("second statement = %T, want ImplStatement", result.Program.Statements[1])
	}
	if len(impl.Members) != 3 {
		t.Fatalf("impl members = %d, want malformed-body method plus two following methods: %#v", len(impl.Members), impl.Members)
	}
	for index := 1; index < 3; index++ {
		method, ok := impl.Members[index].(*ast.FunctionDeclaration)
		if !ok || method.Name.Value != "StartsWith" {
			t.Fatalf("impl member %d = %#v, want StartsWith method", index, impl.Members[index])
		}
	}
}

func TestParseEnumDefaultMemberMarker(t *testing.T) {
	input := `enum ConnectionState int {
	CONNECTING = 10,
	CONNECTED,
	DISCONNECTED default = 30,
}`

	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)

	declaration, ok := program.Statements[0].(*ast.EnumDeclaration)
	if !ok {
		t.Fatalf("statement = %T, want EnumDeclaration", program.Statements[0])
	}
	if len(declaration.Values) != 3 {
		t.Fatalf("enum values = %d, want 3", len(declaration.Values))
	}
	if declaration.Values[1].Default {
		t.Fatal("CONNECTED unexpectedly marked default")
	}
	value := declaration.Values[2]
	if !value.Default || value.DefaultToken.Lexeme != "default" || value.Initializer == nil {
		t.Fatalf("default enum value = %#v", value)
	}
}

// A type declaration declares exactly one name. `type A, B int` is rejected
// with P2029 without follow-on errors, and the first declaration is retained.
//
// Rules:
//   - rules/foundations/grammar.md — "Named type declaration"
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — § 3.1
func TestParseTypeDeclarationWithSeveralNamesIsRejected(t *testing.T) {
	p := New(lexer.New("type Left, Right, Up int range 0..3\ntype Next int\n"))
	program := p.ParseProgram()
	expectSingleParserDiagnostic(t, p, diagnostics.ParserMultipleTypeDeclarationNames,
		"declare `type Left <Type>` and `type Right <Type>` and `type Up <Type>` separately")
	if len(program.Statements) != 2 {
		t.Fatalf("statements = %d, want the retained declaration and the next one", len(program.Statements))
	}
	first, ok := program.Statements[0].(*ast.TypeDeclStatement)
	if !ok || first.Name.Value != "Left" || first.BaseType == nil || first.BaseType.Name != "int" || first.Contract == nil {
		t.Fatalf("retained declaration = %#v", program.Statements[0])
	}
}

// A try in an if, while, or switch header is bodyless: the following brace
// belongs to the control construct. A handled try inside a call argument of
// the header keeps its handler block.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §11 "`try` in a condition"
//   - rules/control-flow/flowcontrol_while.md — §7 "`try` in a condition"
//   - rules/errors/errorhandling.md — try handlers
func TestParseTryInControlHeaderIsBodyless(t *testing.T) {
	input := `fn Use() Result[int, E] {
	if try Check("x") {
		return Ok(1)
	}
	while try Check("") {
		break
	}
	if Accept(try Parse("x") {
		Err(_) => 0
	}) {
		return Ok(2)
	}
	return Ok(0)
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	body := program.Statements[0].(*ast.FunctionDeclaration).Body.Statements
	ifStmt := body[0].(*ast.IfStatement)
	try, ok := ifStmt.Condition.(*ast.TryExpression)
	if !ok || len(try.Handlers) != 0 || len(ifStmt.Consequence.Statements) != 1 {
		t.Fatalf("if try header = %#v", ifStmt)
	}
	whileStmt := body[1].(*ast.WhileStatement)
	if try, ok := whileStmt.Condition.(*ast.TryExpression); !ok || len(try.Handlers) != 0 {
		t.Fatalf("while try header = %#v", whileStmt.Condition)
	}
	call := body[2].(*ast.IfStatement).Condition.(*ast.CallExpression)
	if nested, ok := call.Arguments[0].(*ast.TryExpression); !ok || len(nested.Handlers) != 1 {
		t.Fatalf("handled try in header call argument = %#v", call.Arguments[0])
	}
}

// Comments inside call arguments, array literals, and parameter lists are
// trivia and never end the list.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §5.5 "Comment preservation"
func TestParseCommentsInsideDelimitedLists(t *testing.T) {
	source := "fn F(\n    // first\n    a: int, // a\n    b: int // b\n) int {\n    let values := [\n        1, // one\n        // lead\n        2 // two\n    ]\n    return Sum(\n        a, // a\n        b // b\n    )\n}\n"
	p := New(lexer.New(source))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	fn := program.Statements[0].(*ast.FunctionDeclaration)
	if len(fn.Parameters) != 2 {
		t.Fatalf("parameters = %d, want 2", len(fn.Parameters))
	}
	values := fn.Body.Statements[0].(*ast.LetStatement).Value.(*ast.ArrayLiteral)
	call := fn.Body.Statements[1].(*ast.ReturnStatement).Value.(*ast.CallExpression)
	if len(values.Elements) != 2 || len(call.Arguments) != 2 || call.ArgumentsOpen.Lexeme != "(" {
		t.Fatalf("array = %d elements, call = %d arguments, open = %q", len(values.Elements), len(call.Arguments), call.ArgumentsOpen.Lexeme)
	}
	if len(program.Comments) == 0 {
		t.Fatal("list comments were not retained as comment attachments")
	}
}

// The verified effect attributes @noPanic and @noAlloc form one attribute set
// in any order, each at most once, without arguments, on functions, methods,
// and extern declarations.
//
// Rules:
//   - rules/foundations/attributes.md — "Attribute attachment", "Duplicate attributes", "Attribute order"
func TestParseEffectGuaranteeAttributeSets(t *testing.T) {
	input := `module main

@noAlloc
@noPanic
fn First() int {
    return 1
}

@noPanic
// comments between attributes do not change attachment
@noAlloc
fn Second() int {
    return 2
}

@noAlloc
extern "C" fn native_length(value: int32) int32

type Reader struct {}

impl Reader {
    @noAlloc
    fn Read(values: int[4]) int {
        return values[0]
    }
}
`
	p := New(lexer.New(input))
	program := p.ParseProgram()
	checkParserErrors(t, p)
	names := func(statement any) []string {
		fn, ok := statement.(*ast.FunctionDeclaration)
		if !ok {
			t.Fatalf("statement = %#v, want a function", statement)
		}
		result := []string{}
		for _, attribute := range fn.Attributes {
			result = append(result, attribute.Name.Value)
		}
		return result
	}
	for index, want := range map[int]string{1: "noAlloc,noPanic", 2: "noPanic,noAlloc", 3: "noAlloc"} {
		if got := strings.Join(names(program.Statements[index]), ","); got != want {
			t.Errorf("statement %d attributes = %s, want %s", index, got, want)
		}
	}
	impl := program.Statements[5].(*ast.ImplStatement)
	if got := strings.Join(names(impl.Members[0]), ","); got != "noAlloc" {
		t.Errorf("method attributes = %s, want noAlloc", got)
	}

	for source, want := range map[string]string{
		"@noAlloc\n@noAlloc\nfn F() void {}\n": "duplicate attribute @noAlloc",
		"@noAlloc(fast)\nfn F() void {}\n":     "@noAlloc does not take arguments",
		"@noAlloc\nlet value := 1\n":           "@noAlloc may only annotate a function, method, interface method requirement or asm statement",
	} {
		parser := New(lexer.New("module main\n" + source))
		parser.ParseProgram()
		if !strings.Contains(strings.Join(parser.Errors(), "\n"), want) {
			t.Errorf("%q errors = %v, want %q", source, parser.Errors(), want)
		}
	}
}

// A bare parameter name without `: Type` and an initializer operator without
// a value keep their declarations: the parameter is retained with an invalid
// type, the binding with an invalid value, and the following statement is
// parsed normally.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Parameter-list recovery", "Missing type", "Invalid AST nodes"
func TestRecoveryRetainsBareParametersAndMissingInitializers(t *testing.T) {
	input := `module main

fn Bare(value, other: int) int {
    let missing :=
    return other
}

fn Following() int {
    let empty :=
}
`
	result := New(lexer.New(input)).Parse()
	messages := []string{}
	for _, diagnostic := range result.Diagnostics {
		messages = append(messages, diagnostic.Message)
	}
	joined := strings.Join(messages, "\n")
	for _, want := range []string{"parameter value needs a type; write `value: Type`", "let missing needs a value after :=", "let empty needs a value after :="} {
		if !strings.Contains(joined, want) {
			t.Errorf("diagnostics = %q, want %q", messages, want)
		}
	}
	if len(messages) != 3 {
		t.Fatalf("diagnostics = %q, want exactly three focused errors", messages)
	}
	bare, ok := result.Program.Statements[1].(*ast.FunctionDeclaration)
	if !ok || len(bare.Parameters) != 2 || bare.Parameters[0].Type == nil || bare.Parameters[1].Type.Name != "int" {
		t.Fatalf("Bare = %#v, want both parameters retained", result.Program.Statements[1])
	}
	if len(bare.Body.Statements) != 2 {
		t.Fatalf("Bare body = %d statements, want the let and the return", len(bare.Body.Statements))
	}
	let, ok := bare.Body.Statements[0].(*ast.LetStatement)
	if !ok {
		t.Fatalf("first statement = %#v, want the retained let", bare.Body.Statements[0])
	}
	if _, invalid := let.Value.(*ast.InvalidExpression); !invalid {
		t.Fatalf("let value = %#v, want an invalid expression", let.Value)
	}
	if _, ok := bare.Body.Statements[1].(*ast.ReturnStatement); !ok {
		t.Fatalf("second statement = %#v, want the return", bare.Body.Statements[1])
	}
	if following, ok := result.Program.Statements[2].(*ast.FunctionDeclaration); !ok || following.Name.Value != "Following" {
		t.Fatalf("Following was not retained: %#v", result.Program.Statements[2])
	}
}

// `return a, b` and a chained assignment `a = b = c` receive one focused
// diagnostic each; the return and the first assignment are retained and the
// enclosing function and following statements and declarations survive.
//
// Rules:
//   - rules/foundations/grammar.md — "Return statement", "Assignment is not expression syntax"
//   - rules/compiler/parser_recovery.md — "Assignment recovery"
func TestFocusedReturnListAndChainedAssignmentRecovery(t *testing.T) {
	input := `module main

fn TwoValues() int {
    return 1, 2
}

fn Chained() void {
    let mut value := 1
    let mut other := 2
    value = other = 3
    other = 4
}

fn After() int {
    return 5
}
`
	result := New(lexer.New(input)).Parse()
	if len(result.Diagnostics) != 2 ||
		result.Diagnostics[0].ID != diagnostics.ParserInvalidStatement || !strings.Contains(result.Diagnostics[0].Message, "return takes one value") ||
		result.Diagnostics[1].ID != diagnostics.ParserInvalidAssignmentExpr || !strings.Contains(result.Diagnostics[1].Message, "cannot be chained") {
		t.Fatalf("diagnostics = %+v, want the focused return-list and chained-assignment errors", result.Diagnostics)
	}
	two := result.Program.Statements[1].(*ast.FunctionDeclaration)
	if ret, ok := two.Body.Statements[0].(*ast.ReturnStatement); !ok || ret.Value == nil || ret.Value.String() != "1" {
		t.Fatalf("TwoValues body = %#v, want `return 1` retained", two.Body.Statements)
	}
	chained := result.Program.Statements[2].(*ast.FunctionDeclaration)
	if len(chained.Body.Statements) != 4 {
		t.Fatalf("Chained body = %d statements, want 4", len(chained.Body.Statements))
	}
	if first, ok := chained.Body.Statements[2].(*ast.AssignmentStatement); !ok || first.Target.String() != "value" {
		t.Fatalf("third statement = %#v, want the first assignment of the chain", chained.Body.Statements[2])
	}
	if after, ok := result.Program.Statements[3].(*ast.FunctionDeclaration); !ok || after.Name.Value != "After" {
		t.Fatalf("After was not retained: %#v", result.Program.Statements[3])
	}
}

// A reserved keyword used as a binding name reports one focused P2011
// diagnostic, and statement recovery keeps the closing brace of the enclosing
// block even when that brace is the last token of the file.
//
// Rules:
//   - rules/foundations/lexical_structure.md — § 7 "Reserved words"
//   - rules/compiler/parser_recovery.md — "General statement synchronization"
func TestReservedBindingNameRecoversAtFinalBrace(t *testing.T) {
	for _, keyword := range []string{"new", "require"} {
		input := "module main\n\nfn First() void {\n    let " + keyword + " := 1\n    let kept := 2\n}\n\nfn Last() void {\n    let " + keyword + " := 1\n}"
		result := New(lexer.New(input)).Parse()
		if len(result.Diagnostics) != 2 {
			t.Fatalf("%s: diagnostics = %+v, want two focused errors and no unterminated body", keyword, result.Diagnostics)
		}
		for _, diagnostic := range result.Diagnostics {
			if diagnostic.ID != diagnostics.ParserMisplacedKeyword || !strings.Contains(diagnostic.Message, "`"+keyword+"` is a reserved keyword and cannot name a binding") {
				t.Fatalf("%s: diagnostic = %+v", keyword, diagnostic)
			}
		}
		first := result.Program.Statements[1].(*ast.FunctionDeclaration)
		if len(first.Body.Statements) != 2 {
			t.Fatalf("%s: First body = %d statements, want the invalid let and the kept let", keyword, len(first.Body.Statements))
		}
		if last, ok := result.Program.Statements[2].(*ast.FunctionDeclaration); !ok || last.Name.Value != "Last" || last.Body == nil {
			t.Fatalf("%s: Last was not retained: %#v", keyword, result.Program.Statements[2])
		}
	}
}

// An argument list left open before the enclosing block's closing brace or a
// later statement, and a function type with a missing parameter or return
// type, each report one diagnostic; the completed arguments, the function
// type's other parameters, the enclosing function, and the following
// declarations are retained.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Argument-list recovery", "Missing type", "Invalid AST nodes", "Recovery goals"
func TestRecoveryRetainsOpenCallsAndBrokenFunctionTypes(t *testing.T) {
	input := `module main

fn OpenCall(value: int) int {
    let wide := int64(value
}

fn OpenCallBeforeStatement(value: int) int {
    let first := Pick(value, 2
    return first
}

fn MissingParameterType(callback: fn(, int) int) void {
}

fn MissingReturnType(callback: fn(int) ) void {
}

fn After() void {
}
`
	result := New(lexer.New(input)).Parse()
	messages := []string{}
	for _, diagnostic := range result.Diagnostics {
		messages = append(messages, diagnostic.Message)
	}
	want := []string{
		"missing ')' to close the call opened at 4:22",
		"missing ')' to close the call opened at 8:22",
		"expected next token to be type, got \"COMMA\"",
		"expected next token to be type, got \"RPAREN\"",
	}
	if len(messages) != len(want) {
		t.Fatalf("diagnostics = %q, want exactly %d", messages, len(want))
	}
	for index, text := range want {
		if !strings.Contains(messages[index], text) {
			t.Errorf("diagnostic %d = %q, want %q", index, messages[index], text)
		}
	}
	names := []string{}
	for _, statement := range result.Program.Statements {
		if function, ok := statement.(*ast.FunctionDeclaration); ok {
			names = append(names, function.Name.Value)
		}
	}
	if strings.Join(names, ",") != "OpenCall,OpenCallBeforeStatement,MissingParameterType,MissingReturnType,After" {
		t.Fatalf("functions = %v, want every declaration retained", names)
	}
	open := result.Program.Statements[2].(*ast.FunctionDeclaration)
	if len(open.Body.Statements) != 2 {
		t.Fatalf("OpenCallBeforeStatement body = %d statements, want the let and the return", len(open.Body.Statements))
	}
	let := open.Body.Statements[0].(*ast.LetStatement)
	if call, ok := let.Value.(*ast.CallExpression); !ok || len(call.Arguments) != 2 {
		t.Fatalf("let value = %#v, want the call with both completed arguments", let.Value)
	}
	parameterType := result.Program.Statements[3].(*ast.FunctionDeclaration).Parameters[0].Type
	if len(parameterType.FunctionParameterTypes) != 2 || parameterType.FunctionParameterTypes[1].Name != "int" {
		t.Fatalf("function type = %#v, want an invalid first parameter type and int", parameterType)
	}
}

func TestParseRejectsLegacyRefParameterSpelling(t *testing.T) {
	cases := map[string]string{
		"fn Read(ref value: int) void {}\n":      "legacy parameter spelling `ref value: Type` is not supported; write `value: ref Type`",
		"fn Write(ref mut value: int) void {}\n": "legacy parameter spelling `ref mut value: Type` is not supported; write `value: ref mut Type`",
	}
	for input, want := range cases {
		p := New(lexer.New(input))
		program := p.ParseProgram()
		errors := p.Errors()
		if len(errors) != 1 || !strings.Contains(errors[0], want) {
			t.Fatalf("errors for %q = %#v, want one containing %q", input, errors, want)
		}
		fn, ok := program.Statements[0].(*ast.FunctionDeclaration)
		if !ok || len(fn.Parameters) != 1 || !fn.Parameters[0].Type.Ref {
			t.Fatalf("legacy parameter should recover as a borrowed parameter: %#v", program.Statements)
		}
	}
	p := New(lexer.New("type Box struct { value: int }\nimpl Box {\n    fn Get(ref self) int { return self.value }\n}\n"))
	p.ParseProgram()
	checkParserErrors(t, p)
}
