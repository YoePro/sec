package secmlir

import (
	"bytes"
	"testing"

	"sec/internal/ir/semantic"
)

// TestSelectDefaultCommitErasure verifies the no-effect reduction without
// changing body CFG, module schema or operation attributes. Invalid payloads
// are rejected even when Emit is called without a separate module verifier.
// Rules: rules/concurrency/select.md — §§33,35,56;
// rules/compiler/semantic_ir.md — §80(11–13).
func TestSelectDefaultCommitErasure(t *testing.T) {
	for _, kind := range []semantic.OpKind{semantic.OpSelectDefaultCommit, semantic.OpSelectZeroTimeoutCommit} {
		t.Run(string(kind), func(t *testing.T) {
			module := representativeModule(t)
			baseline, err := Emit(module, testPlan(64))
			if err != nil {
				t.Fatal(err)
			}
			block := module.Functions[1].Blocks[0]
			block.Operations = append([]semantic.Operation{{Kind: kind, Location: module.Functions[1].Location}}, block.Operations...)
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			output, err := Emit(module, testPlan(64))
			if err != nil || !bytes.Equal(output, baseline) {
				t.Fatalf("default commit changed physical output: %v\n%s", err, output)
			}
			block.Operations[0].AtomicOrder = "SeqCst"
			output, err = Emit(module, testPlan(64))
			if err == nil || output != nil {
				t.Fatalf("invalid commit was erased: %v\n%s", err, output)
			}

		})
	}
}
