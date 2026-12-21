package main

import (
	"os"
	"path/filepath"
	"testing"

	"sec/internal/diagnostics"
)

// The compiler accepts declared abstract guarantees and keeps caller argument
// effects mandatory. Invalid proofs stop before emitting Semantic IR.
// Rules: rules/declarations/interfaces.md — §7 Amendment MD-053;
// rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md — §5.
func TestInterfaceViewEffectsCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.sec")
	const prelude = `module main
interface Reader {
    @noAlloc
    @noPanic
    @noBlock
    fn Read(value: int) int
}
@noAlloc
@noPanic
@noBlock
fn Caller(value: ref Reader, divisor: int) int {
`
	for _, tc := range []struct{ body, id string }{
		{"discard divisor\nreturn value.Read(1)", ""},
		{"return value.Read(100 / divisor)", diagnostics.NoPanicViolation},
	} {
		if err := os.WriteFile(path, []byte(prelude+tc.body+"\n}\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if tc.id == "" {
			if _, stderr, code := runCLIForDiagnostics(t, "check", path); code != 0 {
				t.Fatal(code, stderr)
			}
			continue
		}
		stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", path, "--diagnostic-format=json", "-o", "-")
		if code != 3 || stdout != "" {
			t.Fatal(code, stdout, stderr)
		}
		doc := decodeOccurrenceDocument(t, stderr)
		if len(doc.Occurrences) != 1 || doc.Occurrences[0].ID == nil || *doc.Occurrences[0].ID != tc.id || doc.Occurrences[0].Unregistered || doc.Occurrences[0].Primary == nil || len(doc.Occurrences[0].Related) == 0 {
			t.Fatal(stderr)
		}
	}
}
