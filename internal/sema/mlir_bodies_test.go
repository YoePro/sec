package sema

import (
	"slices"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const mlirBodyDeclarations = `module main

mlir import "vendor/accelerator"

type Box struct { x: int }

impl Box {
    unsafe fn At() ref int mlir { func.return %self : !x }
}

unsafe fn Add(a: int32, höjd: int32) int32 mlir { func.return %a : i32 }
unsafe fn Pick(a: ref int, b: ref int) ref int mlir { func.return %a : !x }
unsafe fn Id[T](v: T) T mlir { func.return %v : !x }
unsafe fn Tasked() void require(task) mlir { func.return }
unsafe fn Take(-> box: Box) void mlir { func.return }
`

// Rules: rules/memory/unsafe.md — §§ 56.2, 56.3, 56.6(4), 56.7(1)
func TestMLIRBodiesKeepTheSignatureContract(t *testing.T) {
	for name, test := range map[string]struct {
		source string
		ids    []string
	}{
		"calls": {source: `
fn Use(a: int32) int32 { return unsafe Add(a, a) }
fn Of(b: ref Box) ref int { return unsafe b.At() }
fn One(a: ref int) ref int { return unsafe Pick(a, a) }
fn Same(a: int) int { return unsafe Id(a) }
`},
		"unsafe call":         {"\nfn Use(a: int32) int32 { return Add(a, a) }\n", []string{diagnostics.UnsafeCallRequiresContext}},
		"no panic":            {"\n@noPanic\nfn Use(a: int32) int32 { return unsafe Add(a, a) }\n", []string{diagnostics.NoPanicViolation}},
		"no alloc":            {"\n@noAlloc\nfn Use(a: int32) int32 { return unsafe Add(a, a) }\n", []string{diagnostics.NoAllocViolation}},
		"no block":            {"\n@noBlock\nfn Use(a: int32) int32 { return unsafe Add(a, a) }\n", []string{diagnostics.NoBlockViolation}},
		"claim on the body":   {"\n@noPanic\nunsafe fn Claim() void mlir { func.return }\n", []string{diagnostics.NoPanicViolation}},
		"local through call":  {"\nfn Out(a: ref int) ref int {\n    let x := 1\n    return unsafe Pick(a, ref x)\n}\n", []string{"S1128"}},
		"local receiver":      {"\nfn Out() ref int {\n    let b := Box{x: 1}\n    return unsafe b.At()\n}\n", []string{"S1128"}},
		"duplicate parameter": {"\nunsafe fn Two(a: int, a: int) void mlir { func.return }\n", []string{diagnostics.DuplicateLocalVariable}},
	} {
		var ids []string
		for _, failure := range analyzeSource(t, mlirBodyDeclarations+test.source) {
			ids = append(ids, failure.ID)
		}
		if !slices.Equal(ids, test.ids) {
			t.Errorf("%s: diagnostics %v, want %v", name, ids, test.ids)
		}
	}
}

// Rules: rules/memory/unsafe.md — §§ 56.3(1), 56.3(2)
func TestMLIRBodyBindings(t *testing.T) {
	analyzer, failures := analyzeSourceWithAnalyzer(t, mlirBodyDeclarations)
	if len(failures) != 0 {
		t.Fatal(failures)
	}
	for name, want := range map[string]string{
		"Add":    "%a %h$F6$jd",
		"Box.At": "%self",
		"Take":   "%box",
	} {
		functions := analyzer.Functions()[name]
		if len(functions) != 1 {
			t.Fatalf("%s: %d functions", name, len(functions))
		}
		var values []string
		for _, binding := range analyzer.MLIRBodyBindingsOf(functions[0]) {
			values = append(values, binding.Value)
			if binding.Receiver != (binding.Name == "self") || binding.Consuming != (binding.Name == "box") || binding.Type.Kind == "" {
				t.Errorf("%s: binding %+v", name, binding)
			}
		}
		if got := strings.Join(values, " "); got != want {
			t.Errorf("%s: values %q, want %q", name, got, want)
		}
	}
}
