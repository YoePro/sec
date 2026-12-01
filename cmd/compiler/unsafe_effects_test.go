package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Public IR presents unsafe authorization and verified foreign/body guarantees
// separately. Unknown external effects cannot be hidden by direct authorization
// or by marking the enclosing declaration unsafe.
// Rules: rules/memory/unsafe.md — §§15-18; rules/compiler/semantic_ir.md — §52(5)-(6).
func TestUnsafeEffectsCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.sec")
	source := `module main
 @noPanic
 unsafe extern "C" fn Trusted() int32
 @noPanic
 unsafe fn Authorized() int32 { return 1 }
 `
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", path, "-o", "-")
	if code != 0 || !strings.Contains(stdout, "unsafe noPanic(written)") || !strings.Contains(stdout, "unsafe noPanic(trusted foreign contract) extern") {
		t.Fatal(code, stdout, stderr)
	}
	for attribute, id := range map[string]string{"noAlloc": diagnostics.NoAllocViolation, "noPanic": diagnostics.NoPanicViolation, "noBlock": diagnostics.NoBlockViolation} {
		for _, authorization := range []string{"direct", "block", "unsafe-declaration"} {
			caller, call := "fn", "unsafe Foreign()"
			if authorization == "unsafe-declaration" {
				caller = "unsafe fn"
			}
			body := "return " + call
			if authorization == "block" {
				body = "unsafe { return Foreign() }"
			}
			invalid := "module main\nunsafe extern \"C\" fn Foreign() int32\n@" + attribute + "\n" + caller + " Caller() int32 { " + body + " }\n"
			if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, code = runCLIForDiagnostics(t, "emit-ir", path, "-o", "-", "--diagnostic-format=json")
			if code != 3 || stdout != "" {
				t.Fatal(attribute, authorization, code, stdout, stderr)
			}
			doc := decodeOccurrenceDocument(t, stderr)
			found := false
			for _, d := range doc.Occurrences {
				if d.ID != nil && *d.ID == id && d.Primary != nil && len(d.Help) > 0 {
					found = true
				}
			}
			if !found {
				t.Fatal(attribute, authorization, stderr)
			}
		}
	}
}
