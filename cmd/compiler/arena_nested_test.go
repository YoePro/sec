package main

import (
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"testing"
)

// CLI checks and analysis share mandatory parent-domain invalidation and
// borrowed-child escape errors with precise child declaration provenance.
// Rules: rules/memory/arena.md §§10,36,43–44,51,119.
func TestNestedArenaCompiler(t *testing.T) {
	for _, command := range []string{"check", "analyse"} {
		_, output, code := runCLIForDiagnostics(t, command, "../../testdata/sema/arena_nested_invalid.sec", "--diagnostic-format=json")
		if code != 3 {
			t.Fatalf("%s: code %d: %s", command, code, output)
		}
		doc := withoutArenaHeadroomAdvice(decodeOccurrenceDocument(t, output))
		if doc.Summary.Errors != 8 {
			t.Fatalf("%s: %s", command, output)
		}
		for _, d := range doc.Occurrences {
			wantRelated := 2
			if d.ID != nil && *d.ID == diagnostics.BorrowOwnershipEndConflict {
				wantRelated = 1
			}
			if d.ID == nil || (*d.ID != diagnostics.ArenaResetLiveDependency && *d.ID != diagnostics.ArenaReleaseLiveDependency && *d.ID != diagnostics.BorrowOwnershipEndConflict) || len(d.Help) == 0 || len(d.Related) != wantRelated || d.Primary == nil {
				t.Fatalf("incomplete child dependency: %+v", d)
			}
		}
		_, output, code = runCLIForDiagnostics(t, command, "../../testdata/sema/arena_nested_valid.sec", "--diagnostic-format=json")
		if code != 0 {
			t.Fatalf("%s rejected released/scoped children: %s", command, output)
		}
	}
}

// Joined parent alternatives and multiple children keep source-local proof
// diagnostics at every compiler gate, and no rejected operation emits IR.
// Rules: rules/memory/arena.md §§43–44,51,119–120;
// rules/tooling/diagnostics.md §§9,14,30.
func TestNestedArenaJoinedSourcesCLI(t *testing.T) {
	path := "../../testdata/sema/arena_nested_sources/dependencies_invalid.sec"
	for _, command := range []string{"check", "analyse", "emit-ir"} {
		args := []string{command, path, "--diagnostic-format=json"}
		if command == "emit-ir" {
			args = append(args, "-o", "-")
		}
		stdout, output, code := runCLIForDiagnostics(t, args...)
		if code != 3 {
			t.Fatal(command, code, output)
		}
		if command == "emit-ir" && stdout != "" {
			t.Fatal("invalid lifecycle emitted IR", stdout)
		}
		doc := withoutArenaHeadroomAdvice(decodeOccurrenceDocument(t, output))
		if doc.Summary.Errors != 3 || len(doc.Occurrences) != 3 {
			t.Fatal(command, output)
		}
		for _, d := range doc.Occurrences {
			if d.ID == nil || (*d.ID != diagnostics.ArenaResetLiveDependency && *d.ID != diagnostics.ArenaReleaseLiveDependency) || d.Primary == nil || d.Primary.Span.File != path || len(d.Related) != 2 || d.Related[0].Span.File != path || len(d.Help) != 1 || d.Arguments["proof_state"] != "Invalid" {
				t.Fatalf("%s lost nested-source evidence: %+v", command, d)
			}
		}
	}
}

// Release is a terminal compiler-known lifecycle call; ordinary same-named
// user methods neither consume their receivers nor require a compiler intrinsic.
// Rules: rules/memory/arena.md §§43(2–8),44.
func TestArenaTerminalReleaseCLI(t *testing.T) {
	for _, tc := range []struct {
		file         string
		code, errors int
	}{{"valid.sec", 0, 0}, {"terminal_invalid.sec", 3, 4}} {
		source, err := os.ReadFile("../../testdata/sema/arena_terminal/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		// Compile one module snapshot, not the valid and invalid siblings together.
		path := filepath.Join(t.TempDir(), "main.sec")
		if err := os.WriteFile(path, source, 0600); err != nil {
			t.Fatal(err)
		}
		_, output, code := runCLIForDiagnostics(t, "check", path, "--diagnostic-format=json")
		if code != tc.code {
			t.Fatal(tc.file, code, output)
		}
		doc := withoutArenaHeadroomAdvice(decodeOccurrenceDocument(t, output))
		if doc.Summary.Errors != tc.errors {
			t.Fatal(output)
		}
	}
}
