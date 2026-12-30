package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestAsmScalarFloats validates both operand directions against the selected
// amd64 class, rather than treating floats as integers of a container width.
// Rules: rules/platform/inline_assembly.md §§18–20,22–24,26,28–31.
func TestAsmScalarFloats(t *testing.T) {
	for _, osName := range []string{"linux", "macos", "windows"} {
		t.Run(osName, func(t *testing.T) {
			definition, ok := target.Find(target.Target{OS: osName, Arch: "amd64"})
			if !ok {
				t.Fatal("target missing")
			}
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				file string
				want []string
			}{
				{"asm_scalar_floats.sec", nil},
				{"asm_scalar_floats_invalid.sec", []string{
					"asm input rax requires a fixed-width integer or RawPtr, not float32",
					"asm input xmm0 requires float32 or float64, not uint64",
					"asm input xmm0 requires float32 or float64, not RawPtr[byte]",
					"asm output rax requires a fixed-width integer or RawPtr, not float64",
					"asm output xmm1 requires float32 or float64, not int32",
					"asm input xmm16 cannot carry a value",
					"asm input xmm0 cannot use target-sized float",
				}},
			} {
				file := "../../testdata/platform/" + tc.file
				source, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				p := parser.New(lexer.NewWithFile(string(source), file))
				parsed := p.Parse()
				if parsed.HasErrors {
					t.Fatal(p.Errors())
				}
				errors := NewAnalyzerWithScalarPlan(plan).Analyze(parsed.Program)
				if len(errors) != len(tc.want) {
					t.Fatalf("%s: %v", tc.file, errors)
				}
				for i, diagnostic := range errors {
					id := diagnostics.AsmInvalidRegisterOperandType
					if strings.Contains(diagnostic.Message, "xmm16") {
						id = diagnostics.AsmInvalidRegister
					}
					if diagnostic.ID != id ||
						!strings.Contains(diagnostic.Message, tc.want[i]) || diagnostic.Help == "" {
						t.Fatalf("%s diagnostic %d: %+v", tc.file, i, diagnostic)
					}
				}
			}
		})
	}
}
