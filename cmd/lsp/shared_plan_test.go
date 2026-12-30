package main

import (
	"os"
	"path/filepath"
	"testing"

	platformtarget "sec/internal/platform/target"
)

// The editor resolves a plan as the commands do. A Variant's parameters apply
// when it is the only one for the target, without a selection in the editor,
// and an analysis for another target follows the project's diagnostic rules.
// Rules: rules/tooling/lsp.md — "Target-aware analysis", "Multi-target diagnostics";
// rules/projects/projects.md — §§ 19, 24, 25(2); rules/tooling/diagnostics.md — § 18.
func TestEditorSharesTheCommandsPlan(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".sec"), 0o755); err != nil {
		t.Fatal(err)
	}
	const manifest = "[project]\nname = \"demo\"\n\n[parameters]\nnative = false\n\n[variant.desktop]\nos = \"linux\"\narch = \"amd64\"\n\n[variant.desktop.parameters]\nnative = true\n\n[target.demo]\nkind = \"library\"\nsource = \".\"\nvariants = [\"desktop\"]\n"
	advisory, err := os.ReadFile("../../testdata/tooling/union_empty_catch_all.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(advisory) + "\n@when(config.native)\nfn Chosen() int { return 1 }\n\n@when(!config.native)\nfn Chosen() int { return true }\n"
	path := filepath.Join(root, "main.sec")
	write := func(rules string) {
		t.Helper()
		for file, text := range map[string]string{filepath.Join(root, ".sec", "sec.toml"): manifest + rules, path: source} {
			if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	analyze := func(target platformtarget.Target) targetAnalysisSnapshot {
		t.Helper()
		snapshot, err := analysisForTarget(uriFromPath(path), source, sourceOverlay{}, target)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	write("")
	desktop, other := platformtarget.Target{OS: "linux", Arch: "amd64"}, platformtarget.Target{OS: "linux", Arch: "arm64"}
	if snapshot := analyze(desktop); len(snapshot.Errors) != 0 {
		t.Errorf("the Variant's parameter is not applied: %+v", snapshot.Errors)
	}
	snapshot := analyze(other)
	if len(snapshot.Errors) == 0 {
		t.Error("another target got the Variant's parameter")
	}
	if len(snapshot.Warnings) != 3 {
		t.Fatalf("warnings = %+v", snapshot.Warnings)
	}
	write("\n[diagnostics.rules]\n\"union.implicit-empty-catch-all\" = \"off\"\n")
	if warnings := analyze(other).Warnings; len(warnings) != 0 {
		t.Errorf("the project turned the rule off: %+v", warnings)
	}
}
