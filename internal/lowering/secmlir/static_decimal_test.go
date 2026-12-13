package secmlir

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
	"sec/internal/testsupport"
)

// TestDecimalStaticEmission transports exact pairs through scalar,
// struct/array/variant initializers on both target widths and supported schemas.
// Rules: rules/compiler/semantic_ir.md — §§12,28,102;
// rules/compiler/compile_time_evaluation.md — §32.
func TestDecimalStaticEmission(t *testing.T) {
	for _, arch := range []string{"armv7", "amd64"} {
		for _, form := range []string{"scalar", "array", "struct", "variant"} {
			t.Run(arch+"/"+form, func(t *testing.T) {
				data, err := os.ReadFile("../../../testdata/semantic_ir/decimal_statics/" + form + ".sec")
				if err != nil {
					t.Fatal(err)
				}
				module, err := buildPackage19TargetSource(t, string(data), "linux", arch)
				if err != nil {
					t.Fatal(err)
				}
				if err := semantic.Verify(module); err != nil {
					t.Fatal(err)
				}
				definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
				plan, _ := definition.ScalarPlan()
				for _, schema := range []uint32{11, 16} {
					output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: schema})
					if err != nil {
						t.Fatal(err)
					}
					if !strings.Contains(string(output), `{decimal = {coefficient = "120", scale = 2 : i32}}`) {
						t.Fatal("lost exact pair", string(output))
					}
					t.Run(fmt.Sprint(schema), func(t *testing.T) {
						tool := testsupport.RequireSecMLIROptPath(t)
						command := exec.Command(tool, "-", "-o", os.DevNull)
						command.Stdin = bytes.NewReader(output)
						if result, err := command.CombinedOutput(); err != nil {
							t.Fatalf("%v\n%s", err, result)
						}
					})
				}
			})
		}
	}
}
