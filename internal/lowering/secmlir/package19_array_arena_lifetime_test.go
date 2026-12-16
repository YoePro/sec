package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
	"sec/internal/testsupport"
)

// TestPackage19ReleasedContext verifies that a context cannot outlive its Arena.
// Rules: rules/mlir/semantic-ir/sec_semantic_ir_arena_v19.md — §§12,15–18.
func TestPackage19ReleasedContext(t *testing.T) {
	for _, configuration := range []struct {
		arch  string
		width uint16
	}{{"armv7", 32}, {"amd64", 64}} {
		t.Run(configuration.arch, func(t *testing.T) {
			m, fn := package19ArrayArenaContract(t, configuration.arch, false, true)
			// Move the existing valid Release (including its owning move/cancellation)
			// before the array exists. Keep SSA dominance and the original Arena state.
			var owner semantic.ValueID
			var action uint32
			for _, b := range fn.Blocks {
				for _, op := range b.Operations {
					if op.Kind == semantic.OpArenaRelease {
						owner = op.Operands[0]
					}
					if op.Kind == semantic.OpCleanupCancel && op.Cleanup.Reason == "released" {
						action = op.Cleanup.Action
					}
				}
			}
			var terminal []semantic.Operation
			for _, b := range fn.Blocks {
				var kept []semantic.Operation
				for _, op := range b.Operations {
					move := op.Kind == semantic.OpOwnMoveFromPlace && len(op.Results) > 0 && op.Results[0].ID == owner
					cancel := op.Kind == semantic.OpCleanupCancel && op.Cleanup.Action == action
					if move || op.Kind == semantic.OpArenaRelease || cancel {
						terminal = append(terminal, op)
					} else {
						kept = append(kept, op)
					}
				}
				b.Operations = kept
			}
			if len(terminal) != 3 || action == 0 {
				t.Fatal("missing Release ownership sequence")
			}
			terminal[0].Operands = []semantic.ValueID{61000} // dominating Arena Place supplied by fixture
			for _, b := range fn.Blocks {
				var ops []semantic.Operation
				for _, op := range b.Operations {
					ops = append(ops, op)
					if op.Kind == semantic.OpCleanupTrackOwned && op.Cleanup.Action == action {
						ops = append(ops, terminal...)
					}
				}
				b.Operations = ops
			}
			want := "ended Arena domain"
			if err := semantic.Verify(m); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("IR stale context: %v", err)
			}
			if _, err := semantic.Serialize(m); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("transport stale context: %v", err)
			}
			definition, _ := target.Find(target.Target{OS: "linux", Arch: configuration.arch})
			plan, _ := definition.ScalarPlan()
			if _, err := EmitWithOptions(m, plan, EmitOptions{DialectVersion: 15}); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("emitter stale context: %v", err)
			}
			t.Run("native", func(t *testing.T) {
				tool := testsupport.RequireSecMLIROptPath(t)
				cmd := exec.Command(tool, "--sec-verify-allocation-contexts", "--sec-verify-arenas", "--sec-verify-dynamic-arrays", "--sec-verify-storage-transitions", "--sec-verify-places", "--sec-verify-destruction-plans", "--sec-verify-cleanups", "--sec-verify-ownership", "-", "-o", os.DevNull)
				cmd.Stdin = bytes.NewReader(package19UncheckedDialect(t, m, configuration.width))
				output, err := cmd.CombinedOutput()
				if err == nil || !strings.Contains(string(output), want) {
					t.Fatalf("native stale context: %v\n%s", err, output)
				}
			})
		})
	}
}
