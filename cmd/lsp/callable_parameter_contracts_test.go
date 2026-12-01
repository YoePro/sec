package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Editor diagnostics and presentation consume canonical callable contracts;
// edits cannot leave an erased ownership mode or a stale callable signature.
// Rules: rules/tooling/lsp.md — Hover, Signature help, Snapshots;
// rules/declarations/lambda-functions.md — §§7,11,30.
func TestCallableParameterContractsLSP(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, fixture := range []string{"valid", "invalid", "valid"} {
		source, err := os.ReadFile("../../testdata/sema/callable_parameter_contracts/" + fixture + "/main.sec")
		if err != nil {
			t.Fatal(err)
		}
		text := string(source)
		errors := 0
		for _, d := range analyze(uri, text) {
			if d.Severity == 1 {
				errors++
			}
		}
		if fixture == "invalid" {
			if errors < 6 {
				t.Fatal("missing ownership/type diagnostics", errors)
			}
			continue
		}
		if errors != 0 {
			t.Fatal("valid contract rejected", analyze(uri, text))
		}
		for _, item := range []struct {
			marker, signature string
			active            int
		}{
			{"take(2)", "fn(-> int) void", 0},
			{"stored.Call(4)", "fn(-> int) void", 0},
			{"generic(<-next)", "fn(-> int) void", 0},
			{"count(0, values...)", "fn(int, ...int) uint", 1},
			{"variadic(1, 2, 3)", "fn(...int) uint", 0},
		} {
			offset := strings.Index(text, item.marker) + strings.Index(item.marker, ")")
			help, ok := signatureHelpForSource(uri, text, offsetPosition(text, offset))
			if !ok || len(help.Signatures) != 1 || help.Signatures[0].Label != item.signature || help.ActiveParameter != item.active {
				t.Fatalf("%s: %+v", item.marker, help)
			}
		}
		offset := strings.Index(text, "take(2)") + 1
		hover, ok := hoverForSource(uri, text, offsetPosition(text, offset))
		if !ok || !strings.Contains(hover.Contents.Value, "fn(-> int) void") {
			t.Fatal(hover)
		}
	}
}
