package semantic

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// buildNative builds the hosted source at the native package ceiling with the
// early owning-array admission on or off.
func buildNative(t *testing.T, source string, arrays bool) (*Module, error) {
	t.Helper()
	p := parser.New(lexer.NewWithFile(source, "sample.sec"))
	parsed := p.Parse()
	if parsed.HasErrors {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	a := sema.NewAnalyzer()
	a.AssumeAllocationPolicy("hosted")
	if errs := a.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatalf("sema errors: %v", errs)
	}
	return Build(parsed.Program, a, BuildOptions{
		RequestedModule: "main", SourceFiles: []string{"sample.sec"}, MaxPackage: 14,
		NativeStringMaterialization: true, NativeDynamicArrays: arrays,
	})
}

const nativeArraySource = `module main

fn Work(text: string) Result[string, StringError] {
    let mut runes := try text.ToRuneArray() { Err(_) => { return Ok("") } }
    try runes.Append('!') { Err(_) => { return Ok("") } }
    return string.FromRuneArray(runes)
}

fn main() int {
    return 0
}
`

// The native ceiling (package 14) admits owning dynamic arrays only through
// its explicit option. ToRuneArray then decodes the string value without a
// view, and FromRuneArray borrows the array through its Place: the owner is
// neither moved nor read as a whole value before its scope ends.
// Rules: rules/compiler/compiler_known_members.md — §§ 59-61, 73;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 20-37, 49-50, 72-74.
func TestNativeDynamicArrayAdmission(t *testing.T) {
	if _, err := buildNative(t, nativeArraySource, false); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("without the option: %v", err)
	}
	module, err := buildNative(t, nativeArraySource, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	fn := loopFunction(t, module, "Work")
	var out strings.Builder
	formatFunction(&out, fn)
	if text := out.String(); !strings.Contains(text, "string.decode-next") || strings.Contains(text, "view-borrow") {
		t.Fatalf("ToRuneArray does not decode the value:\n%s", text)
	}
	values := map[ValueID]TypeID{}
	borrowed := false
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			for _, result := range op.Results {
				values[result.ID] = result.Type
			}
		}
	}
	for _, block := range fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpStringMaterialize {
				borrowed = isBorrowedSequence(module.Types, values[op.Operands[1]])
			}
		}
	}
	if !borrowed {
		t.Fatalf("FromRuneArray does not borrow the array Place:\n%s", out.String())
	}
}

// An element with a custom destructor keeps a named boundary.
// Rules: rules/memory/destruction.md — § 13; compiler_pipeline.md — no hidden fallback.
func TestNativeDynamicArrayElementBoundary(t *testing.T) {
	_, err := buildNative(t, "module main\n\ntype Handle struct {\n    id: int,\n}\n\nimpl Handle {\n    free {\n    }\n}\n\nfn Count(values: Handle[]) uint {\n    return values.Len\n}\n\nfn main() int {\n    return 0\n}\n", true)
	if err == nil || !strings.Contains(err.Error(), "custom free lifecycle destruction") {
		t.Fatalf("got %v", err)
	}
}
