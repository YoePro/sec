package secmlir

import (
	"strings"
	"testing"

	"sec/internal/platform/target"
)

// P19 serializes authorization and canonical allocation knowledge as separate
// attributes; marking a body unsafe never makes an unknown foreign call pure.
// Rules: rules/compiler/semantic_ir.md — §52(6); rules/memory/unsafe.md — §§15-18;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §130.
func TestUnsafeEffectsEmission(t *testing.T) {
	source := `module main
 fn Pure() int32 { return 1 }
 unsafe fn Authorized() int32 { return 1 }
 unsafe extern "C" fn Foreign() int32
 `
	module, err := buildPackage19TargetSource(t, source, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	data, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, unsafe, allocation string }{{"Pure", "false", "allocation-free"}, {"Authorized", "true", "allocation-free"}, {"Foreign", "true", "unknown"}} {
		line := ""
		for _, candidate := range strings.Split(string(data), "\n") {
			if strings.Contains(candidate, `sec.source_name = "`+tc.name+`"`) {
				line = candidate
				break
			}
		}
		if !strings.Contains(line, "sec.unsafe = "+tc.unsafe) || !strings.Contains(line, `sec.may_allocate = "`+tc.allocation+`"`) {
			t.Fatal(tc, line, string(data))
		}
	}
}
