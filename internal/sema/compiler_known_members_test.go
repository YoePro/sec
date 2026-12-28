package sema

import (
	"os"
	"strings"

	"sec/internal/diagnostics"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// The deliberate .len/.ptr uses retain bootstrap compatibility coverage;
// ordinary source-corpus fixtures use the canonical public member spellings.
// Rules: rules/compiler/compiler_known_members.md — "Legacy lowercase member spellings".
func TestCompilerKnownFundamentalMembers(t *testing.T) {
	input := `
module main

fn Test(text: string, runes: rune[2], ptr: RawPtr[int], amount: decimal) void {
	let canonicalLength: uint := text.Len
	discard canonicalLength
	let migrationLength: uint := text.len
	discard migrationLength
	let valueSize: uint := text.SizeOf
	discard valueSize
	let typeSize: uint := int32.SizeOf
	discard typeSize
	let minimum: int32 := int32.Min
	discard minimum
	let maximum: int32 := int32.Max
	discard maximum
	let bits: uint := int32.Bits
	discard bits
	let decimalScale: int32 := amount.Scale
	discard decimalScale
	let formatted: Result[string, StringError] := true.ToString()
	discard formatted
	let encoded: Result[byte[], CollectionError] := text.ToByteArray()
	discard encoded
	let mut bytes: byte[]
	discard bytes
	let chars: Result[char[], CollectionError] := text.ToCharArray()
	discard chars
	let decoded: Result[rune[], CollectionError] := text.ToRuneArray()
	discard decoded
	let joined: Result[string, StringError] := runes.ToString()
	discard joined
	let fromRunes: Result[string, StringError] := string.FromRuneArray(runes)
	discard fromRunes
	unsafe {
		let address: RawPtr[byte] := text.Ptr
		discard address
		let migrationAddress: RawPtr[byte] := text.ptr
		discard migrationAddress
		let value: int := ptr.Read()
		ptr.Write(value)
	}
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, input), nil)
}

// TestCompilerKnownUniversalToStringAndTextSequences verifies both layers of
// the canonical fallback: every concrete value has ToString, while byte,
// char, and rune sequences retain distinct materialization identities.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "ToString()"
//   - rules/compiler/compiler_known_members.md — "Byte, char, and rune sequence ToString()"
//   - rules/collections/collections.md — §4 "ToString"
func TestCompilerKnownUniversalToStringAndTextSequences(t *testing.T) {
	input := `
module main

type Packet struct { value: int }
type Plain struct { value: int }
type Formatted struct { value: int }

impl Packet {
	fn ToString() Result[string, StringError] {
		return self.value.ToString()
	}
}

impl Formatted {
	fn ToString(format: string) Result[string, StringError] {
		return Ok(format)
	}
}

fn Bytes(bytes: byte[]) Result[string, StringError] {
	return bytes.ToString()
}

fn Chars(chars: ref char[]) Result[string, StringError] {
	return chars.ToString()
}

fn Runes(runes: rune[]) Result[string, StringError] {
	return runes.ToString()
}

fn TypeFallback(values: int[]) Result[string, StringError] {
	return values.ToString()
}

fn ObjectFallback(value: Plain) Result[string, StringError] {
	return value.ToString()
}

fn OverloadDoesNotReplaceFallback(value: Formatted) Result[string, StringError] {
	return value.ToString()
}

fn ExplicitOverloadRemainsCallable(value: Formatted) Result[string, StringError] {
	return value.ToString("custom")
}

fn UserReplacement(packet: Packet) Result[string, StringError] {
	return packet.ToString()
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, input), nil)

	sequenceIDs := []struct {
		element Type
		want    string
	}{
		{element: builtinTypes()["byte"], want: "CKM-TOSTRING-BYTE-SEQUENCE"},
		{element: builtinTypes()["char"], want: "CKM-TOSTRING-CHAR-SEQUENCE"},
		{element: builtinTypes()["rune"], want: "CKM-TOSTRING-RUNE-SEQUENCE"},
		{element: builtinTypes()["int"], want: "CKM-TOSTRING-VALUE"},
	}
	for _, test := range sequenceIDs {
		typ := NewDynamicArrayType(test.element)
		member, ok := compilerKnownMember(typ, "ToString", false)
		if !ok || member.Kind != CompilerKnownMethod || !isToStringResultType(member.Result) || member.ID != test.want {
			t.Fatalf("%s[].ToString = %+v, %v; want %s returning Result[string, StringError]", test.element.Name, member, ok, test.want)
		}
	}
}

// A trusted core primitive may add an overload without losing the universal
// parameterless fallback. The overload's enum argument must go through normal
// method resolution rather than the compiler-known numeric string-format path.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Lookup order"
//   - rules/compiler/compiler_known_members.md — "User-defined ToString()"
func TestCompilerKnownPrimitiveToStringOverloadUsesOrdinaryMethodResolution(t *testing.T) {
	const sourceFile = "sec/core/byte.sec"
	input := `module core

impl byte {
	enum ByteStringFormat {
		Decimal,
		Hexadecimal,
	}

	fn ToString(format: byte.ByteStringFormat) Result[string, StringError] {
		return Ok("formatted")
	}
}

fn Format(value: byte) Result[string, StringError] {
	return value.ToString(byte.ByteStringFormat.Hexadecimal)
}

fn Default(value: byte) Result[string, StringError] {
	return value.ToString()
}

fn Converted(value: char) Result[string, StringError] {
	return byte(value).ToString(byte.ByteStringFormat.Decimal)
}
`
	parsed := parser.New(lexer.NewWithFile(input, sourceFile)).Parse()
	if parsed.HasErrors {
		t.Fatalf("parser errors: %+v", parsed.Diagnostics)
	}
	parsed.Program.SourceProvenance = map[string]ast.SourceProvenance{sourceFile: ast.SourceCore}
	assertSemaErrors(t, NewAnalyzer().Analyze(parsed.Program), nil)
}

func TestCompilerKnownRawPointerVolatileAccess(t *testing.T) {
	analyzer, errors := analyzeSourceWithAnalyzerRaw(t, `
module main

fn Access(pointer: RawPtr[int], value: int) int {
	unsafe {
		pointer.VolatileWrite(value)
		return pointer.VolatileRead()
	}
}
`)
	assertSemaErrors(t, errors, nil)

	wantRegistry := map[string]EffectKind{
		"CKM-RAWPTR-VOLATILE-READ":  EffectVolatileRead,
		"CKM-RAWPTR-VOLATILE-WRITE": EffectVolatileWrite,
	}
	rawPointer := Type{Kind: RawPtrType, Name: "RawPtr", TypeArgs: []Type{builtinTypes()["int"]}}
	for _, member := range CompilerKnownMembersForType(rawPointer, false) {
		effect, wanted := wantRegistry[member.ID]
		if !wanted {
			continue
		}
		if !member.Unsafe || len(member.Effects) != 1 || member.Effects[0] != effect {
			t.Fatalf("volatile registry member %s = %+v", member.ID, member)
		}
		delete(wantRegistry, member.ID)
	}
	if len(wantRegistry) != 0 {
		t.Fatalf("volatile registry entries missing: %v", wantRegistry)
	}

	id := callGraphNodeIDByName(t, analyzer.CallGraph(), "Access")
	effects := analyzer.CallGraph().EffectSummary(id).DirectEffects
	if len(effects) != 2 || effects[0].Kind != EffectVolatileWrite || effects[1].Kind != EffectVolatileRead {
		t.Fatalf("volatile effects = %+v", effects)
	}
}

func TestCompilerKnownRawPointerVolatileAccessRejectsUnsafeVoidAndWrongValue(t *testing.T) {
	input := `
module main

fn Test(pointer: RawPtr[int], opaque: RawPtr[void]) void {
	let outside := pointer.VolatileRead()
	unsafe {
		let noValue := opaque.VolatileRead()
		opaque.VolatileWrite(1)
		pointer.VolatileWrite("wrong")
	}
}
`
	errors := analyzeSourceRaw(t, input)
	for _, fragment := range []string{
		"RawPtr.VolatileRead requires unsafe",
		"RawPtr[void].VolatileRead cannot materialize a value",
		"RawPtr[void].VolatileWrite cannot consume a value",
		"RawPtr.VolatileWrite value must be int, got string",
	} {
		found := false
		for _, err := range errors {
			if strings.Contains(err.Message, fragment) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing error containing %q; errors=%v", fragment, errors)
		}
	}
}

// TestCompilerKnownRequestCancel verifies the symmetric, non-consuming
// cancellation request surface on owning task and thread handles.
//
// Rules:
//   - rules/concurrency/cancellation.md — § 5 "Symmetric task/thread cancellation surface"
//   - rules/concurrency/cancellation.md — § 6(2)–(5) "Relevant Task[T] cancellation surface"
//   - rules/concurrency/cancellation.md — § 7(2)–(4) "Relevant Thread[T] cancellation surface"
func TestCompilerKnownRequestCancel(t *testing.T) {
	input := `
module main

fn Request(taskHandle: Task[int], threadHandle: Thread[int]) void {
	taskHandle.RequestCancel()
	threadHandle.RequestCancel()
	detach taskHandle discard
	detach threadHandle discard
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, input), nil)

	for _, typeName := range []string{"Task", "Thread"} {
		typ := Type{Name: typeName, Kind: StructType, TypeArgs: []Type{builtinTypes()["int"]}}
		member, ok := compilerKnownMember(typ, "RequestCancel", false)
		if !ok {
			t.Fatalf("%s[int].RequestCancel is not registered", typeName)
		}
		if member.Kind != CompilerKnownMethod || member.Result.Kind != VoidType || member.Signature != "fn RequestCancel() void" {
			t.Fatalf("%s[int].RequestCancel = %+v", typeName, member)
		}
	}
}

// TestCompilerKnownRequestCancelRejectsArguments keeps RequestCancel's exact
// zero-argument source signature synchronized for both handle families.
//
// Rules:
//   - rules/concurrency/cancellation.md — § 6(2) "Relevant Task[T] cancellation surface"
//   - rules/concurrency/cancellation.md — § 7(2) "Relevant Thread[T] cancellation surface"
func TestCompilerKnownRequestCancelRejectsArguments(t *testing.T) {
	input := `
module main

fn Invalid(taskHandle: ref Task[int], threadHandle: ref Thread[int]) void {
	taskHandle.RequestCancel(true)
	threadHandle.RequestCancel(false)
}
`
	errors := analyzeSourceRaw(t, input)
	for _, fragment := range []string{
		"Task[int].RequestCancel expects 0 arguments, got 1",
		"Thread[int].RequestCancel expects 0 arguments, got 1",
	} {
		found := false
		for _, err := range errors {
			if strings.Contains(err.Message, fragment) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing error containing %q; errors=%v", fragment, errors)
		}
	}
}

func TestCompilerKnownCollectionPropertiesAndMethods(t *testing.T) {
	input := `
module main

fn Test(values: int[], view: ref mut int[], users: list[int], entries: map[int, string], members: set[int]) Result[void, CollectionError] {
	let arrayLength: uint := values.Len
	discard arrayLength
	let empty: bool := values.IsEmpty
	discard empty
	let bytes: uint := view.SizeOf
	discard bytes
	let listLength: uint := users.Len
	discard listLength
	let mapLength: uint := entries.Len
	discard mapLength
	let setLength: uint := members.Len
	discard setLength
	let listCount: uint := len(users)
	discard listCount
	let mapCount: uint := len(entries)
	discard mapCount
	let setCount: uint := len(members)
	discard setCount
	view.Fill(3)
	view.Reverse()
	try values.Append(4)
	let removed: Option[int] := values.RemoveAt(0)
	discard removed
	values.Clear()
	unsafe {
		let data: RawPtr[int] := values.Ptr
		discard data
	}
	return Ok()
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, input), nil)
}

// TestCompilerKnownStaticShapedFacts verifies that statically determined Rank,
// Shape, and Len facts have their canonical property result types.
//
// Rules:
//   - rules/collections/shaped-types.md — § 3.1–3.5 "Shaped type families"
//   - rules/collections/shaped-types.md — § 5 "Rank, Shape, and Len"
//   - rules/corrections/applied/compiler_known_members-shaped-correction-20260813.md — "Required read-only shaped properties"
func TestCompilerKnownStaticShapedFacts(t *testing.T) {
	input := `
module main

fn Inspect(v: vector[int, 4], m: matrix[int, 3, 4], t: tensor[int, 2, 3, 4], view: ref tensor_view[int, 3]) void {
	let vectorRank: uint := v.Rank
	discard vectorRank
	let vectorShape: Shape[1] := v.Shape
	discard vectorShape
	let vectorStrides: Strides[1] := v.Strides
	discard vectorStrides
	let vectorContiguous: bool := v.IsContiguous
	discard vectorContiguous
	let vectorLen: uint := v.Len
	discard vectorLen
	let matrixRank: uint := m.Rank
	discard matrixRank
	let matrixShape: Shape[2] := m.Shape
	discard matrixShape
	let matrixStrides: Strides[2] := m.Strides
	discard matrixStrides
	let matrixContiguous: bool := m.IsContiguous
	discard matrixContiguous
	let matrixLen: uint := m.Len
	discard matrixLen
	let tensorRank: uint := t.Rank
	discard tensorRank
	let tensorShape: Shape[3] := t.Shape
	discard tensorShape
	let tensorStrides: Strides[3] := t.Strides
	discard tensorStrides
	let tensorContiguous: bool := t.IsContiguous
	discard tensorContiguous
	let tensorLen: uint := t.Len
	discard tensorLen
	let viewRank: uint := view.Rank
	discard viewRank
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, input), nil)

	matrix := builtinTypes()["matrix"]
	matrix.TypeArgs = []Type{builtinTypes()["int"]}
	matrix.ConstArgs = []int64{3, 4}
	for _, static := range []bool{false, true} {
		rank, ok := compilerKnownMember(matrix, "Rank", static)
		if !ok || rank.Kind != CompilerKnownProperty || rank.Result.Kind != UintType || !strings.Contains(rank.Documentation, "2") {
			t.Fatalf("matrix Rank (static=%v) = %+v, %v", static, rank, ok)
		}
		shape, ok := compilerKnownMember(matrix, "Shape", static)
		if !ok || shape.Kind != CompilerKnownProperty || typeDisplayName(shape.Result) != "Shape[2]" ||
			shape.Signature != "property Shape: Shape[2]" || !strings.Contains(shape.Documentation, "[3, 4]") {
			t.Fatalf("matrix Shape (static=%v) = %+v, %v", static, shape, ok)
		}
		strides, stridesOK := compilerKnownMember(matrix, "Strides", static)
		if static {
			if stridesOK {
				t.Fatalf("matrix type must not expose instance Strides: %+v", strides)
			}
		} else if strides.Kind != CompilerKnownProperty || typeDisplayName(strides.Result) != "Strides[2]" ||
			strides.Signature != "property Strides: Strides[2]" || !strings.Contains(strides.Documentation, "[4, 1]") {
			t.Fatalf("matrix Strides = %+v, %v", strides, stridesOK)
		}
		contiguous, contiguousOK := compilerKnownMember(matrix, "IsContiguous", static)
		if static {
			if contiguousOK {
				t.Fatalf("matrix type must not expose instance IsContiguous: %+v", contiguous)
			}
		} else if contiguous.Kind != CompilerKnownProperty || contiguous.Result.Kind != BoolType ||
			contiguous.Signature != "property IsContiguous: bool" || !strings.Contains(contiguous.Documentation, "true") {
			t.Fatalf("matrix IsContiguous = %+v, %v", contiguous, contiguousOK)
		}
		length, ok := compilerKnownMember(matrix, "Len", static)
		if !ok || length.Kind != CompilerKnownProperty || length.Result.Kind != UintType || !strings.Contains(length.Documentation, "12") {
			t.Fatalf("matrix Len (static=%v) = %+v, %v", static, length, ok)
		}
	}

	view := builtinTypes()["tensor_view"]
	view.TypeArgs = []Type{builtinTypes()["int"]}
	view.ConstArgs = []int64{3}
	if _, ok := compilerKnownMember(view, "Rank", true); !ok {
		t.Fatal("tensor_view type must expose its statically known Rank")
	}
	if _, ok := compilerKnownMember(view, "Len", true); ok {
		t.Fatal("tensor_view type must not synthesize a runtime Len")
	}
	if _, ok := compilerKnownMember(view, "Shape", true); ok {
		t.Fatal("tensor_view type must not synthesize a runtime Shape")
	}
}

func TestCompilerKnownAppendAcceptsTypedStructLiteralUnderTry(t *testing.T) {
	input := `
module main

type Message struct {
	Message: string,
	ID: string,
	OtherData: string,
}

fn Add(messages: Message[]) Result[void, CollectionError] {
	try messages.Append(Message {
		Message: "abc",
		ID: "P1230",
		OtherData: "asdgh",
	})
	return Ok()
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, input), nil)
}

func TestCompilerKnownContextualFill(t *testing.T) {
	input := `
module main

fn Test() Result[void, CollectionError] {
	let fixed: int[3] := fill(7)
	let owned: int[] := try fill(7, 3)
	let text: string := try fill("=", 4)
	discard fixed
	discard owned
	discard text
	return Ok()
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, input), nil)
}

func TestCompilerKnownLibraryCollectionMethods(t *testing.T) {
	input := `
module main

fn Compare(left: int, right: int) int {
	return left - right
}

fn Test(users: list[int], entries: map[int, string], members: set[int], other: set[int]) Result[void, CollectionError] {
	let capacity: uint := users.Capacity
	try users.Append(1)
	let inserted: bool := try users.Insert(0, 2)
	let removed: Option[int] := users.RemoveAt(0)
	let removedValue: bool := users.Remove(2)
	let contains: bool := users.Contains(3)
	let index: Option[uint] := users.IndexOf(3)
	users.Reverse()
	users.Sort()
	users.SortBy(Compare)

	let entry: Option[string] := entries.Remove(1)
	let hasKey: bool := entries.ContainsKey(1)
	entries.Clear()

	let added: bool := try members.Add(1)
	let setRemoved: bool := members.Remove(1)
	let setContains: bool := members.Contains(1)
	let combined: set[int] := try members.Union(other)
	let common: set[int] := try members.Intersection(other)
	let difference: set[int] := try members.Difference(other)
	let symmetric: set[int] := try members.SymmetricDifference(other)
	members.Clear()

	discard capacity
	discard inserted
	discard removed
	discard removedValue
	discard contains
	discard index
	discard entry
	discard hasKey
	discard added
	discard setRemoved
	discard setContains
	discard combined
	discard common
	discard difference
	discard symmetric
	return Ok()
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, input), nil)
}

// rules/compiler/compiler_known_members.md "Named and related types" allows a
// named string representation to use eligible privileged-core string members
// while retaining its nominal type.
func TestNamedStringInheritsPrivilegedCoreMembers(t *testing.T) {
	const sourceFile = "/tmp/sec-test/sec/core/string.sec"
	data, err := os.ReadFile("../../testdata/sema/string_contracts/privileged_members.sec")
	if err != nil {
		t.Fatal(err)
	}
	input := string(data)

	l := lexer.NewWithFile(input, sourceFile)
	p := parser.New(l)
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	program.SourceProvenance = map[string]ast.SourceProvenance{sourceFile: ast.SourceCore}
	assertSemaErrors(t, NewAnalyzer().Analyze(program), nil)
}

func TestCompilerKnownArenaMembers(t *testing.T) {
	input := `
module main

fn Test(buffer: ref mut byte[]) void {
	let mut borrowed := Arena.FromBuffer(buffer)
	let one := borrowed.New[int]()
	discard one
	let many := borrowed.Alloc[int](2u)
	discard many
	borrowed.Reset()
	borrowed.Release()

	let fixed := Arena.WithCapacity(1024u)
	let growable := Arena.Growable(1024u)
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, input), nil)
}

func TestCompilerKnownMemberValidation(t *testing.T) {
	input := `
module main

fn Test(text: string, ptr: RawPtr[int], shared: ref byte[], number: int) void {
	let badLength := number.Len
	let badConversion := text.ToRuneArray(1)
	let unsafeRead := ptr.Read()
	let badArena := Arena.FromBuffer(shared)
}
`
	errors := analyzeSourceRaw(t, input)
	if len(errors) != 4 {
		t.Fatalf("wrong sema error count. got=%d want=4 errors=%v", len(errors), errors)
	}
}

func TestCompilerKnownCanonicalPropertyAndCollectionRestrictions(t *testing.T) {
	input := `
module main

fn Test(text: string, entries: map[int, string]) void {
	let calledValueSize := text.SizeOf()
	let calledTypeSize := int32.SizeOf()
	let removedGlobalSize := SizeOf(int32)
	let contextless := fill(1)
	unsafe {
		let mapPointer := entries.Ptr
	}
}
`
	errors := analyzeSourceRaw(t, input)
	for _, fragment := range []string{
		"unknown function or type text.SizeOf",
		"unknown function or type int32.SizeOf",
		"unknown function or type SizeOf",
		"fill requires an explicit array or string target type",
		"unknown member Ptr on map[int, string]",
	} {
		found := false
		for _, err := range errors {
			if strings.Contains(err.Message, fragment) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing error containing %q; errors=%v", fragment, errors)
		}
	}
}

func TestCompilerKnownRegistryHasStableRequiredIDs(t *testing.T) {
	stringMembers := CompilerKnownMembersForType(builtinTypes()["string"], false)
	want := map[string]bool{
		"CKM-PTR-VALUE":          false,
		"CKM-LEN-STRING":         false,
		"CKM-SIZEOF-VALUE":       false,
		"CKM-TOSTRING-STRING":    false,
		"CKM-STRING-TOBYTEARRAY": false,
		"CKM-STRING-TOCHARARRAY": false,
		"CKM-STRING-TORUNEARRAY": false,
	}
	for _, member := range stringMembers {
		if _, exists := want[member.ID]; exists {
			want[member.ID] = true
		}
	}
	for id, found := range want {
		if !found {
			t.Fatalf("compiler-known registry is missing %s", id)
		}
	}
}

func TestCompilerKnownGlobalRegistryHasStableRequiredIDs(t *testing.T) {
	want := map[string]string{
		"len":                    "CKF-LEN",
		"fill":                   "CKF-FILL",
		"__StringSliceUnchecked": "CKF-STRING-SLICE-UNCHECKED",
	}
	for _, function := range CompilerKnownFunctions() {
		if id, ok := want[function.Name]; ok {
			if function.ID != id {
				t.Fatalf("compiler-known function %s ID = %q, want %q", function.Name, function.ID, id)
			}
			delete(want, function.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("compiler-known global registry is missing %v", want)
	}
	if _, exists := compilerKnownFunction("SizeOf"); exists {
		t.Fatal("removed global SizeOf must not remain in the compiler-known function registry")
	}
}

func TestCompilerKnownStringSliceIsInternalAndTyped(t *testing.T) {
	known, ok := compilerKnownFunction("__StringSliceUnchecked")
	if !ok {
		t.Fatal("missing compiler-known string slice operation")
	}
	if !known.Internal {
		t.Fatal("compiler-known string slice operation must be internal")
	}
	if known.OwnerFile != "sec/core/string.sec" {
		t.Fatalf("compiler-known string slice owner = %q", known.OwnerFile)
	}
	if known.Result.Kind != StringType || len(known.Parameters) != 3 {
		t.Fatalf("unexpected string slice signature: %#v", known)
	}
	want := []TypeKind{StringType, UintType, UintType}
	for index, parameter := range known.Parameters {
		if parameter.Type.Kind != want[index] {
			t.Fatalf("parameter %d has kind %s, want %s", index, parameter.Type.Kind, want[index])
		}
	}
}

// TestRemovedGlobalSizeOfMayBeDeclaredAsOrdinaryFunction verifies that only
// the instance and associated SizeOf properties retain compiler authority.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "SizeOf"
//   - rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — §§ 12 and 22.3
func TestRemovedGlobalSizeOfMayBeDeclaredAsOrdinaryFunction(t *testing.T) {
	input := `
module main

fn SizeOf(value: int) uint {
	return 0u
}

fn UseUserSizeOf() uint {
	return SizeOf(1)
}

fn fill(value: int) int {
	return value
}
`
	errors := analyzeSourceRaw(t, input)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "function fill is compiler-known and cannot be declared") {
		t.Fatalf("errors = %v, want only compiler-known fill redeclaration", errors)
	}
	for _, err := range errors {
		if strings.Contains(err.Message, "function SizeOf is compiler-known") {
			t.Fatalf("removed global SizeOf remains reserved: %v", errors)
		}
	}
}

func TestCompilerKnownRegistryCoversCanonicalCollectionSurface(t *testing.T) {
	intType := builtinTypes()["int"]
	dynamic := compilerKnownDynamicArray(intType)
	dynamicWant := map[string]bool{
		"CKM-LEN-ARRAY":              false,
		"CKM-ISEMPTY-ARRAY":          false,
		"CKM-PTR-VALUE":              false,
		"CKM-SIZEOF-VALUE":           false,
		"CKM-DYNAMIC-ARRAY-APPEND":   false,
		"CKM-DYNAMIC-ARRAY-CLEAR":    false,
		"CKM-DYNAMIC-ARRAY-REMOVEAT": false,
	}
	for _, member := range CompilerKnownMembersForType(dynamic, false) {
		if _, ok := dynamicWant[member.ID]; ok {
			dynamicWant[member.ID] = true
		}
		if member.Name == "SizeOf" && member.Kind != CompilerKnownProperty {
			t.Fatalf("value SizeOf kind = %q, want property", member.Kind)
		}
	}
	for id, found := range dynamicWant {
		if !found {
			t.Fatalf("dynamic-array registry is missing %s", id)
		}
	}

	mapType := builtinTypes()["map"]
	mapType.TypeArgs = []Type{intType, builtinTypes()["string"]}
	for _, member := range CompilerKnownMembersForType(mapType, false) {
		if member.Name == "Ptr" {
			t.Fatal("map must not expose compiler-known Ptr")
		}
	}

	for _, member := range CompilerKnownMembersForType(builtinTypes()["int32"], true) {
		if member.Name == "SizeOf" && member.Kind != CompilerKnownProperty {
			t.Fatalf("type SizeOf kind = %q, want property", member.Kind)
		}
	}
}

// A user impl member named SizeOf cannot replace the authoritative
// compiler-known layout property, whether declared as a method, property, or
// static member, while the canonical property forms keep resolving.
//
// Rules:
//   - rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — §§ 23(3), 25(1)–(2), 26
//   - rules/compiler/compile_time_evaluation.md — § 16 "SizeOf"
func TestUserSizeOfReplacementIsRejected(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main

type Point struct {
    x: int,
}

impl Point {
    property SizeOf: uint {
        get {
            return 1
        }
    }
    fn SizeOf() uint {
        return 2
    }
    static property SizeOf: uint {
        get {
            return 3
        }
    }
}

fn Use(point: Point) uint {
    return point.SizeOf + Point.SizeOf
}
`)
	if len(errors) != 3 {
		t.Fatalf("errors = %v, want three S1070 rejections", errors)
	}
	for _, err := range errors {
		if err.ID != diagnostics.AuthoritativeMemberReplacement || !strings.Contains(err.Message, "authoritative compiler-known property for Point") || err.Help == "" {
			t.Fatalf("error = %+v, want S1070 with category explanation", err)
		}
	}
	definition, ok := diagnostics.Lookup(diagnostics.AuthoritativeMemberReplacement)
	if !ok || definition.Name != "members.authoritative-compiler-property" || !definition.Mandatory {
		t.Fatalf("S1070 definition = %+v", definition)
	}
}

// Registry entries carry an explicit semantic-authority category: ToString()
// is the replaceable fallback, compiler-known properties are authoritative,
// and compiler-known methods are operations. Authoritative properties are
// protected only on receivers where they apply.
//
// Rules:
//   - rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — §§ 6, 7, 11, 22, 23(3)
func TestCompilerKnownRegistryCategoriesDeterminePolicy(t *testing.T) {
	intType := builtinTypes()["int"]
	values := NewDynamicArrayType(intType)
	cases := []struct {
		typ      Type
		name     string
		static   bool
		category CompilerKnownMemberCategory
	}{
		{values, "ToString", false, CompilerProvidedFallbackMember},
		{values, "SizeOf", false, AuthoritativeCompilerSemanticProperty},
		{intType, "SizeOf", true, AuthoritativeCompilerSemanticProperty},
		{values, "Len", false, AuthoritativeCompilerSemanticProperty},
	}
	for _, test := range cases {
		member, ok := compilerKnownMember(test.typ, test.name, test.static)
		if !ok || member.Category != test.category {
			t.Fatalf("%s.%s category = %q (%v), want %q", typeDisplayName(test.typ), test.name, member.Category, ok, test.category)
		}
	}
	if !CompilerProvidedFallbackMember.UserReplacementPermitted() || AuthoritativeCompilerSemanticProperty.UserReplacementPermitted() {
		t.Fatal("replacement policy does not follow the category")
	}
	for _, member := range CompilerKnownMembersForType(values, false) {
		if member.Category == "" {
			t.Fatalf("member %s has no category", member.ID)
		}
	}

	errors := analyzeSourceRaw(t, `module main

type Bag struct {
    count: uint,
}

impl Bag {
    property Len: uint {
        get {
            return self.count
        }
    }
}

type Bytes byte[]

impl Bytes {
    property Len: uint {
        get {
            return 0
        }
    }
}
`)
	if len(errors) != 1 || errors[0].ID != diagnostics.AuthoritativeMemberReplacement || !strings.Contains(errors[0].Message, "Len is an authoritative compiler-known property for Bytes") {
		t.Fatalf("errors = %v, want only the named-array Len replacement rejected", errors)
	}
}

// Registry entries carry an explicit semantic-authority category: ToString()
// is a replaceable fallback, SizeOf an authoritative property, and a
// compiler-known method an operation. A user member is rejected only where an
// authoritative property applies, so an ordinary struct may declare Len.
//
// Rules:
//   - rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md — §§ 6, 7, 11, 20, 22, 23(3)
func TestCompilerKnownRegistryCategoriesDrivePolicy(t *testing.T) {
	text := builtinTypes()["string"]
	cases := []struct {
		typ      Type
		name     string
		static   bool
		category CompilerKnownMemberCategory
	}{
		{text, "ToString", false, CompilerProvidedFallbackMember},
		{text, "SizeOf", false, AuthoritativeCompilerSemanticProperty},
		{builtinTypes()["int32"], "SizeOf", true, AuthoritativeCompilerSemanticProperty},
		{text, "Len", false, AuthoritativeCompilerSemanticProperty},
	}
	for _, test := range cases {
		member, ok := compilerKnownMember(test.typ, test.name, test.static)
		if !ok || member.Category != test.category {
			t.Fatalf("%s.%s category = %q (%v), want %q", test.typ.Name, test.name, member.Category, ok, test.category)
		}
	}
	if !CompilerProvidedFallbackMember.UserReplacementPermitted() || AuthoritativeCompilerSemanticProperty.UserReplacementPermitted() {
		t.Fatal("replacement policy does not follow the category")
	}
	assertSemaErrors(t, analyzeSourceRaw(t, `module main

type Queue struct {
    count: int,
}

impl Queue {
    property Len: int {
        get {
            return self.count
        }
    }
}
`), nil)
}

// string.FromRuneArray materializes a new string and can fail, so a handled
// try over it is valid and a bare string binding is not.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — `FromRuneArray`
//   - sec/core/string.sec — FromRuneArray declaration
func TestStringConstructorsReturnStringErrorResult(t *testing.T) {
	errors := analyzeSourceRaw(t, `
module main

enum EncodeError error {
    Invalid,
}

fn Encode(runes: ref rune[]) Result[string, EncodeError] {
    let text := try string.FromRuneArray(runes) {
        Err(_) => return Err(EncodeError.Invalid)
    }
    return Ok(text)
}

fn Plain(runes: ref rune[]) string {
    let text: string := string.FromRuneArray(runes)
    return text
}
`)
	if len(errors) != 1 || !strings.Contains(errors[0].Message, "Result[string, StringError]") {
		t.Fatalf("expected only the bare string binding to be rejected, got %+v", errors)
	}
}

// Static materializers retain distinct stable IDs and borrowed signatures,
// while private materialization stays core-only and bytes.ToString is a summary.
// Rules: rules/corrections/applied/md109-core-string-materialization-correction-20261121.md
// — §§1–2,8,10.2; compiler_known_members.md — Internal core string materialization.
func TestRegistryStringMaterializers(t *testing.T) {
	for _, constructor := range []struct{ name, id, element, parameter string }{
		{"FromByteArray", "CKM-STRING-FROMBYTEARRAY", "byte", "data"},
		{"FromRuneArray", "CKM-STRING-FROMRUNEARRAY", "rune", "data"},
		{"Concat", "CKM-STRING-CONCAT", "string", "parts"},
	} {
		member, ok := compilerKnownMember(builtinType("string"), constructor.name, true)
		if !ok || member.ID != constructor.id || member.Kind != CompilerKnownAssociatedFunction || !isToStringResultType(member.Result) {
			t.Fatalf("bad static materializer: %+v", member)
		}
		if _, ok := compilerKnownMember(builtinType("string"), constructor.name, false); ok {
			t.Fatalf("materializer exposed as instance member: %s", constructor.name)
		}
		info := compilerKnownSyntheticCatalog[constructor.id]
		want := "static fn " + constructor.name + "(" + constructor.parameter + ": ref " + constructor.element + "[]) Result[string, StringError]"
		if info.Signature != want {
			t.Fatalf("signature %q, want %q", info.Signature, want)
		}
	}
	known, ok := compilerKnownFunction("_stringFromUtf8")
	if !ok || !known.Internal || !isToStringResultType(known.Result) {
		t.Fatalf("internal string materialization registry entry is wrong: %+v", known)
	}
	info := compilerKnownSyntheticCatalog["CKM-TOSTRING-BYTE-SEQUENCE"]
	if !strings.Contains(info.Documentation, "never UTF-8 decoding") || !strings.Contains(info.Documentation, "string.FromByteArray") {
		t.Fatalf("byte ToString docs imply decoding: %q", info.Documentation)
	}
}

// TestStringToCharArrayIsByteMaterialization checks the source contract of
// MD-073: ToCharArray returns Result[char[], CollectionError] like
// ToByteArray, propagates with try, and does not make char[] and byte[]
// interchangeable.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "`ToCharArray()`"
//   - rules/library/core-library.md — § 5.3
//   - rules/corrections/applied/MD-073-string-to-char-array-byte-preserving-correction-20261031.md — § 6
func TestStringToCharArrayIsByteMaterialization(t *testing.T) {
	valid := `
module main

fn Chars(text: string) Result[char[], CollectionError] {
	let chars := try text.ToCharArray()
	return Ok(chars)
}

fn Bytes(text: string) Result[byte[], CollectionError] {
	let bytes := try text.ToByteArray()
	return Ok(bytes)
}
`
	assertSemaErrors(t, analyzeSourceRaw(t, valid), nil)

	for _, test := range []struct{ name, body string }{
		{"no infallible form", `let chars: char[] := text.ToCharArray()`},
		{"no char to byte array", `let bytes: Result[byte[], CollectionError] := text.ToCharArray()`},
		{"no byte to char array", `let chars: Result[char[], CollectionError] := text.ToByteArray()`},
		{"no StringError channel", `let chars: Result[char[], StringError] := text.ToCharArray()`},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := "module main\n\nfn Test(text: string) void {\n\t" + test.body + "\n}\n"
			if errors := analyzeSourceRaw(t, input); len(errors) == 0 {
				t.Fatalf("%s accepted", test.body)
			}
		})
	}
}
