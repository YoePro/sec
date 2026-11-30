package secmlir

import (
	"os"
	"strings"
	"testing"
)

// TestPackage18CharMaterializationBoundary keeps the canonical char-array
// producer at a named P23 boundary, with no partially generated P18 module.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§72–73,133;
// rules/compiler/compiler_known_members.md — "ToCharArray()".
func TestPackage18CharMaterializationBoundary(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/package18_char_materialization.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct {
		arch  string
		width uint16
	}{{"armv7", 32}, {"amd64", 64}} {
		module, err := buildPackage18Source(t, string(data), target.arch, target.width)
		if module != nil || err == nil || !strings.Contains(err.Error(), "string.ToCharArray materialization (no Semantic IR operation reads UTF-8 bytes before P23 string lowering)") {
			t.Fatalf("%s: expected a named byte-materialization boundary without a module, got %v", target.arch, err)
		}
	}
}
