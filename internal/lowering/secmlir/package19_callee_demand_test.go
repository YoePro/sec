package secmlir

import (
	"os"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
)

// TestPackage19ClosedCalleeDemand preserves Sema's closed-helper bound through
// verified Semantic IR serialization and deterministic schema-15 emission.
// This is semantic metadata, not physical allocation or a fit proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§79–81,130,155–157.
func TestPackage19ClosedCalleeDemand(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/sema/arena_demand_callees.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		t.Run(arch, func(t *testing.T) {
			module, err := buildPackage19TargetSource(t, string(data), "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			serialized, err := semantic.Serialize(module)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := semantic.Deserialize(serialized)
			if err != nil {
				t.Fatal(err)
			}
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, _ := definition.ScalarPlan()
			output, err := EmitWithOptions(restored, plan, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			again, err := EmitWithOptions(restored, plan, EmitOptions{DialectVersion: 15})
			if err != nil || string(output) != string(again) {
				t.Fatal("nondeterministic emission", err)
			}
			for name, want := range map[string]string{"Forwarded": `bytes = "8"`, "ResetWindows": `bytes = "13"`, "Unknown": `kind = "unknown"`} {
				text := package19FunctionText(t, string(output), name)
				if !strings.Contains(text, want) || !strings.Contains(text, "sec.arena_demand_summary") {
					t.Fatalf("%s lacks %s: %s", name, want, text)
				}
			}
		})
	}
}
