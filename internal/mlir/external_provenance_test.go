package mlir

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// captureNativeTestTools records the concrete selected lowering, translation,
// object and link drivers alongside actual native fixture execution. Missing or
// broken configured tools fail, and logical identities never use install paths.
// This is infrastructure provenance, not a proof of target ABI conformance.
// Rules: rules/compiler/compiler_testing.md §§25,43,61.
func captureNativeTestTools(t *testing.T, toolchain Toolchain, clang string) []testsupport.ExternalToolEvidence {
	t.Helper()
	specs := []struct{ id, kind, path string }{{"clang-link-driver", "linker", clang}}
	for _, name := range []string{"sec-mlir-opt", "mlir-translate", "llc"} {
		path, err := toolchain.toolPath(name)
		if err != nil {
			t.Fatal(err)
		}
		specs = append(specs, struct{ id, kind, path string }{name, "llvm", path})
	}
	evidence := make([]testsupport.ExternalToolEvidence, 0, len(specs))
	for _, s := range specs {
		path, err := filepath.Abs(s.path)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		record, err := testsupport.CaptureExternalTool(ctx, s.id, s.kind, path, "--version")
		cancel()
		if err != nil {
			t.Fatalf("tool provenance for %s: %v", s.id, err)
		}
		evidence = append(evidence, record)
		// Digest is sufficient to correlate the full in-memory version record without
		// leaking installation paths printed by some --version implementations.
		t.Logf("external tool %s sha256=%s", record.ID, record.ExecutableSHA256)
	}
	if err := testsupport.CheckExternalVersionMatrix([]testsupport.ExternalVersionCase{{CaseID: t.Name(), Tools: evidence}}); err != nil {
		t.Fatal(err)
	}
	return evidence
}
