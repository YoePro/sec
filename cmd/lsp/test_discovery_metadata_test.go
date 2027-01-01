package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf16"

	lspserver "sec/internal/lsp/server"
	"sec/internal/sema"
)

// TestLSPTestDiscoveryMetadata checks file/module discovery with unsaved siblings,
// compiler-owned categories/identities, the sec test command of an available
// Run action and the explicitly unavailable Debug action.
// Rules: rules/tooling/testing.md §§25–26,39.1–39.7,43.6.
func TestLSPTestDiscoveryMetadata(t *testing.T) {
	directory := t.TempDir()
	production := filepath.Join(directory, "example.sec")
	active := filepath.Join(directory, "active_test.sec")
	sibling := filepath.Join(directory, "sibling_test.sec")
	unrelated := filepath.Join(directory, "other_test.sec")
	files := map[string]string{
		production: "module example\nfn Read() int { return 1 }\n",
		active:     "module example\ntest \"one.* / 𐐀\" { testing.ExpectEqual(1, Read()) }\n",
		sibling:    "module example\ntest \"disk\" {}\n",
		unrelated:  "module other\ntest \"unrelated\" {}\n",
	}
	for file, text := range files {
		if err := os.WriteFile(file, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	overlay := sourceOverlay{Sources: lspserver.SourceOverlay{
		normalizedSourcePath(sibling): "module example\r\ntest \"overlay 𐐀\" {}\r\n",
	}}
	uri := uriFromPath(active)
	module, err := discoverTestsInScope(uri, files[active], "", "module", overlay)
	if err != nil || !module.CompilationValid || module.CompilationMode != sema.CompilationTest || len(module.Tests) != 2 || len(module.Actions) != 2 {
		t.Fatal(module, err)
	}
	names := []string{}
	for _, metadata := range module.Tests {
		names = append(names, metadata.Name)
		if metadata.Module != "example" || metadata.Category != sema.TestWhiteBox || len(metadata.Identity) != 1 || metadata.Identity[0] != metadata.Name {
			t.Fatal(metadata)
		}
		if len(metadata.Actions) != 2 {
			t.Fatal(metadata)
		}
		for _, action := range metadata.Actions {
			if action.Selection.Scope != "test" || !reflect.DeepEqual(action.Selection.Identity, metadata.Identity) || action.Selection.Module != metadata.Module || action.Selection.TargetOS == "" || action.Selection.TargetArch == "" {
				t.Fatal(action)
			}
			// Run is the canonical sec test --json invocation of exactly this
			// test; Debug stays unavailable with its reason (LT-J, LT-K).
			wantRun := []string{"test", "--json", "--target", action.Selection.TargetOS + "-" + action.Selection.TargetArch, "--run", action.Selection.Run, active}
			if metadata.Name == "overlay 𐐀" {
				wantRun[len(wantRun)-1] = sibling
			}
			if action.Kind == "run" && (!action.Available || action.Reason != "" || !reflect.DeepEqual(action.Command, wantRun)) ||
				action.Kind == "debug" && (action.Available || action.Reason == "" || action.Command != nil) {
				t.Fatalf("%s action = %+v", action.Kind, action)
			}
			filter, err := regexp.Compile(action.Selection.Run)
			if err != nil || !filter.MatchString(metadata.Name) || filter.MatchString(metadata.Name+"suffix") || filter.MatchString("prefix"+metadata.Name) {
				t.Fatalf("non-exact selection: %+v %v", action, err)
			}
		}
		if metadata.Name == "overlay 𐐀" {
			if metadata.Location.URI != uriFromPath(sibling) || metadata.Location.Range.Start.Line != 1 || metadata.Location.Range.End.Character-metadata.Location.Range.Start.Character != len(utf16.Encode([]rune("\""+metadata.Name+"\""))) {
				t.Fatalf("overlay range: %+v", metadata)
			}
		}
	}
	if !reflect.DeepEqual(names, []string{"one.* / 𐐀", "overlay 𐐀"}) {
		t.Fatal(names)
	}
	for _, action := range module.Actions {
		if action.Selection.Scope != "module" || !reflect.DeepEqual(action.Selection.Files, []string{active, sibling}) || action.Available != (action.Kind == "run") {
			t.Fatal(action)
		}
		if action.Kind == "run" && !reflect.DeepEqual(action.Command[len(action.Command)-2:], []string{active, sibling}) {
			t.Fatalf("module run command = %v", action.Command)
		}
	}
	// Action storage is detached from both the sibling action and public identity.
	original := module.Tests[0].Identity[0]
	module.Tests[0].Actions[0].Selection.Identity[0] = "changed"
	module.Tests[0].Actions[0].Selection.Files[0] = "changed"
	if module.Tests[0].Identity[0] != original || module.Tests[0].Actions[1].Selection.Identity[0] != original || module.Tests[0].Actions[1].Selection.Files[0] != active {
		t.Fatal("action metadata aliases")
	}
	module.Actions[0].Selection.Files[0] = "changed"
	if module.Actions[1].Selection.Files[0] != active {
		t.Fatal("aggregate action metadata aliases")
	}
	file, err := discoverTests(uri, files[active], "", overlay)
	if err != nil || len(file.Tests) != 1 || file.Scope != "file" || file.Actions[0].Selection.Scope != "file" {
		t.Fatal(file, err)
	}
	filtered, err := discoverTestsInScope(uri, files[active], "^overlay", "module", overlay)
	if err != nil || len(filtered.Tests) != 1 || filtered.Actions[0].Selection.Run != "^overlay" || !reflect.DeepEqual(filtered.Actions[0].Selection.Files, []string{sibling}) {
		t.Fatal(filtered, err)
	}
	empty, err := discoverTestsInScope(uri, files[active], "absent", "module", overlay)
	if err != nil || !empty.CompilationValid || len(empty.Tests) != 0 || len(empty.Actions) != 0 {
		t.Fatal(empty, err)
	}
	fromProduction, err := discoverTestsInScope(uriFromPath(production), files[production], "", "module", overlay)
	if err != nil || !fromProduction.CompilationValid || len(fromProduction.Tests) != 2 {
		t.Fatal(fromProduction, err)
	}
	if analyzer := newLSPAnalyzer(uriFromPath(production)); analyzer.CompilationMode() != sema.CompilationProduction {
		t.Fatal("test view leaked to ordinary analysis")
	}
	if analyzer := newLSPAnalyzer(uri); analyzer.CompilationMode() != sema.CompilationTest {
		t.Fatal("ordinary test-document queries do not use test mode")
	}

	for _, item := range analyze(uriFromPath(production), files[production]) {
		if item.Severity == 1 {
			t.Fatal("production analysis changed", item)
		}
	}
	created := filepath.Join(directory, "created_test.sec")
	overlay.Sources[normalizedSourcePath(created)] = `module example
test "created" {}
`
	withCreated, err := discoverTestsInScope(uri, files[active], "", "module", overlay)
	if err != nil || !withCreated.CompilationValid || len(withCreated.Tests) != 3 {
		t.Fatal(withCreated, err)
	}
	delete(overlay.Sources, normalizedSourcePath(created))
	withoutCreated, err := discoverTestsInScope(uri, files[active], "", "module", overlay)
	if err != nil || len(withoutCreated.Tests) != 2 {
		t.Fatal(withoutCreated, err)
	}
	for _, scope := range []string{"project", "unknown"} {
		if _, err := discoverTestsInScope(uri, files[active], "", scope, overlay); err == nil {
			t.Fatalf("unsupported scope %q accepted", scope)
		}
	}
}

// TestLSPIntegrationTestDiscovery verifies project tests/ classification and
// real protocol responses from unsaved snapshots, including invalid requests.
// Rules: rules/tooling/testing.md §§8.1,39.1–39.7; rules/tooling/lsp.md Snapshots.
func TestLSPIntegrationTestDiscovery(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "tests", "example", "case_test.sec")
	manifest := "[project]\nname='demo'\nuuid='550e8400-e29b-41d4-a716-446655440000'\n[version]\nmajor=1\nminor=0\nrevision=0\nbuild=0\nformat='[major].[minor].[revision]'\n"
	files := map[string]string{filepath.Join(root, ".sec", "sec.toml"): manifest, source: "module example\ntest \"disk\" {}\n"}
	for file, text := range files {
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	uri := uriFromPath(source)

	if analyzer := newLSPAnalyzer(uri); analyzer.CompilationMode() != sema.CompilationTest {
		t.Fatal("integration-test query does not use test mode")
	}
	var out bytes.Buffer
	server := &server{out: &out, documentSnapshots: lspserver.NewDocuments()}
	initialized := lspTestDecode[map[string]any](t, lspTestRequest(t, server, "initialize", map[string]any{}))
	advertised := initialized["capabilities"].(map[string]any)["experimental"].(map[string]any)["testDiscovery"].(map[string]any)
	if advertised["method"] != "sec/tests" || advertised["executionAvailable"] != true || advertised["executionCommand"] != "sec test --json" || advertised["debugAvailable"] != false {
		t.Fatal(advertised)
	}
	server.documentSnapshots.Open(uri, 2, "module example\ntest \"unsaved\" {}\n")
	result := lspTestDecode[testDiscoveryResult](t, lspTestRequest(t, server, "sec/tests", testDiscoveryParams{TextDocument: textDocumentIdentifier{URI: uri}}))
	if !result.CompilationValid || len(result.Tests) != 1 || result.Tests[0].Category != sema.TestIntegration || result.Tests[0].Name != "unsaved" || result.Tests[0].Actions[1].Kind != "debug" {
		t.Fatal(result)
	}
	invalid := lspTestRequest(t, server, "sec/tests", testDiscoveryParams{TextDocument: textDocumentIdentifier{URI: uri}, Scope: "project"})
	if invalid.Error == nil || invalid.Error.Code != -32602 {
		t.Fatal(invalid)
	}
	missing := lspTestRequest(t, server, "sec/tests", testDiscoveryParams{TextDocument: textDocumentIdentifier{URI: uri + "missing"}})
	if missing.Error == nil || missing.Error.Code != -32602 {
		t.Fatal(missing)
	}
	server.documentSnapshots.Open(uri, 3, "module example\ntest \"invalid\" { testing.Expect(unknown) }\n")
	result = lspTestDecode[testDiscoveryResult](t, lspTestRequest(t, server, "sec/tests", testDiscoveryParams{TextDocument: textDocumentIdentifier{URI: uri}}))
	if result.CompilationValid || len(result.Tests) != 0 || len(result.Actions) != 0 {
		t.Fatal("invalid compilation exposed actions", result)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out.Reset()
	server.out = &out
	params, _ := json.Marshal(testDiscoveryParams{TextDocument: textDocumentIdentifier{URI: uri}})
	if err := server.handleAnalysisContext(ctx, rpcMessage{Method: "sec/tests", ID: json.RawMessage("9"), Params: params}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "-32800") {
		t.Fatal("cancelled discovery returned metadata", out.String())
	}
}

// TestLSPTestDiscoveryTargetContext retains an explicitly selected logical plan
// and gives a source directive precedence without fabricating a Variant identity.
// Rules: rules/tooling/testing.md §§26.4,34.2,39.4–39.7;
// rules/tooling/lsp.md — Target-aware analysis.
func TestLSPTestDiscoveryTargetContext(t *testing.T) {
	root, _, _ := targetSelectionFixture(t)
	file := filepath.Join(root, "app", "metadata_test.sec")
	text := "module main\ntest \"metadata\" {}\n"
	uri := uriFromPath(file)
	overlay := sourceOverlay{Targets: map[string]lspTargetSelection{normalizedSourcePath(root): {LogicalTarget: "app", Variant: "large"}}}
	result, err := discoverTests(uri, text, "", overlay)
	if err != nil || !result.CompilationValid || len(result.Tests) != 1 {
		t.Fatal(result, err)
	}
	selection := result.Tests[0].Actions[0].Selection
	if selection.LogicalTarget != "app" || selection.Variant != "large" || selection.TargetOS != "linux" || selection.TargetArch != "amd64" {
		t.Fatal(selection)
	}
	directed, err := discoverTests(uri, "#target(os: \"linux\", arch: \"amd64\")\n"+text, "", overlay)
	if err != nil || !directed.CompilationValid || len(directed.Tests) != 1 {
		t.Fatal(directed, err)
	}
	selection = directed.Tests[0].Actions[0].Selection
	if selection.LogicalTarget != "app" || selection.Variant != "large" || selection.TargetOS != "linux" || selection.TargetArch != "amd64" {
		t.Fatal("same-platform directive lost the actual named configuration", selection)
	}
}

// TestLSPTestRunActionNeedsCanonicalPlan keeps Run unavailable, with its
// reason and without a command, when the editor selected a logical
// Target/Variant without canonical project scope, or no target is known; it never
// substitutes another plan (testing.md §§ 26.4, 39.5-39.7).
func TestLSPTestRunActionNeedsCanonicalPlan(t *testing.T) {
	base := testDiscoverySelection{Scope: "test", Module: "m", Identity: []string{"t"}, Files: []string{"/p/m_test.sec"}, Run: "^(?:t)$", TargetOS: "linux", TargetArch: "amd64"}
	for name, selection := range map[string]testDiscoverySelection{
		"logical target": func() testDiscoverySelection { s := base; s.LogicalTarget, s.Variant = "app", "native"; return s }(),
		"no target":      func() testDiscoverySelection { s := base; s.TargetOS = ""; return s }(),
	} {
		run := testActions(selection)[0]
		if run.Kind != "run" || run.Available || run.Reason == "" || run.Command != nil {
			t.Fatalf("%s: %+v", name, run)
		}
	}
	if run := testActions(base)[0]; !run.Available || !reflect.DeepEqual(run.Command, []string{"test", "--json", "--target", "linux-amd64", "--run", "^(?:t)$", "/p/m_test.sec"}) {
		t.Fatalf("canonical run = %+v", run)
	}
}
