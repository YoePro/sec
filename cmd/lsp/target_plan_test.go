package main

import (
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"testing"
)

func TestLSPAnalyzerUsesProjectScalarPlan(t *testing.T) {
	dir := t.TempDir()
	manifestDir := filepath.Join(dir, ".sec")
	if err := os.MkdirAll(manifestDir, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := `[project]
name = "target-plan"

[variant.embedded]
os = "linux"
arch = "armv7"

[target.app]
kind = "command"
source = "cmd/app"
variants = [
    "embedded",
]
`
	if err := os.WriteFile(filepath.Join(manifestDir, "sec.toml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(dir, "cmd", "app", "main.sec")
	if err := os.MkdirAll(filepath.Dir(sourcePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sourcePath, []byte("module main\n"), 0644); err != nil {
		t.Fatal(err)
	}

	analyzer := newLSPAnalyzer(uriFromPath(sourcePath))
	if got := analyzer.Types()["int"].BitWidth; got != 32 {
		t.Fatalf("LSP int width = %d, want project-selected 32", got)
	}
	if got := analyzer.Types()["uint"].BitWidth; got != 32 {
		t.Fatalf("LSP uint width = %d, want project-selected 32", got)
	}
	if got := analyzer.Types()["float"].FloatBits; got != 32 {
		t.Fatalf("LSP float width = %d, want project-selected 32", got)
	}
	reported := analyze(uriFromPath(sourcePath), "module main\n\nfn Value() void {\n    let value: int := 3000000000\n    discard value\n}\n")
	assertDiagnosticMessage(t, reported, "overflows int")
}

func TestLSPScalarPlanRejectsAmbiguousProjectVariants(t *testing.T) {
	dir := t.TempDir()
	manifestDir := filepath.Join(dir, ".sec")
	if err := os.MkdirAll(manifestDir, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := `[variant.linux32]
os = "linux"
arch = "armv7"

[variant.linux64]
os = "linux"
arch = "amd64"

[target.app]
source = "."
variants = ["linux32", "linux64"]
`
	if err := os.WriteFile(filepath.Join(manifestDir, "sec.toml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(dir, "main.sec")
	if _, err := lspScalarPlan(sourcePath); err == nil {
		t.Fatal("lspScalarPlan accepted a project with two distinct active scalar plans")
	}
	if got := newLSPAnalyzer(uriFromPath(sourcePath)).Types()["int"].BitWidth; got != 0 {
		t.Fatalf("ambiguous target unexpectedly selected %d-bit int", got)
	}
}

// TestLSPStrictArenaDemand uses the selected project policy at editing depth
// and preserves the mandatory diagnostic and its unproven classification.
// Rules: rules/platform/target_profiles.md §41B; rules/memory/arena.md §114A.
func TestLSPStrictArenaDemand(t *testing.T) {
	root := t.TempDir()
	manifest := `[project]
name = "arena-check"

[variant.linux]
os = "linux"
arch = "amd64"

[variant.linux.allocation]
bounded_memory = "strict"

[target.app]
kind = "command"
source = "cmd/app"
variants = ["linux"]
`
	data, err := os.ReadFile("../../testdata/sema/arena_demand_report.sec")
	if err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{".sec/sec.toml": manifest, "cmd/app/main.sec": string(data)} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "cmd", "app", "main.sec")
	for _, reported := range analyze(uriFromPath(path), string(data)) {
		if reported.Code == diagnostics.ArenaDemandProofUnavailable {
			if reported.Severity != 1 || reported.Data == nil || reported.Data.ProofState != diagnostics.ProofUnproven {
				t.Fatalf("unexpected proof diagnostic: %+v", reported)
			}
			return
		}
	}
	t.Fatal("strict project plan did not report the missing Arena proof")
}
