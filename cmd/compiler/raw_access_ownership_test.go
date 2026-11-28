package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shared compiler rejects ownership-invalid ordinary raw access before
// emitting IR, including deferred concrete generic requirements.
// Rules: rules/memory/raw_pointers.md — §§11–12,31,34.
func TestRawAccessOwnershipCLI(t *testing.T) {
	for _, tc := range []struct {
		file   string
		errors int
	}{{"valid.sec", 0}, {"access_invalid.sec", 4}, {"generic_invalid.sec", 3}} {
		source, err := os.ReadFile("../../testdata/sema/raw_access_ownership/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "main.sec")
		if err := os.WriteFile(path, source, 0600); err != nil {
			t.Fatal(err)
		}
		for _, command := range []string{"check", "emit-ir"} {
			if tc.errors == 0 && command == "emit-ir" {
				continue
			} // Raw operations retain their separate physical-lowering gate.
			args := []string{command, path, "--diagnostic-format=json"}
			if command == "emit-ir" {
				args = append(args, "-o", "-")
			}
			stdout, stderr, code := runCLIForDiagnostics(t, args...)
			wantCode := 0
			if tc.errors > 0 {
				wantCode = 3
			}
			if code != wantCode {
				t.Fatal(tc.file, command, code, stderr)
			}
			if command == "emit-ir" && stdout != "" {
				t.Fatal("invalid raw access produced IR", stdout)
			}
			doc := decodeOccurrenceDocument(t, stderr)
			if doc.Summary.Errors != tc.errors {
				t.Fatal(tc.file, stderr)
			}
			for _, d := range doc.Occurrences {
				if d.Unregistered {
					t.Fatal("unregistered raw access error", d)
				}
			}
		}
	}
}

// Compiler inspection shows established non-nullness without advertising
// lifetime/alignment proofs or inventing a new nullable-reference type.
// Rules: rules/platform/ffi.md — §11; rules/memory/raw_pointers.md — §§18A,32,35.
func TestRawNonNullFactAnalysis(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/raw_nonnull/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "main.sec")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "analyse", "--verbose", path)
	if code != 0 {
		t.Fatal(code, stderr)
	}
	for _, want := range []string{"Nullability: proven non-null", "Nullability: not established", "Address space, range, alignment and lifetime: not established"} {
		if !strings.Contains(stdout+stderr, want) {
			t.Fatal("missing canonical proof projection", want, stdout, stderr)
		}
	}
}
