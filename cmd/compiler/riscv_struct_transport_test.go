package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	secmlirlowering "sec/internal/lowering/secmlir"
	mlirtoolchain "sec/internal/mlir"
	"sec/internal/testsupport"
)

// A small struct with a floating member and a C bitfield travels by its members
// on RISC-V with floating registers. The signatures use the registers that
// clang uses for the same C declarations; only the integer types differ, whose
// bits beyond the member have no meaning. RISC-V emits no
// objects yet, so the check stops at LLVM IR.
// Rules: rules/platform/abi.md — § 15; rules/platform/ffi.md — § 20.
func TestRISCVBitfieldStructTransport(t *testing.T) {
	mlirBin := filepath.Dir(testsupport.RequireSecMLIROptPath(t))
	const source = `module main

extern "C" type After struct {
    f: c::float,
    x: c::int bit[3],
}
extern "C" type Before struct {
    x: c::long_long bit[20],
    d: c::double,
}
extern "C" type Several struct {
    f: c::float,
    x: c::int bit[3],
    y: c::int bit[3],
}
extern "C" type Tight struct pack(1) {
    lead: c::uchar,
    f:    c::float,
}

extern "C" fn AfterNext(value: After) After
extern "C" fn BeforeNext(value: Before) Before
extern "C" fn SeveralNext(value: Several) Several
extern "C" fn TightNext(value: Tight) Tight

fn main() void {
    discard AfterNext(After{ f: 1.5, x: 2 })
    discard BeforeNext(Before{ x: 9, d: 2.5 })
    discard SeveralNext(Several{ f: 1.5, x: 2, y: 1 })
    discard TightNext(Tight{ lead: 1, f: 1.5 })
}
`
	target, _ := parseCompilerTarget("linux-riscv64")
	definition, _ := findTargetDefinition(target)
	plan, err := definition.scalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	analyzed := parseAndAnalyzeSourceForTargetWithAnalyzerMode(source, "main.sec", target, false)
	module, err := semantic.Build(analyzed.Program, analyzed.Analyzer, semantic.BuildOptions{RequestedModule: "main", SourceFiles: []string{"main.sec"}, MaxPackage: nativeTrackMaxPackage})
	if err != nil {
		t.Fatal(err)
	}
	text, err := secmlirlowering.EmitWithOptions(module, plan, secmlirlowering.EmitOptions{DialectVersion: secmlirlowering.RequiredSchema(module, dialectSchemaVersion)})
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	input, dialect, ir := filepath.Join(directory, "in.mlir"), filepath.Join(directory, "out.mlir"), filepath.Join(directory, "out.ll")
	if err := os.WriteFile(input, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	toolchain := mlirtoolchain.NewToolchain(mlirBin)
	if err := toolchain.LowerSecToLLVM(input, dialect, ""); err != nil {
		t.Fatal(err)
	}
	if err := toolchain.TranslateToLLVMIR(dialect, ir); err != nil {
		t.Fatal(err)
	}
	lowered, err := os.ReadFile(ir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"declare { float, i8 } @AfterNext(float, i8)",
		"declare { i64, double } @BeforeNext(i64, double)",
		"declare i64 @SeveralNext(i64)",
		"declare { i64, float } @TightNext(i64, float)",
	} {
		if !strings.Contains(string(lowered), want) {
			t.Errorf("no %s in:\n%s", want, lowered)
		}
	}
}
