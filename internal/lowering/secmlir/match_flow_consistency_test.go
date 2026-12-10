package secmlir

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
)

// TestMatchFlowReachesEmission carries Sema arm-flow facts through verified
// Semantic IR to the existing match CFG lowering at both target widths. Emission
// must reject contradictory metadata before producing any bytes.
// Rules: rules/control-flow/flowcontrol_match.md — §§18–24,34;
// rules/compiler/semantic_ir.md — §§69–70;
// rules/compiler/compiler_pipeline.md — §§32–34.
func TestMatchFlowReachesEmission(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/control_flow/match_consumers/native.sec")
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
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 16})
			if err != nil {
				t.Fatal(err)
			}
			for _, marker := range []string{"sec.match_stage", "body-exit", "exhaustive-match-fallthrough"} {
				if !strings.Contains(string(output), marker) {
					t.Fatalf("missing %s", marker)
				}
			}
			mutated := false
			for _, function := range module.Functions {
				if len(function.Matches) > 0 {
					function.Matches[0].Arms[0].Flow = "future"
					mutated = true
					break
				}
			}
			if !mutated {
				t.Fatal("no match to corrupt")
			}
			output, err = EmitWithOptions(module, testPlan(width), EmitOptions{DialectVersion: 16})
			if err == nil || len(output) != 0 || !strings.Contains(err.Error(), "invalid flow") {
				t.Fatalf("emitted invalid match flow: bytes=%d error=%v", len(output), err)
			}
		})
	}
}
