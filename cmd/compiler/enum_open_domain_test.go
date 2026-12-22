package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sec/internal/testsupport"
	"strings"
	"testing"
)

// Source and inspection IR support the full open enum domain, and the program runs
// natively over the enum's unsigned storage (layout.md § 14(3a)).
// Rules: rules/declarations/enums.md — §§10,12.1;
// rules/compiler/semantic_ir.md — §124; compiler_pipeline.md — §§32–34.
func TestOpenEnumDomainCLI(t *testing.T) {
	const source = "../../testdata/semantic_ir/enum_open_domain.sec"
	stdout, stderr, code := runCLIForDiagnostics(t, "check", source)
	if code != 0 {
		t.Fatal(code, stdout, stderr)
	}
	artifact := filepath.Join(t.TempDir(), "open.ir")
	stdout, stderr, code = runCLIForDiagnostics(t, "emit-ir", source, "-o", artifact)
	if code != 0 {
		t.Fatal(code, stdout, stderr)
	}
	data, err := os.ReadFile(artifact)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "enum.to-integer") != 3 || strings.Count(string(data), "proof=open-enum-domain") != 3 {
		t.Fatalf("missing complete-domain conversions:\n%s", data)
	}
	t.Run("native", func(t *testing.T) {
		testsupport.RequireSecMLIROptPath(t)
		if _, err := exec.LookPath("clang"); err != nil {
			t.Skip("clang unavailable")
		}
		if err := runNativeProgram(t, source); err != nil {
			t.Fatalf("open-domain conversions: %v, want 0 (another status names the failing case)", err)
		}
	})
}
