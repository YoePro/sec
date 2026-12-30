package sema

import (
	"os"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Rules: rules/tooling/diagnostics.md §§21(1)-(2a),21(7)-(10).
func TestDeadStoresRequireCompleteProof(t *testing.T) {
	for _, test := range []struct {
		file  string
		lines []int
	}{
		{"dead_store_invalid.sec", []int{5, 12, 13, 21, 22, 31, 41}},
		{"dead_store_valid.sec", nil},
	} {
		t.Run(test.file, func(t *testing.T) {
			data, err := os.ReadFile("../../testdata/tooling/" + test.file)
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(string(data), test.file))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzer()
			failures := a.Analyze(program)
			if len(failures) != len(test.lines) {
				t.Fatalf("got %v; want lines %v", failures, test.lines)
			}
			for i, failure := range failures {
				if failure.ID != diagnostics.DeadStore || failure.Severity != diagnostics.SeverityError || failure.Line != test.lines[i] ||
					failure.EndColumn <= failure.Column || failure.Help == "" || failure.Arguments["binding"] == "" ||
					failure.PreviousLine <= failure.Line || failure.RelatedLabel != "overwriting assignment" {
					t.Fatalf("%d: %+v", i, failure)
				}
			}
		})
	}
}

// Rules: rules/tooling/diagnostics.md §§21(1),21(7)-(9).
func TestDeadStoresWithholdUnresolvedAndLibraryFindings(t *testing.T) {
	for _, test := range []struct {
		file            string
		provenance      ast.SourceProvenance
		wantOtherErrors bool
	}{
		{"dead_store_unresolved_invalid.sec", ast.SourceUser, true},
		{"dead_store_invalid.sec", ast.SourceStdlib, false},
		{"dead_store_invalid.sec", ast.SourcePlatform, false},
	} {
		data, err := os.ReadFile("../../testdata/tooling/" + test.file)
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.NewWithFile(string(data), test.file))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		program.SourceProvenance = map[string]ast.SourceProvenance{test.file: test.provenance}
		failures := NewAnalyzer().Analyze(program)
		if (len(failures) > 0) != test.wantOtherErrors {
			t.Fatal(failures)
		}
		for _, failure := range failures {
			if failure.ID == diagnostics.DeadStore {
				t.Fatal("unproven dead store", failure)
			}
		}
	}
}

// Rules: rules/tooling/diagnostics.md §21(7); rules/memory/copy_move.md §§3-4.
func TestDeadStoresRejectNontrivialTypes(t *testing.T) {
	for _, typ := range []Type{
		{Kind: InvalidType}, {Kind: ReferenceType}, {Kind: RawPtrType},
		{Kind: ArrayType}, {Kind: StructType}, {Kind: FunctionType}, {Kind: StringType},
		{Kind: IntType, Named: true}, {Kind: IntType, Declared: true},
		{Kind: IntType, Unit: "m"}, {Kind: IntType, CustomFree: true},
		{Kind: IntType, ExplicitlyNonCopyable: true},
	} {
		if deadStorePrimitive(typ) {
			t.Fatalf("unproven scalar storage: %+v", typ)
		}
	}
}
