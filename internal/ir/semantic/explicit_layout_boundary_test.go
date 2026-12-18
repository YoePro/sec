package semantic

import (
	"math/big"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

// A struct with MD-019 modifiers builds and is marked ExplicitLayout, so
// every physical consumer takes the resolver's explicit layout record and
// none silently uses natural placement; a plain struct is not marked.
// Rules: MD-019 correction § 11(2); rules/declarations/struct.md — § 15A;
// rules/memory/layout.md — §§ 47.3(4), 47.5.
func TestExplicitLayoutStructIsMarked(t *testing.T) {
	explicit := func(source string) bool {
		_, module, err := buildWithPlan(t, source, 64)
		if err != nil {
			t.Fatal(err)
		}
		for _, definition := range module.Structs {
			if definition.Name == "Header" {
				return definition.ExplicitLayout
			}
		}
		t.Fatalf("no Header struct in %s", source)
		return false
	}
	for _, declaration := range []string{
		"type Header struct pack(1) { tag: uint8, size: uint32 }",
		"type Header struct minAlign(16) { tag: uint8, size: uint32 }",
		"type Header struct { tag: uint8, size: uint32 byteOffset(8) }",
		"type Header struct { tag: uint8 minAlign(4), size: uint32 }",
	} {
		source := "module main\n\n" + declaration + "\n\nfn Size(header: Header) uint32 {\n    return header.size\n}\n"
		if !explicit(source) {
			t.Errorf("%s: not marked ExplicitLayout", declaration)
		}
	}
	plain := "module main\n\ntype Header struct { tag: uint8, size: uint32 }\n\nfn Size(header: Header) uint32 {\n    return header.size\n}\n"
	if explicit(plain) {
		t.Error("a plain struct is marked ExplicitLayout")
	}
}

// Struct records carry the resolver's field sizes, so non-overlap is
// checked against recorded facts; a record whose field runs into the next
// one fails verification.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 43;
// rules/declarations/struct.md — § 15A(5).
func TestStructRecordsCarryNonOverlappingFieldSizes(t *testing.T) {
	source := "module main\n\ntype Header struct pack(1) { tag: uint8, size: uint32, flags: uint16 }\n\nfn Size() uint32 {\n    let mut header := Header{tag: 1, size: 2, flags: 3}\n    header.size = 4\n    return header.size\n}\n"
	p := parser.New(lexer.NewWithFile(source, "packed.sec"))
	program := p.ParseProgram()
	if errors := p.Errors(); len(errors) != 0 {
		t.Fatal(errors)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	analyzer := sema.NewAnalyzerWithScalarPlan(plan)
	if errors := analyzer.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(program, analyzer, BuildOptions{RequestedModule: "main", MaxPackage: 23})
	if err != nil {
		t.Fatal(err)
	}
	index := -1
	for i, record := range module.Layouts {
		if len(record.FieldOffsets) == 3 {
			index = i
		}
	}
	if index < 0 {
		t.Fatal("no Header record")
	}
	record := module.Layouts[index]
	var sizes []string
	for _, size := range record.FieldSizes {
		sizes = append(sizes, size.String())
	}
	if strings.Join(sizes, ",") != "1,4,2" {
		t.Fatalf("field sizes = %v, want 1,4,2", sizes)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	module.Layouts[index].FieldSizes = []*big.Int{big.NewInt(2), big.NewInt(4), big.NewInt(2)}
	if err := Verify(module); err == nil || !strings.Contains(err.Error(), "field 0 ends at 2, beyond 1") {
		t.Fatalf("an overlapping field was accepted: %v", err)
	}
}
