package sema

import (
	"os"
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"strings"
	"testing"
)

// Null-test branches establish independent non-null facts for unsafe reference
// conversion, including a copied immutable pointer and early-return/else edges.
// Unproven paths, disjunction and pointer mutation cannot acquire that proof.
// Rules: rules/platform/ffi.md — §11; rules/memory/raw_pointers.md — §§7,18A,32.
func TestRawPointerNonNullConversionProof(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/raw_nonnull/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		p := parser.New(lexer.NewWithFile(source, "nonnull.sec"))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzerWithDepth(depth)
		if errs := a.Analyze(program); len(errs) != 0 {
			t.Fatal(errs)
		}
		want := map[string]bool{"direct": true, "copied": true, "outside": false, "guarded": true, "other": true, "conjunction": true, "unknown": false, "changed": false}
		seen := map[string]bool{}
		for member := range a.rawReferenceConversions {
			line := expressionToken(member).Line
			var name string
			for candidate := range want {
				prefix := source[:strings.Index(source, "let "+candidate+" :=")]
				if strings.Count(prefix, "\n")+1 == line {
					name = candidate
					break
				}
			}
			if name == "" {
				t.Fatal("unexpected conversion", member)
			}
			fact, ok := a.ResolvedRawReferenceConversionOf(member)
			if !ok || fact.NonNullProven != want[name] || fact.Pointer.Kind != RawPtrType || fact.Reference.Kind != ReferenceType {
				t.Fatal(name, fact)
			}
			seen[name] = true
			fact.Reference.Element.Name = "corrupt"
			next, _ := a.ResolvedRawReferenceConversionOf(member)
			if next.Reference.Element.Name != "int" {
				t.Fatal("mutable conversion query")
			}
		}
		if len(seen) != len(want) {
			t.Fatal("missing conversion proof", seen)
		}
		old := a.rawReferenceConversions
		a.Analyze(&ast.Program{})
		for member := range old {
			if _, ok := a.ResolvedRawReferenceConversionOf(member); ok {
				t.Fatal("stale proof after reanalysis")
			}
		}
	}
}

// Null evidence remains a mandatory error, never a successful non-null
// conversion, while missing evidence remains the unsafe caller's obligation.
// Rules: rules/memory/raw_pointers.md — §§7(5–8),18A,34.
func TestRawPointerNullConversionHasNoSuccessProof(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/raw_nonnull/null_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	a, errs := analyzeSourceWithAnalyzerRaw(t, string(data))
	if len(errs) != 1 || errs[0].ID != diagnostics.RawPointerNullDereference {
		t.Fatal(errs)
	}
	if len(a.rawReferenceConversions) != 0 {
		t.Fatal("rejected conversion has success facts")
	}
}
