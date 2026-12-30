package main

import (
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/sema"
)

const analysisChecksSource = `module main

fn Add(a: int32, b: int32) int32 {
    return a + b
}

fn Pick(values: int32[], index: int) int32 {
    return values[index]
}

fn Stop(a: int32, b: int32) int32 {
    assert a != 7
    return a + b
}

fn Certain() int32 {
    let top: int32 := 2147483647
    return top + 1
}

fn Calm(a: bool) bool {
    return !a
}
`

// The two editor settings leave out their own panic sources in hovers at both
// detail depths, never claim that nothing panics, and leave other sources.
//
// Rules:
//   - rules/projects/projects.md — § 23(5)
//   - rules/tooling/lsp.md — § 33(4b)
func TestAnalysisChecksHover(t *testing.T) {
	root := t.TempDir()
	path, manifest := filepath.Join(root, "main.sec"), filepath.Join(root, ".sec", "sec.toml")
	hover := func(t *testing.T, name, settings string) string {
		t.Helper()
		overlay := sourceOverlay{Sources: map[string]string{path: analysisChecksSource, manifest: "[analysis]\n" + settings}}
		result, ok := hoverForSource(uriFromPath(path), analysisChecksSource, offsetPosition(analysisChecksSource, strings.Index(analysisChecksSource, "fn "+name)+3), overlay)
		if !ok {
			t.Fatalf("no hover for %s", name)
		}
		return result.Contents.Value
	}
	const boundsOff, overflowOff = "bounds_checks = false\n", "overflow_checks = false\n"
	for _, depth := range []string{"standard", "deep"} {
		t.Run(depth, func(t *testing.T) {
			budget := "lsp_depth = \"" + depth + "\"\n"
			for _, test := range []struct {
				name, settings string
				has, hasNot    []string
			}{
				{"Add", "", []string{"May panic: `yes`", "ArithmeticOverflow"}, []string{"Not shown"}},
				{"Add", overflowOff, []string{"May panic: `not determined`", "overflow panics"}, []string{"ArithmeticOverflow", "May panic: `no`"}},
				{"Add", boundsOff, []string{"May panic: `yes`", "ArithmeticOverflow", "bounds panics"}, nil},
				{"Pick", "", []string{"May panic: `yes`", "BoundsFailure"}, []string{"Not shown"}},
				{"Pick", boundsOff, []string{"May panic: `not determined`", "bounds panics"}, []string{"BoundsFailure", "May panic: `no`"}},
				{"Stop", overflowOff, []string{"May panic: `yes`", "AssertionFailed", "overflow panics"}, []string{"ArithmeticOverflow"}},
				{"Calm", "", []string{"May panic: `no`"}, []string{"Not shown"}},
				{"Calm", boundsOff + overflowOff, []string{"May panic: `not determined`", "bounds and overflow panics"}, []string{"May panic: `no`"}},
			} {
				text := hover(t, test.name, budget+test.settings)
				for _, want := range test.has {
					if !strings.Contains(text, want) {
						t.Errorf("%s with %q lacks %q:\n%s", test.name, test.settings, want, text)
					}
				}
				for _, unwanted := range test.hasNot {
					if strings.Contains(text, unwanted) {
						t.Errorf("%s with %q shows %q:\n%s", test.name, test.settings, unwanted, text)
					}
				}
			}
		})
	}
}

// A setting changes optional warnings only: the compiler's call graph keeps
// every panic source, and an unsaved edit replaces the cached analysis.
//
// Rules:
//   - rules/projects/projects.md — § 23(5)
//   - rules/tooling/lsp.md — §§ 33(4b), 33(5)
func TestAnalysisChecksKeepCompilerFacts(t *testing.T) {
	root := t.TempDir()
	path, manifest := filepath.Join(root, "main.sec"), filepath.Join(root, ".sec", "sec.toml")
	uri := uriFromPath(path)
	enableAnalysisCache()
	defer disableAnalysisCache()
	for _, on := range []bool{true, false, true} {
		settings := "[analysis]\noverflow_checks = false\n"
		if on {
			settings = "[analysis]\noverflow_checks = true\n"
		}
		overlay := sourceOverlay{Sources: map[string]string{path: analysisChecksSource, manifest: settings}}
		_, analyzer, release := cachedLSPAnalysis(uri, analysisChecksSource, parseProgramForLSP(uri, analysisChecksSource), overlay)
		warned := false
		for _, warning := range analyzer.Warnings() {
			warned = warned || warning.ID == diagnostics.OperatorIntegerOverflow
		}
		if warned != on {
			t.Errorf("overflow_checks = %t: warning shown = %t", on, warned)
		}
		graph := analyzer.CallGraph()
		found := false
		for _, node := range graph.Nodes() {
			if node.Name == "Add" {
				found = graph.EffectSummary(node.ID).MayPanic
			}
		}
		release()
		if !found {
			t.Errorf("overflow_checks = %t changed the compiler's panic facts", on)
		}
	}
}

// Rules: rules/projects/projects.md — § 23(5) (both default to true).
func TestAnalysisChecksSettings(t *testing.T) {
	root := t.TempDir()
	path, manifest := filepath.Join(root, "main.sec"), filepath.Join(root, ".sec", "sec.toml")
	for _, test := range []struct {
		text string
		want lspAnalysisChecks
	}{
		{"", lspAnalysisChecks{true, true}},
		{"analysis.bounds_checks = false\n", lspAnalysisChecks{false, true}},
		{"analysis = { overflow_checks = false }\n", lspAnalysisChecks{true, false}},
		{"[analysis]\nbounds_checks = \"no\"\noverflow_checks = 0\n", lspAnalysisChecks{true, true}},
		{"[analysis\n", lspAnalysisChecks{true, true}},
		{"[build]\nbounds_checks = false\n", lspAnalysisChecks{true, true}},
	} {
		if got := analysisChecksForSource(path, sourceOverlay{Sources: map[string]string{manifest: test.text}}); got != test.want {
			t.Errorf("%q = %+v, want %+v", test.text, got, test.want)
		}
	}
	// A bounds error the compiler proves is reported with both settings off.
	source := "module main\n\nfn Bad(values: int32[4]) int32 {\n    return values[5]\n}\n"
	overlay := sourceOverlay{Sources: map[string]string{path: source, manifest: "[analysis]\nbounds_checks = false\noverflow_checks = false\n"}}
	program := parseProgramForLSP(uriFromPath(path), source)
	result := analyzeLSPDocumentResult(uriFromPath(path), program, overlay, sema.AnalysisInteractive)
	if len(result.semanticErrors) == 0 {
		t.Error("a proven bounds error disappeared with the editor setting off")
	}
}

// The editor reports compiler options and output paths once each, on their
// own line, with the ID of the command line.
//
// Rules: rules/projects/projects.md — §§ 22(6)–(12), 26(7)–(10), 48(1)–(3).
func TestBuildOptionDiagnosticsOnManifest(t *testing.T) {
	text := `[build]
backend = "mlir"
debug = "line"
speed = 3

[analysis]
bounds_checks = "no"

[variant.linux-amd64]
os = "linux"
arch = "amd64"
lto = "always"

[target.app]
kind = "executable"
variants = ["linux-amd64"]
output = "../escape"
`
	want := map[int]string{
		1:  diagnostics.ConfigurationBuildOptionReplaced,
		3:  diagnostics.ConfigurationBuildOptionUnknown,
		6:  diagnostics.ConfigurationBuildOptionInvalidValue,
		11: diagnostics.ConfigurationBuildOptionInvalidValue,
		16: diagnostics.ConfigurationOutputPathInvalid,
	}
	root := t.TempDir()
	seen := map[int]int{}
	for _, problem := range projectVersionDiagnostics(uriFromPath(filepath.Join(root, ".sec", "sec.toml")), text) {
		if id, ok := want[problem.Range.Start.Line]; ok && problem.Code == id {
			seen[problem.Range.Start.Line]++
		}
		if problem.Code == "manifest.plan-selection" {
			t.Errorf("option reported again as a plan problem: %+v", problem)
		}
	}
	for line, id := range want {
		if seen[line] != 1 {
			t.Errorf("line %d: %s reported %d times", line+1, id, seen[line])
		}
	}
}
