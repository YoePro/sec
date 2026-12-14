package secmlir

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/testsupport"
)

// P18-22 (moved to P23): the first source producer of a T[] with string
// elements is fill into string[]. A string is trivially destructible in Sec
// 0.1 (its materialized backing follows its allocation context; destruction.md
// §§ 3.3(4), 17.5), so the failed-growth path destroys the initialized string
// prefix once through the array's destruction plan without per-element
// cleanup. Non-trivial prefixes are covered by TestPackage18PartialConstruction
// (int[][]). The module passes the real dialect and the P18 verifiers on 32-
// and 64-bit plans.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 32-34;
// rules/compiler/compiler_known_members.md — § 50(2);
// rules/memory/destruction.md — §§ 3.3(4), 17.5.
func TestStringElementFillPartialConstruction(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := "module main\n\nfn Make(n: uint, s: string) Result[uint, CollectionError] {\n    let values: string[] := try fill(s, n)\n    let words: string[] := try fill(\"héj\", 3)\n    return Ok(values.Len + words.Len)\n}\n\nfn main() int {\n    return 0\n}\n"
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			arch := "amd64"
			if width == 32 {
				arch = "armv7"
			}
			module, err := buildPackage18Source(t, source, arch, width)
			if err != nil {
				t.Fatal(err)
			}
			text := semantic.Format(module)
			if strings.Count(text, "cause=temporary-end") < 2 || strings.Count(text, "dynamic-array.append-prepared") != 2 {
				t.Fatalf("want one append and one prefix destruction per fill:\n%s", text)
			}
			plans := map[string]semantic.DestructionPlanRecord{}
			for _, plan := range module.DestructionPlans {
				plans[plan.ID] = plan
			}
			found := false
			for _, plan := range module.DestructionPlans {
				typ, _ := module.Types.Lookup(plan.Type)
				element, _ := module.Types.Lookup(typ.Element)
				if typ.Kind != semantic.TypeDynamicArray || element.Kind != semantic.TypeString {
					continue
				}
				found = true
				if elementPlan, ok := plans[plan.Element]; plan.Element != "" && (!ok || elementPlan.Kind != "trivial") {
					t.Fatalf("string elements must need no per-element destruction: %+v / %+v", plan, elementPlan)
				}
			}
			if !found {
				t.Fatalf("no string[] destruction plan:\n%s", text)
			}
			output, err := EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 14})
			if err != nil {
				t.Fatal(err)
			}
			verify := exec.Command(tool, "--sec-verify-dynamic-arrays", "--sec-verify-storage-transitions", "--sec-verify-places",
				"--sec-verify-ownership", "--sec-verify-destruction-plans", "--sec-verify-cleanups", "--sec-verify-strings", "-", "-o", os.DevNull)
			verify.Stdin = bytes.NewReader(output)
			if result, err := verify.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s\n%s", err, result, output)
			}
		})
	}
}
