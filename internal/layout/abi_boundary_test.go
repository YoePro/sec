package layout

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// P24-50: storage layout is not calling convention. The layout service and
// the P24 Semantic IR, emitter and MLIR layout passes never classify call
// arguments (sret/byval/register/stack), consume a CallABIPlan, marshal
// foreign values, choose MMIO/volatile access or parse source packing syntax;
// those belong to P25, FFI, the hardware rules and the parser/Sema (MD-019).
// Rules: rules/memory/layout.md — §§ 1, 47; rules/platform/abi.md.
func TestP24PassesStayOutOfCallABI(t *testing.T) {
	forbidden := regexp.MustCompile(`(?i)\bsret\b|\bbyval\b|CallABIPlan|\binreg\b|register/stack|\bvolatile\b|\bmmio\b|internal/parser|internal/lexer|ParseProgram`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{
		"../ir/semantic/layout_*.go",
		"../lowering/secmlir/layout_emit.go",
		"../../mlir/lib/Analysis/LowerValueRepresentations.cpp",
		"../../mlir/lib/Analysis/VerifyResolvedLayouts.cpp",
		"../../mlir/lib/Analysis/VerifyRepresentationLowering.cpp",
		"../../mlir/lib/Dialect/Sec/LayoutOps.cpp",
		"../../mlir/lib/Dialect/Sec/LayoutTable.cpp",
	} {
		matches, err := filepath.Glob(pattern)
		if err != nil || len(matches) == 0 {
			t.Fatalf("P24 source %s not found (%v)", pattern, err)
		}
		files = append(files, matches...)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for number, line := range strings.Split(string(data), "\n") {
			if match := forbidden.FindString(line); match != "" {
				t.Errorf("%s:%d mentions %q; P24 layout must stay out of call ABI, FFI, MMIO and source parsing", file, number+1, match)
			}
		}
	}
}
