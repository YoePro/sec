package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/sema"
)

// MD-138 T42/T44: the real enabled request cache invalidates a dependent
// document when only its sibling callee changes; inferred, exported callable
// types and declared contracts, diagnostics and signature help all refresh.
// Requirement clauses never suppress the independent verified attributes.
// Rules: rules/concurrency/cancellation.md — §56(11), §59(8);
// rules/tooling/lsp.md — Snapshots; rules/foundations/attributes.md — @noPanic.
func TestExecutionRequirementIncrementalLSP(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	root := t.TempDir()
	path := filepath.Join(root, "main.sec")
	sibling := filepath.Join(root, "work.sec")
	uri := uriFromPath(path)
	text := "module main\nfn main() void {\n Work()\n}\n"
	var previous *sema.Analyzer
	for _, edit := range []struct {
		clause, body, requirement string
		invalid                   bool
	}{
		{"", "", "", false},
		{"", "Task.Yield()", "require(task)", true},
		{"", "", "", false},
		{"require(task)", "", "require(task)", true},
		{"require(cancellable)", "", "require(cancellable)", true},
		{"", "", "", false},
	} {
		source := "module main\nfn Work() void " + edit.clause + " {\n" + edit.body + "\n}\n"
		overlay := sourceOverlay{Sources: map[string]string{path: text, sibling: source}}
		result, release := cachedLSPAnalysisResult(uri, text, parseProgramForLSP(uri, text), overlay)
		current := result.analyzer
		if current == previous {
			t.Fatal("callee edit reused dependent analysis")
		}
		if (len(result.semanticErrors) > 0) != edit.invalid || len(result.importErrors) != 0 {
			t.Fatalf("%+v: %v / %v", edit, result.semanticErrors, result.importErrors)
		}
		release()
		_, reused, release := cachedLSPAnalysis(uri, text, parseProgramForLSP(uri, text), overlay)
		if reused != current {
			t.Fatal("identical snapshot did not reuse analysis")
		}
		release()
		previous = current
		offset := strings.Index(text, "Work(") + len("Work(")
		help, ok := signatureHelpForSource(uri, text, offsetPosition(text, offset), overlay)
		if !ok || len(help.Signatures) != 1 {
			t.Fatal(help)
		}
		shown := help.Signatures[0].Label + help.Signatures[0].Documentation.Value
		if edit.requirement == "" {
			if strings.Contains(shown, "require(") {
				t.Fatal("stale signature:", shown)
			}
		} else if !strings.Contains(shown, edit.requirement) {
			t.Fatal("missing requirement:", shown)
		}
	}
	// An explicit task contract supplies context, never a no-panic guarantee.
	text = "module main\n@noPanic\nfn Work() void require(task) { panic(\"boom\") }\n"
	result, release := cachedLSPAnalysisResult(uri, text, parseProgramForLSP(uri, text), sourceOverlay{})
	defer release()
	if len(result.semanticErrors) == 0 {
		t.Fatal("require(task) disabled @noPanic")
	}
	found := false
	for _, err := range result.semanticErrors {
		found = found || strings.Contains(err.Message, "noPanic")
	}
	if !found {
		t.Fatal(result.semanticErrors)
	}
}

// Imported exported signatures must invalidate the importer with an enabled
// cache even when the importer text and selected targets do not change.
// Rules: rules/concurrency/cancellation.md — §56(11); MD-138 T42.
func TestExecutionRequirementImportedEditLSP(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	root := t.TempDir()
	for _, name := range []string{"sec/stdlib", "app/util"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "app", "main.sec")
	imported := filepath.Join(root, "app", "util", "util.sec")
	text := "module main\nimport \"util\"\nfn main() void { util.Work() }\n"
	for _, body := range []string{"", "Task.Yield()", ""} {
		source := "module util\nfn Work() void {\n" + body + "\n}\n"
		if err := os.WriteFile(imported, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		overlay := sourceOverlay{Sources: map[string]string{path: text, imported: source}}
		result, release := cachedLSPAnalysisResult(uriFromPath(path), text, parseProgramForLSP(uriFromPath(path), text), overlay)
		if len(result.importErrors) != 0 || (len(result.semanticErrors) == 0) != (body == "") {
			t.Fatal(body, result.importErrors, result.semanticErrors)
		}
		release()
	}
}
