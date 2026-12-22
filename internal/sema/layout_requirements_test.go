package sema

import (
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// P24-16..20: Sema types map to layout requirements with canonical identity,
// scalar kind and width, carrier, fields, elements and indirection, and the
// canonical resolver consumes them without any guessed size or alignment.
// Rules: rules/memory/layout.md — §§ 4, 11–13, 18, 19, 25, 39.
func TestLayoutRequirementOf(t *testing.T) {
	analyzer, errors := analyzeArraySourceWithWidth(t, `module main

type Percent int32 range 0..100
type Celsius float64

type Pair struct {
    b: byte,
    n: int64,
    flag: bool,
    values: int32[4],
    name: string,
}
`, 64)
	if len(errors) != 0 {
		t.Fatalf("errors: %s", joinedSemaErrors(errors))
	}

	for name, want := range map[string]struct {
		scalar      layout.ScalarKind
		width       uint16
		targetSized bool
	}{
		"bool": {layout.ScalarBool, 0, false}, "byte": {layout.ScalarByte, 8, false}, "char": {layout.ScalarChar, 8, false},
		"rune": {layout.ScalarRune, 0, false}, "int8": {layout.ScalarSigned, 8, false}, "int128": {layout.ScalarSigned, 128, false},
		"uint256": {layout.ScalarUnsigned, 256, false}, "int": {layout.ScalarSigned, 0, true}, "uint": {layout.ScalarUnsigned, 0, true},
		"float": {layout.ScalarFloat, 0, true}, "float32": {layout.ScalarFloat, 32, false}, "float64": {layout.ScalarFloat, 64, false},
		"decimal": {layout.ScalarDecimal, 64, false}, "decimal128": {layout.ScalarDecimal, 128, false},
	} {
		requirement := LayoutRequirementOf(builtinType(name))
		if requirement.Kind != layout.LayoutScalar || requirement.Scalar != want.scalar || requirement.WidthBits != want.width || requirement.TargetSized != want.targetSized {
			t.Errorf("%s = %+v", name, requirement)
		}
	}

	percent := LayoutRequirementOf(analyzer.types["Percent"])
	if percent.Kind != layout.LayoutNamed || percent.Carrier == nil || percent.Carrier.TypeIdentity != canonicalTypeIdentity(builtinType("int32")) ||
		percent.TypeIdentity == percent.Carrier.TypeIdentity || !strings.Contains(percent.Validity, "RangeContract") {
		t.Fatalf("Percent = %+v", percent)
	}
	celsius := LayoutRequirementOf(analyzer.types["Celsius"])
	if celsius.Kind != layout.LayoutNamed || celsius.Carrier == nil || celsius.Carrier.WidthBits != 64 || celsius.Validity != "" {
		t.Fatalf("Celsius = %+v", celsius)
	}

	pair := LayoutRequirementOf(analyzer.types["Pair"])
	if pair.Kind != layout.LayoutStruct || len(pair.Fields) != 5 {
		t.Fatalf("Pair = %+v", pair)
	}
	for index, name := range []string{"b", "n", "flag", "values", "name"} {
		if pair.Fields[index].Name != name {
			t.Errorf("field %d = %s, want %s (declaration order)", index, pair.Fields[index].Name, name)
		}
	}
	values := pair.Fields[3].Requirement
	if values.Kind != layout.LayoutArray || values.Count == nil || values.Count.Int64() != 4 || values.Element == nil || values.Element.WidthBits != 32 {
		t.Errorf("values = %+v", values)
	}
	if pair.Fields[4].Requirement.Kind != layout.LayoutDescriptor {
		t.Errorf("string field = %+v, want a descriptor", pair.Fields[4].Requirement)
	}

	alignments := layout.ScalarAlignments{
		{Class: layout.IntegerStorage, WidthBits: 8}: 1, {Class: layout.IntegerStorage, WidthBits: 16}: 2,
		{Class: layout.IntegerStorage, WidthBits: 32}: 4, {Class: layout.IntegerStorage, WidthBits: 64}: 8,
		{Class: layout.IntegerStorage, WidthBits: 128}: 16, {Class: layout.IntegerStorage, WidthBits: 256}: 32,
		{Class: layout.BinaryFloatStorage, WidthBits: 32}: 4, {Class: layout.BinaryFloatStorage, WidthBits: 64}: 8,
	}
	resolver, err := layout.NewResolver(layout.ResolvedScalarPlan{TargetOS: "linux", TargetArch: "test", PointerWidthBits: 64, Endianness: layout.LittleEndian}, alignments)
	if err != nil {
		t.Fatal(err)
	}
	if resolved := resolver.Resolve(percent); !resolved.Complete() || resolved.SizeBytes.Int64() != 4 {
		t.Errorf("resolved Percent = %+v", resolved)
	}
	if resolved := resolver.Resolve(pair); resolved.Completeness != layout.LayoutUnsupported || resolved.SizeBytes != nil {
		t.Errorf("resolved Pair = %s %v, want unsupported through its string descriptor", resolved.Completeness, resolved.Missing)
	}
}

// The advisory passes ask for the layout of detached types; a c:: scalar keeps
// the width of the target's C ABI there, or the first question would leave the
// resolver without a layout for it.
// Rules: rules/platform/ffi.md — § 5; rules/memory/layout.md — §§ 4, 18.
func TestDetachedForeignScalarKeepsItsLayout(t *testing.T) {
	p := parser.New(lexer.New("module main\nfn Square(value: c::int) c::int {\n    return value * value\n}\n"))
	program := p.Parse().Program
	analyzer := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: 64, CABI: layout.CModelSysVX8664})
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	for _, name := range []string{"c::int", "c::ushort", "c::double", "c::bool"} {
		requirement := analyzer.LayoutRequirementOf(semanticSnapshotType(analyzer.types[name]))
		if requirement.WidthBits != uint16(analyzer.types[name].BitWidth) && requirement.Scalar != "bool" {
			t.Errorf("%s has width %d", name, requirement.WidthBits)
		}
	}
	fact, ok := analyzer.ResolvedLayoutFactOf(analyzer.types["c::int"])
	if ok && !fact.Layout.Complete() {
		t.Errorf("c::int: %v", fact.Layout.Missing)
	}
}
