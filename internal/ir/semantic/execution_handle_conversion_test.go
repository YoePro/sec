package semantic

import (
	"errors"
	"os"
	"testing"
)

// TestExecutionHandleConversionBoundary keeps the newly accepted owning
// conversions behind the existing explicit unsupported boundary until their
// carrier/lifecycle representation is implemented (TASK-000037).
// Rules: rules/types/types.md §22.1; rules/compiler/semantic_ir.md §§7,59;
// applied MD-166 correction §3(3).
func TestExecutionHandleConversionBoundary(t *testing.T) {
	for _, name := range []string{"return_valid", "joined_valid", "spawn_valid", "fresh_borrow_valid"} {
		t.Run(name, func(t *testing.T) {
			source, err := os.ReadFile("../../../testdata/sema/named_execution_handles/conversions/" + name + ".sec")
			if err != nil {
				t.Fatal(err)
			}
			module, err := analyzedModule(t, string(source), 27)
			var unsupported *UnsupportedFeatureError
			if module != nil || !errors.As(err, &unsupported) {
				t.Fatalf("owning handle bypassed the named unsupported boundary: module=%v error=%v", module, err)
			}
		})
	}
}
