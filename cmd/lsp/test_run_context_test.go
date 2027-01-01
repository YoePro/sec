package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	lspserver "sec/internal/lsp/server"
	platformtarget "sec/internal/platform/target"
)

// editorRunProject activates the same project fixture as the native CLI tests.
// Rules: rules/tooling/cli.md §12; rules/tooling/testing.md §§26,39.7.
func editorRunProject(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	const fixture = "../../testdata/projects/test_named_scope"
	if err := filepath.WalkDir(fixture, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(fixture, path)
		if err != nil {
			return err
		}
		if relative == "manifest.toml" {
			relative = filepath.Join(".sec", "sec.toml")
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		destination := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			return err
		}
		return os.WriteFile(destination, text, 0600)
	}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "calc", "context_test.sec")
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return root, file, string(text)
}

// TestEditorRunNamedContext preserves exact compiler-owned selectors and plan
// options. An override has to reach both semantic metadata and the Run command.
// Rules: rules/tooling/cli.md §§12.2-12.7; rules/tooling/testing.md §§26.4,39.
func TestEditorRunNamedContext(t *testing.T) {
	root, file, text := editorRunProject(t)
	overlay := sourceOverlay{Targets: map[string]lspTargetSelection{normalizedSourcePath(root): {LogicalTarget: "app", Variant: "first", Profile: "other"}}}
	result, err := discoverTests(uriFromPath(file), text, "^override$", overlay)
	if err != nil || !result.CompilationValid || len(result.Tests) != 1 {
		t.Fatal(result, err)
	}
	run := result.Tests[0].Actions[0]
	want := []string{"test", "--json", "app", "--variant", "first", "--profile", "other", "--target", "linux-amd64", "--run", "^(?:override)$", "--file", "calc/context_test.sec"}
	if run.Selection.Profile != "other" || run.Selection.ProjectRoot != root || !reflect.DeepEqual(run.Command, want) {
		t.Fatal(run)
	}
	// This provider is deliberately platform-limited; never call a foreign plan
	// available just because the compiler can analyze its source.
	if !run.Available && !strings.Contains(run.Reason, "execution provider") {
		t.Fatal(run)
	}
	for _, variant := range []string{"foreign", "missing"} {
		overlay.Targets[normalizedSourcePath(root)] = lspTargetSelection{LogicalTarget: "app", Variant: variant, Profile: "checked"}
		result, err = discoverTests(uriFromPath(file), text, "^context$", overlay)
		if err != nil {
			t.Fatal(err)
		}
		if result.CompilationValid && len(result.Tests) != 0 {
			action := result.Tests[0].Actions[0]
			if action.Available || action.Reason == "" || action.Command != nil || action.Selection.LogicalTarget != "app" {
				t.Fatal(action)
			}
		}
	}
}

// Rules: rules/tooling/cli.md §§12.2.3,12.5; rules/tooling/testing.md §39.7.
func TestEditorRunUnavailableProjectSnapshot(t *testing.T) {
	root, file, text := editorRunProject(t)
	manifest := filepath.Join(root, ".sec", "sec.toml")
	disk, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	for name, overlay := range map[string]sourceOverlay{
		"unsupported profile": {Targets: map[string]lspTargetSelection{normalizedSourcePath(root): {LogicalTarget: "app", Variant: "first", Profile: "unavailable"}}},
		"unsaved manifest":    {Sources: lspserver.SourceOverlay{manifest: string(disk) + "\n# unsaved\n"}, Targets: map[string]lspTargetSelection{normalizedSourcePath(root): {LogicalTarget: "app", Variant: "first"}}},
	} {
		result, err := discoverTests(uriFromPath(file), text, "^context$", overlay)
		if err != nil || !result.CompilationValid || len(result.Tests) != 1 {
			t.Fatal(name, result, err)
		}
		action := result.Tests[0].Actions[0]
		if action.Available || action.Reason == "" || action.Command != nil {
			t.Fatal(name, action)
		}
	}
}

// A valid project that the current CLI catalog cannot represent never gets an
// executable editor command. In particular a Target source is not guessed from
// the test document's directory when its declared production scope is absent.
// Rules: rules/tooling/cli.md §§12.3.3,12.5; rules/tooling/testing.md §39.7.
func TestEditorRunUnsupportedProductionScope(t *testing.T) {
	root, file, _ := editorRunProject(t)
	manifest := filepath.Join(root, ".sec", "sec.toml")
	text, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	text = []byte(strings.Replace(string(text), "source = \"calc\"", "source = \".\"", 1))
	if err := os.WriteFile(manifest, text, 0600); err != nil {
		t.Fatal(err)
	}
	overlay := sourceOverlay{Targets: map[string]lspTargetSelection{normalizedSourcePath(root): {LogicalTarget: "app", Variant: "first", Profile: "checked"}}}
	request := lspPlanRequest(file, overlay, platformtarget.Target{OS: "linux", Arch: "amd64"})
	selected := testRunSelections(request)(testDiscoverySelection{Scope: "test", Module: "calc", Files: []string{file}, TargetOS: "linux", TargetArch: "amd64", LogicalTarget: "app", Variant: "first"})
	action := testActions(selected)[0]
	if action.Available || action.Command != nil || action.Reason == "" {
		t.Fatal(action)
	}
}
