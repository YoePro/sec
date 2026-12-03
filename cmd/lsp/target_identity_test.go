package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestLSPTargetAliasIdentity verifies project resolution preserves the same
// canonical plan for alias spellings and rejects unknown identities.
// Rules: rules/platform/platform_model.md §§16,21; rules/tooling/lsp.md — Target-aware analysis.
func TestLSPTargetAliasIdentity(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".sec"), 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "main.sec")
	if err := os.WriteFile(file, []byte("module main\n"), 0644); err != nil {
		t.Fatal(err)
	}
	write := func(osName string) {
		t.Helper()
		manifest := "[variant.default]\nos = \"" + osName + "\"\narch = \"amd64\"\n\n[target.app]\nsource = \".\"\nvariants = [\"default\"]\n"
		if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(manifest), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("macos")
	canonical, err := lspScalarPlan(file)
	if err != nil {
		t.Fatal(err)
	}
	write("darwin")
	alias, err := lspScalarPlan(file)
	if err != nil || !reflect.DeepEqual(alias, canonical) {
		t.Fatal("LSP alias changed resolved plan", alias, canonical, err)
	}
	write("not-an-os")
	if _, err := lspScalarPlan(file); err == nil {
		t.Fatal("LSP accepted unknown target identity")
	}
}
