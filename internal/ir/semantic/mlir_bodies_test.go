package semantic

import (
	"errors"
	"strings"
	"testing"
)

// Rules: rules/compiler/semantic_ir.md — § 131
func TestMLIRBodyIsANamedBoundary(t *testing.T) {
	for name, source := range map[string]string{
		"function": "unsafe fn Raw(a: int) int mlir { func.return %a : i64 }\nfn main() void { discard unsafe Raw(1) }",
		"generic":  "unsafe fn Raw[T](a: T) T mlir { func.return %a : i64 }\nfn main() void { discard unsafe Raw(1) }",
	} {
		_, err := buildNative(t, "module main\n"+source+"\n", true)
		var unsupported *UnsupportedFeatureError
		if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Feature, "MLIR body of function Raw") || unsupported.Location.Line == 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}
