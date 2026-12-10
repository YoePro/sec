package secmlir

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
)

// TestDiscardProvenanceEmission preserves the canonical terminal origin on
// specialized ownership/borrow operations without inventing destructor ABIs or
// changing destruction order. Trivial discards erase only after IR verification.
// Rules: rules/control-flow/discard.md §36; rules/compiler/semantic_ir.md §39;
// rules/mlir/dialect-versions/sec_mlir_dialect_v13.md §§11–13.
func TestDiscardProvenanceEmission(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/control_flow/discard_provenance/actions.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []uint16{32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			arch := "amd64"
			if width == 32 {
				arch = "armv7"
			}
			module, err := buildPackage19Source(t, string(source), arch, width)
			if err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 16})
			if err != nil {
				t.Fatal(err)
			}
			text := string(output)
			for _, origin := range []string{"explicit", "implicit-call-result", "compiler-temporary"} {
				if !strings.Contains(text, `sec.discard_provenance = "`+origin+`"`) {
					t.Errorf("missing emitted %s provenance", origin)
				}
			}
			holder := false
			for _, line := range strings.Split(text, "\n") {
				if strings.Contains(line, `"sec.ref.end_borrow"`) && strings.Contains(line, `sec.discard_provenance = "explicit"`) {
					holder = true
				}
			}
			if !holder {
				t.Fatal("discarded holder lost explicit discard origin")
			}
			corrupted := false
			for _, fn := range module.Functions {
				for _, block := range fn.Blocks {
					for i := range block.Operations {
						op := &block.Operations[i]
						if op.Kind == semantic.OpOwnDestroyValue && op.Ownership.Cause == "temporary-end" {
							op.DiscardProvenance = semantic.DiscardExplicit
							corrupted = true
						}
					}
				}
			}
			if !corrupted {
				t.Fatal("fixture lost compiler temporary cleanup")
			}
			output, err = EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 16})
			if err == nil || len(output) != 0 || !strings.Contains(err.Error(), "compiler-temporary") {
				t.Fatalf("invalid provenance passed emission gate: %d bytes, %v", len(output), err)
			}
		})
	}
}
