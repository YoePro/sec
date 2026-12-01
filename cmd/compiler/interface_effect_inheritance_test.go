package main

import (
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"strings"
	"testing"
)

// Effect-set conflicts must block the public compiler pipeline before IR is
// emitted; equal normalized contracts keep ordinary interface inheritance.
// Rules: rules/declarations/interfaces.md — §5 Amendment MD-053;
// rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md — §4.
func TestInterfaceEffectInheritanceCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.sec")
	const prelude = `module main
interface A {
    @noAlloc
    @noPanic
    fn Value() int
}
interface B {
    @noPanic
    @noAlloc
    fn Value() int
}
`
	if err := os.WriteFile(path, []byte(prelude+"interface Combined implements A, B {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := runCLIForDiagnostics(t, "check", path); code != 0 {
		t.Fatal(code, stderr)
	}
	const incompatible = `interface C {
    @noAlloc
    fn Value() int
}
interface Conflict implements A, C {}
`
	if err := os.WriteFile(path, []byte(prelude+incompatible), 0644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", path, "--diagnostic-format=json", "-o", "-")
	if code != 3 || stdout != "" || !strings.Contains(stderr, "inherited interface method Value conflicts in Conflict") {
		t.Fatal(code, stdout, stderr)
	}
	doc := decodeOccurrenceDocument(t, stderr)
	if doc.Summary.Errors != 1 || len(doc.Occurrences) != 1 || doc.Occurrences[0].ID == nil || *doc.Occurrences[0].ID != diagnostics.InterfaceMemberIncompatible || doc.Occurrences[0].Unregistered || len(doc.Occurrences[0].Help) == 0 || doc.Occurrences[0].Primary == nil || len(doc.Occurrences[0].Related) == 0 {
		t.Fatal(stderr)
	}
}
