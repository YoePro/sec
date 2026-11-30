package secmlir

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

// TestStaticOwnershipReplacement preserves static identity and ordinary
// replacement without availability flags, implicit copies or reinitialization.
// Rules: rules/compiler/semantic_ir.md § 28(7); rules/declarations/static.md § 5A;
// rules/corrections/applied/MD-130-static-storage-ownership-correction-2026-11-30-20261130.md §§ 4, 6(4), 7 (MD130-44).
func TestStaticOwnershipReplacement(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source, err := os.ReadFile("../../../testdata/semantic_ir/static_ownership.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			parsed := parser.New(lexer.NewWithFile(string(source), "static_ownership.sec")).Parse()
			if parsed.HasErrors {
				t.Fatal(parsed.Diagnostics)
			}
			analyzer := sema.NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
			if diagnostics := analyzer.Analyze(parsed.Program); len(diagnostics) != 0 {
				t.Fatal(diagnostics)
			}
			module, err := semantic.Build(parsed.Program, analyzer, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 17})
			if err != nil {
				t.Fatal(err)
			}
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			var replacement *semantic.Function
			for _, fn := range module.Functions {
				if fn.Name == "Replace" {
					replacement = fn
				}
			}
			if replacement == nil {
				t.Fatal("missing replacement function")
			}
			stores := 0
			for _, block := range replacement.Blocks {
				for _, op := range block.Operations {
					switch op.Kind {
					case semantic.OpStaticStore:
						stores++
					case semantic.OpStaticLoad, semantic.OpStructReplaceField, semantic.OpConstInt, semantic.OpReturn:
					default:
						t.Fatalf("replacement synthesized %s", op.Kind)
					}
				}
			}
			if stores != 2 || len(replacement.Storages) != 0 {
				t.Fatalf("replacement stores=%d storages=%v", stores, replacement.Storages)
			}
			output, err := EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 13})
			if err != nil {
				t.Fatal(err)
			}
			for _, lower := range []bool{false, true} {
				args := []string{"--sec-verify-places", "--sec-verify-reference-guards", "--sec-verify-borrow-semantics", "--sec-verify-ownership"}
				if lower {
					args = append([]string{"--sec-lower-scalar-core", "--sec-lower-integer-core"}, args...)
				}
				args = append(args, "-", "-o", os.DevNull)
				cmd := exec.Command(tool, args...)
				cmd.Stdin = bytes.NewReader(output)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("lower=%t: %v\n%s", lower, err, out)
				}
			}
		})
	}
}
