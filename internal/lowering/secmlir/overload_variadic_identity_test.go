package secmlir

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Native variadic specialization and fixed-arity overload selection retain
// their exact semantic identities, independently of physical carriers, source
// order, IR order and target width. Expanded Sec packs never become C varargs.
// Rules: rules/declarations/functions.md §§19–20,28–29,38A(9);
// rules/compiler/semantic_ir.md §§27A,61; rules/platform/ffi.md §26;
// rules/mlir/sec_mlir_lowering.md — semantic identity preservation.
func TestOverloadVariadicIdentity(t *testing.T) {
	const file = "../../../testdata/build/native/overload_variadic_identity.sec"
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var baseline map[semantic.FunctionID]string
	for _, width := range []uint16{32, 64} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/reverse=%t", width, reverse), func(t *testing.T) {
				p := parser.New(lexer.NewWithFile(string(data), file))
				program := p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				if reverse {
					// The fixture's only non-function declaration is its leading module.
					for i, j := 1, len(program.Statements)-1; i < j; i, j = i+1, j-1 {
						program.Statements[i], program.Statements[j] = program.Statements[j], program.Statements[i]
					}
				}
				a := sema.NewAnalyzerWithScalarPlan(testPlan(width))
				if errors := a.Analyze(program); len(errors) != 0 {
					t.Fatal(errors)
				}
				module, err := semantic.Build(program, a, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 17})
				if err != nil {
					t.Fatal(err)
				}
				if err := semantic.Verify(module); err != nil {
					t.Fatal(err)
				}
				symbols, err := resolvedFunctionSymbols(module, false)
				if err != nil {
					t.Fatal(err)
				}
				selected := map[semantic.FunctionID]string{}
				seen := map[string]bool{}
				packs, empty, fixed := 0, 0, 0
				for _, fn := range module.Functions {
					if !strings.HasPrefix(string(fn.ID), "main::Pick") {
						continue
					}
					symbol := symbols[fn.ID]
					if !strings.HasPrefix(symbol, "sec_overload_") || seen[symbol] {
						t.Fatalf("collapsed native identity: %s %s", fn.ID, symbol)
					}
					seen[symbol] = true
					selected[fn.ID] = symbol
					if fn.Extern || fn.ABI == "C" {
						t.Fatalf("native pack became foreign: %+v", fn)
					}
					if fn.TypePack == nil {
						fixed++
						continue
					}
					isolated := *module
					isolated.Functions = []*semantic.Function{fn}
					sole, err := resolvedFunctionSymbols(&isolated, false)
					if err != nil || sole[fn.ID] != symbol {
						t.Fatalf("sole demanded native pack renamed: %s %v", fn.ID, err)
					}
					packs++
					if len(fn.TypePack.Types) == 0 {
						empty++
					}
					if fn.TypePack.FixedCount != 1 || len(fn.Parameters) != 1+len(fn.TypePack.Types) {
						t.Fatalf("lost native fixed arity: %+v", fn)
					}
				}
				if packs != 5 || empty != 2 || fixed != 1 {
					t.Fatalf("wrong selected shapes: packs=%d empty=%d fixed=%d", packs, empty, fixed)
				}
				if baseline == nil {
					baseline = selected
				} else if !reflect.DeepEqual(baseline, selected) {
					t.Fatalf("source order or target changed symbols: %v vs %v", selected, baseline)
				}
				first, err := Emit(module, testPlan(width))
				if err != nil {
					t.Fatal(err)
				}
				again, err := Emit(module, testPlan(width))
				if err != nil || !bytes.Equal(first, again) {
					t.Fatal("unstable repeated emission", err)
				}
				for id, symbol := range selected {
					if !strings.Contains(string(first), "func.func @"+symbol+"(") || !strings.Contains(string(first), "callee = @"+symbol+"}") {
						t.Fatalf("call/definition disagrees: %s", id)
					}
				}
				for i, j := 0, len(module.Functions)-1; i < j; i, j = i+1, j-1 {
					module.Functions[i], module.Functions[j] = module.Functions[j], module.Functions[i]
				}
				reordered, err := resolvedFunctionSymbols(module, false)
				if err != nil {
					t.Fatal(err)
				}
				for id, symbol := range selected {
					if reordered[id] != symbol {
						t.Fatalf("IR order renamed %s", id)
					}
				}
			})
		}
	}
}
