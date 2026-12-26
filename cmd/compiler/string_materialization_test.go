package main

import (
	"strings"
	"testing"
)

// Both array constructors of string lower: the runes through the scalar
// encoder, the bytes through strict UTF-8 validation before any allocation.
// Rules: rules/corrections/applied/md109-core-string-materialization-correction-20261121.md
// — §§ 5.2, 10.3, 12.1-12.6; rules/mlir/packages/sec-mlir-dialect_package23.md — §§ 35-37.
func TestStringMaterializationLowersArrayConstructors(t *testing.T) {
	for file, helper := range map[string]string{
		"string_materialization_runes.sec": "__sec_encode_scalars",
		"string_materialization_bytes.sec": "__sec_string_from_utf8_try",
	} {
		input := "../../testdata/semantic_ir/" + file
		if stdout, stderr, code := runCLIForDiagnostics(t, "emit-mlir", input, "-o", "-"); code != 0 || !strings.Contains(stdout, helper) {
			t.Errorf("%s does not lower through %s: %d %s", file, helper, code, stderr)
		}
	}
}
