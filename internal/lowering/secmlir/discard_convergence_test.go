package secmlir

import (
	"fmt"
	"os"
	"sec/internal/ir/semantic"
	"strings"
	"testing"
)

// TestDiscardConvergenceEmission carries path-selected destruction and cleanup
// cancellation into MLIR while no-op sites emit neither reads nor destruction.
// Rules: rules/control-flow/discard.md §§5,32,36; destruction.md §§11–13;
// rules/mlir/dialect-versions/sec_mlir_dialect_v13.md §§11–13,17.
func TestDiscardConvergenceEmission(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/control_flow/discard_convergence/valid.sec")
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
			conditional := 0
			for _, line := range strings.Split(string(output), "\n") {
				if (strings.Contains(line, `"sec.own.destroy_place"`) || strings.Contains(line, `"sec.own.discard"`)) && strings.Contains(line, "if_owned") {
					conditional++
					if !strings.Contains(line, `sec.discard_provenance = "explicit"`) {
						t.Fatal(line)
					}
				}
			}
			if conditional != 10 {
				t.Fatalf("conditional ownership ends=%d, want ten", conditional)
			}
			// Removing a required destruction plan must never yield a partial
			// artifact; the canonical verifier remains the emission gate.
			mutated := false
			for _, fn := range module.Functions {
				if fn.Name != "Stored" {
					continue
				}
				for _, block := range fn.Blocks {
					for i := range block.Operations {
						op := &block.Operations[i]
						if op.Kind == semantic.OpOwnDestroyPlace && op.Ownership.IfOwned {
							op.Ownership.DestructionPlan = ""
							mutated = true
						}
					}
				}
			}
			if !mutated {
				t.Fatal("fixture lost conditional stored destruction")
			}
			output, err = EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 16})
			if err == nil || len(output) != 0 {
				t.Fatalf("invalid conditional cleanup emitted %d bytes: %v", len(output), err)
			}
		})
	}
}
