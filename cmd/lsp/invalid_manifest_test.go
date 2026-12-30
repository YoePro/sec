package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	lspserver "sec/internal/lsp/server"
)

// While a manifest is broken the editor drops what it knew from the plan, and
// neither keeps the old target nor falls back to the host. What does not depend
// on a plan goes on working, and a repaired manifest restores the plan.
// Rules: rules/platform/platform_model.md — §§ 26–27; rules/tooling/lsp.md — "Target-aware analysis", "Snapshots".
func TestInvalidManifestDropsPlanFacts(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, ".sec", "sec.toml")
	for _, directory := range []string{".sec", "app"} {
		if err := os.Mkdir(filepath.Join(root, directory), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const valid = "[project]\nname = \"sample\"\n[variant.active]\nos = \"linux\"\narch = \"armv7\"\n[target.app]\nkind = \"command\"\nsource = \"app\"\nvariants = [\"active\"]\n"
	const source = "module main\n\nfn Next(value: int) int {\n    return value + 1\n}\n\nfn main() int {\n    let wide: int := 3000000000\n    return Next(wide)\n}\n"
	uri := uriFromPath(filepath.Join(root, "app", "main.sec"))
	var out bytes.Buffer
	s := &server{out: &out, documentSnapshots: lspserver.NewDocuments(), diagnosticDelay: time.Hour}
	defer s.stopDiagnosticTimers()
	s.documentSnapshots.Open(uri, 1, source)
	directory := normalizedSourcePath(filepath.Dir(pathFromURI(uri)))
	for _, step := range []struct {
		name, manifest string
		planned        bool
	}{
		{"valid", valid, true},
		{"broken text", strings.Replace(valid, "[variant.active]", "[variant.active", 1), false},
		{"unknown target", strings.Replace(valid, "armv7", "no-such-arch", 1), false},
		{"repaired", valid, true},
	} {
		if err := os.WriteFile(manifest, []byte(step.manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := s.handle(rpcMessage{Method: "workspace/didChangeWatchedFiles", Params: json.RawMessage(`{"changes":[]}`)}); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		if err := s.publishDiagnosticBatch(directory, s.diagnosticGeneration[directory]); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(out.String(), "overflows int"); got != step.planned {
			t.Errorf("%s: the width of the plan is known = %t\n%s", step.name, got, out.String())
		}
		if width := newLSPAnalyzer(uri).ScalarPlanWidthBits(); step.planned && width != 32 || !step.planned && width != 0 {
			t.Errorf("%s: width = %d", step.name, width)
		}
		hover, ok := hoverForSource(uri, source, offsetPosition(source, strings.Index(source, "Next(wide)")), s.sourceOverlay())
		if !ok || !strings.Contains(hover.Contents.Value, "fn Next(value: int) int") {
			t.Errorf("%s: hover = %v", step.name, hover)
		}
	}
}
