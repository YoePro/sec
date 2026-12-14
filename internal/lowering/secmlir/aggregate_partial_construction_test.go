package secmlir

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"sec/internal/testsupport"
)

// destruction.md §§ 14.2(1), 31(1): the construction-failure cleanup of
// struct fields, nested structs, fixed-array fields, moved owning dynamic
// arrays, named union payloads and consumed call arguments
// (TestAggregatePartialConstructionCleanup) survives emission and passes the
// real dialect's ownership, cleanup and destruction-plan verifiers on 32-
// and 64-bit plans.
// Rules: rules/memory/destruction.md — §§ 14.2, 31;
// rules/mlir/packages/sec-mlir-dialect_package17.md — ownership and cleanup.
func TestAggregatePartialConstructionVerifiesWithRealDialect(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	data, err := os.ReadFile("../../../testdata/semantic_ir/aggregate_partial_construction.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			arch := "amd64"
			if width == 32 {
				arch = "armv7"
			}
			module, err := buildPackage18Source(t, string(data), arch, width)
			if err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 14})
			if err != nil {
				t.Fatal(err)
			}
			verify := exec.Command(tool, "--sec-verify-ownership", "--sec-verify-cleanups", "--sec-verify-destruction-plans",
				"--sec-verify-dynamic-arrays", "--sec-verify-storage-transitions", "--sec-verify-places", "--sec-verify-result-guards", "-", "-o", os.DevNull)
			verify.Stdin = bytes.NewReader(output)
			if result, err := verify.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s\n%s", err, result, output)
			}
		})
	}
}
