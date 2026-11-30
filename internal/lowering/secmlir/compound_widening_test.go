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

// TestCompoundWideningLowering verifies exact RHS conversion and commit only
// on the arithmetic-success edge, preserving the destination storage identity.
// Rules: rules/foundations/operators.md §§ 17(7)-(11), 84-87; MD-156 § 3(5).
func TestCompoundWideningLowering(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	data, err := os.ReadFile("../../../testdata/sema/compound_widening/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			arch := "386"
			if width == 64 {
				arch = "amd64"
			}
			module, err := buildPackage19Source(t, string(data), arch, width)
			if err != nil {
				t.Fatal(err)
			}
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			text := semantic.Format(module)
			for _, want := range []string{"numeric.convert-exact", "compiler-widening", "decimal.widen", "decimal.binary-checked", "static.store"} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %q:\n%s", want, text)
				}
			}
			conversions, decimalWidens, checked := 0, 0, 0
			for _, fn := range module.Functions {
				for _, block := range fn.Blocks {
					checksInBlock := false
					for _, op := range block.Operations {
						switch op.Kind {
						case semantic.OpNumericConvertExact:
							conversions++
						case semantic.OpDecimalWiden:
							decimalWidens++
						case semantic.OpIntBinaryChecked, semantic.OpDecimalBinaryChecked:
							checked++
							checksInBlock = true
						case semantic.OpStaticStore, semantic.OpStorageStore:
							if checksInBlock {
								t.Fatal("store before arithmetic failure branch", fn.Name, op)
							}
						}
					}
				}
			}
			if conversions != 19 || decimalWidens != 5 || checked != 17 {
				t.Fatalf("conversions=%d decimal=%d checks=%d", conversions, decimalWidens, checked)
			}
			output, err := EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 16})
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(tool, "--sec-verify-checked-integer-guards", "--sec-verify-places", "--sec-verify-ownership", "-", "-o", os.DevNull)
			cmd.Stdin = bytes.NewReader(output)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}

// TestCompoundWideningPlaces exercises the existing referent, property and
// slice paths with the shared conversion/commit builder and an effectful RHS.
// Rules: rules/foundations/operators.md §§ 17(10), 84(3), 87(3).
func TestCompoundWideningPlaces(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	data, err := os.ReadFile("../../../testdata/sema/compound_widening/places.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			arch := "386"
			if width == 64 {
				arch = "amd64"
			}
			module, err := buildPackage19Source(t, string(data), arch, width)
			if err != nil {
				t.Fatal(err)
			}
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			for _, fn := range module.Functions {
				if fn.Name == "Once" {
					calls := 0
					for _, b := range fn.Blocks {
						for _, op := range b.Operations {
							if op.Kind == semantic.OpDirectCall {
								calls++
							}
						}
					}
					if calls != 1 {
						t.Fatalf("RHS evaluated %d times", calls)
					}
				}
			}
			output, err := EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 16})
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(tool, "--sec-verify-checked-integer-guards", "--sec-verify-slice-guards", "--sec-verify-places", "--sec-verify-reference-guards", "--sec-verify-borrow-semantics", "--sec-verify-ownership", "-", "-o", os.DevNull)
			cmd.Stdin = bytes.NewReader(output)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
		})
	}
}
