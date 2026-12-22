package main

import (
	"regexp"
	"testing"

	"sec/internal/testsupport"
)

// TestReferencesPromiseNoMoreThanTheirProof requires that a proven reference
// reaches LLVM as an address alone: no aliasing, nullness, extent or lifetime
// attribute is attached to it, no epoch is carried, and no allocation is made
// to give a borrowed value a home.
// Rules: rules/memory/reference_model.md — §§ 13, 70-76;
// rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 13, 34, 46.
func TestReferencesPromiseNoMoreThanTheirProof(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	promise := `noalias|nonnull|dereferenceable|llvm\.lifetime`
	bare := regexp.MustCompile(promise + `|epoch|@(malloc|calloc|realloc|mmap)\b`)
	for name, forbidden := range map[string]*regexp.Regexp{
		"place_assignment": bare,
		"slice_branches":   bare,
		// Builds text, so its Arena allocates.
		"sequence_for_ref": regexp.MustCompile(promise),
		// A raw pointer promises nothing of its own, also after AsRef, and an
		// Arena reference or a foreign call adds no promise either.
		"raw_references":           regexp.MustCompile(promise),
		"raw_pointer_places":       regexp.MustCompile(promise),
		"foreign_references":       regexp.MustCompile(promise),
		"arena_returned_arguments": regexp.MustCompile(promise),
	} {
		stdout, stderr, code := runCLIForDiagnostics(t, "emit-llvm", "../../testdata/build/native/"+name+".sec", "-o", "-")
		if code != 0 || stdout == "" {
			t.Fatalf("%s: code %d, stderr:\n%s", name, code, stderr)
		}
		// LLVM declares its own intrinsics with attributes.
		own := regexp.MustCompile(`(?m)^declare .*@llvm\..*$`).ReplaceAllString(stdout, "")
		if found := forbidden.FindString(own); found != "" {
			t.Errorf("%s: LLVM IR of proven references contains %q", name, found)
		}
	}
}
