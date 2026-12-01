package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// MD053-T27–T29: declared guarantees permit template checking, while one
// concrete pure specialization cannot excuse a missing abstract guarantee.
// Invalid template proofs stop before any Semantic IR output.
// Rules: rules/compiler/monomorphization.md — §§5.4,12.5;
// rules/declarations/generics.md — §14 Amendment MD-053.
func TestGenericInterfaceEffectsCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.sec")
	const source = `module main
interface Reader {
    @noAlloc
    @noPanic
    @noBlock
    fn Read() int
}
type Quiet struct { value: int, }
impl Quiet implements Reader {
    fn Read() int { return self.value }
}
@noAlloc
@noPanic
@noBlock
fn Template[T: Reader](value: ref T) int { return value.Read() }
fn Use(value: ref Quiet) int { return Template[Quiet](value) }
`
	if err := os.WriteFile(path, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runCLIForDiagnostics(t, "check", path); code != 0 {
		t.Fatal(code, stderr)
	}
	// Remove only the interface guarantee; the template's explicit promise
	// and the concrete pure implementation both remain.
	invalid := strings.Replace(source, "    @noPanic\n", "", 1)
	if err := os.WriteFile(path, []byte(invalid), 0644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", path, "--diagnostic-format=json", "-o", "-")
	if code != 3 || stdout != "" {
		t.Fatal(code, stdout, stderr)
	}
	doc := decodeOccurrenceDocument(t, stderr)
	if len(doc.Occurrences) != 1 || doc.Occurrences[0].ID == nil || *doc.Occurrences[0].ID != diagnostics.NoPanicViolation || doc.Occurrences[0].Primary == nil || len(doc.Occurrences[0].Related) == 0 || !strings.Contains(stderr, "Template") {
		t.Fatal(stderr)
	}
}
