package sema

import (
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

const asmWidthSource = `module main

unsafe fn Widths(full: uint64, half: int32, size: uint, ptr: RawPtr[byte]) int {
    unsafe {
        asm {
            "nop"
            inputs:
                rdi(full)
                esi(half)
                rdx(ptr)
            outputs:
                rax(ok: int)
        }
        asm {
            "nop"
            inputs:
                rdi(size)
                rsi(half)
                edx(ptr)
                xmm0(full)
            outputs:
                rax(bad: int)
        }
        return 0
    }
}
`

// Owner decision 2026-12-18: Sema enforces the fixed-width asm boundary.
// Target-sized int/uint are refused on every target (the int output of a
// function returning int too); on amd64 an integer or RawPtr operand of a
// general-purpose register has exactly its width. The scalar XMM class
// rejects integers. arm64 has the same rules for its own registers.
// Rules: rules/platform/inline_assembly.md — §§ 18, 23-25, 29.
func TestAsmOperandWidths(t *testing.T) {
	for _, tc := range []struct {
		arch string
		want []string
	}{
		{"amd64", []string{
			"asm output rax cannot use target-sized int as a direct register operand",
			"asm input rdi cannot use target-sized uint as a direct register operand",
			"asm input rsi is 64 bits but int32 is 32 bits",
			"asm input edx is 32 bits but RawPtr[byte] is 64 bits",
			"asm input xmm0 requires float32 or float64, not uint64",
			"asm output rax cannot use target-sized int as a direct register operand",
		}},
		{"arm64", []string{
			"asm output x0 cannot use target-sized int as a direct register operand",
			"asm input x1 cannot use target-sized uint as a direct register operand",
			"asm input x2 is 64 bits but int32 is 32 bits",
			"asm input w3 is 32 bits but RawPtr[byte] is 64 bits",
			"asm input d0 requires float32 or float64, not uint64",
			"asm output x0 cannot use target-sized int as a direct register operand",
		}},
	} {
		t.Run(tc.arch, func(t *testing.T) {
			source := asmWidthSource
			if tc.arch == "arm64" {
				source = strings.NewReplacer("rax(", "x0(", "rdi(", "x1(", "rsi(", "x2(", "esi(", "w2(", "rdx(", "x3(", "edx(", "w3(", "xmm0(", "d0(").Replace(source)
			}
			p := parser.New(lexer.NewWithFile(source, "widths.sec"))
			parsed := p.Parse()
			if parsed.HasErrors {
				t.Fatal(p.Errors())
			}
			plan := layout.ResolvedScalarPlan{TargetOS: "linux", TargetArch: tc.arch, PointerWidthBits: 64, Endianness: layout.LittleEndian}
			var got []string
			for _, err := range NewAnalyzerWithScalarPlan(plan).Analyze(parsed.Program) {
				if err.ID != diagnostics.AsmInvalidRegisterOperandType {
					t.Fatalf("unexpected diagnostic: %+v", err)
				}
				got = append(got, err.Message)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("diagnostics:\n%q\nwant:\n%q", got, tc.want)
			}
		})
	}
}
