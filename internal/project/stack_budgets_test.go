package project

import (
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const stackBudgetManifest = `[analysis.stack]
measurement = "semantic"
main = 16384
thread = 8192

[profile.release.stack]
main = 8192

[variant.board-m4]
os = "none"

[variant.board-m4.stack]
main = 4096
interrupt = 1024

[variant.board-m7]
os = "none"

[variant.board-m7.stack]
measurement = "semantic"

[target.controller.stack]
main = 3072

[target.controller.variant.board-m4.stack]
main = 2048
`

// The MD-044 producer merges stack budgets per selector in scope order:
// project defaults reach every Variant, a build profile, Variant, Target and
// Target-specific Variant each replace the whole (measurement, bytes) pair
// of the selectors they declare, unmentioned selectors keep their pair and
// provenance, measurement is local to each table with machine as default,
// a measurement-only table adds nothing, zero is a finite budget and a
// hosted project without stack tables gets no budget (MD-044 T01-T12, T23).
//
// Rules:
//   - rules/projects/projects.md — § 6(2A), Amendment stack budgets SB(2)-SB(4)
func TestResolveStackBudgets(t *testing.T) {
	type pair struct {
		level StackMeasurement
		bytes int64
		scope string
	}
	effective := func(text, profile, target, variant string) map[StackSelector]pair {
		t.Helper()
		settings, problems := ResolveStackBudgets(text, profile, target, variant)
		if len(problems) != 0 {
			t.Fatalf("%s/%s/%s: %v", profile, target, variant, problems)
		}
		out := map[StackSelector]pair{}
		for selector, declaration := range settings.Effective {
			out[selector] = pair{declaration.Measurement, declaration.MaximumBytes, declaration.Scope}
		}
		return out
	}
	// T01: no stack table, no invented budget.
	if got := effective("[project]\nname = \"hosted\"\n", "", "", ""); len(got) != 0 {
		t.Fatalf("hosted project without stack tables got %v", got)
	}
	// T02/T09: project-wide semantic limits reach every Variant.
	for _, variant := range []string{"", "board-m7", "other"} {
		got := effective(stackBudgetManifest, "", "", variant)
		if got["main"] != (pair{"semantic", 16384, "analysis.stack"}) || got["thread"] != (pair{"semantic", 8192, "analysis.stack"}) {
			t.Fatalf("variant %q: %v", variant, got)
		}
	}
	// T03/T07/T08/T10/T23: the Variant replaces only main (machine, its own
	// default) and adds interrupt; thread keeps its semantic project pair;
	// another Variant never sees board-m4's interrupt selector.
	got := effective(stackBudgetManifest, "", "", "board-m4")
	if got["main"] != (pair{"machine", 4096, "variant.board-m4.stack"}) || got["interrupt"] != (pair{"machine", 1024, "variant.board-m4.stack"}) || got["thread"] != (pair{"semantic", 8192, "analysis.stack"}) {
		t.Fatalf("board-m4: %v", got)
	}
	if _, leaked := effective(stackBudgetManifest, "", "", "board-m7")["interrupt"]; leaked {
		t.Fatal("unselected Variant selector activated")
	}
	// T04: the build profile replaces the project main pair.
	if got := effective(stackBudgetManifest, "release", "", ""); got["main"] != (pair{"machine", 8192, "profile.release.stack"}) {
		t.Fatalf("release: %v", got)
	}
	// T05/T06: the Target beats the Variant, the Target-specific Variant beats both.
	if got := effective(stackBudgetManifest, "release", "controller", "board-m7"); got["main"] != (pair{"machine", 3072, "target.controller.stack"}) {
		t.Fatalf("controller/board-m7: %v", got)
	}
	got = effective(stackBudgetManifest, "release", "controller", "board-m4")
	if got["main"] != (pair{"machine", 2048, "target.controller.variant.board-m4.stack"}) || got["interrupt"].bytes != 1024 {
		t.Fatalf("controller/board-m4: %v", got)
	}
	// SB-A(4): the selected Variant declarations stay visible for the
	// applicability check even when a more specific scope overrides them.
	settings, _ := ResolveStackBudgets(stackBudgetManifest, "", "controller", "board-m4")
	scopes := []string{}
	for _, declaration := range settings.SelectedVariant {
		scopes = append(scopes, declaration.Scope+"."+string(declaration.Selector))
	}
	if strings.Join(scopes, ",") != "variant.board-m4.stack.main,variant.board-m4.stack.interrupt,target.controller.variant.board-m4.stack.main" {
		t.Fatalf("selected Variant declarations = %v", scopes)
	}
	// T11: a measurement-only table creates no budget; T12: zero is finite.
	if got := effective("[variant.v.stack]\nmeasurement = \"semantic\"\n", "", "", "v"); len(got) != 0 {
		t.Fatalf("measurement-only table: %v", got)
	}
	if got := effective("[analysis.stack]\nmain = 0\n", "", "", ""); got["main"] != (pair{"machine", 0, "analysis.stack"}) {
		t.Fatalf("zero budget: %v", got)
	}
	// T46: a configuration edit is a new resolution, never a stale result.
	edited := strings.Replace(stackBudgetManifest, "main = 2048", "main = 1536", 1)
	if got := effective(edited, "", "controller", "board-m4"); got["main"].bytes != 1536 {
		t.Fatalf("edited budget: %v", got)
	}
}

// Invalid stack configuration is a mandatory registered C diagnostic with
// the offending line, also in unselected Variants, and no budget is produced
// from an invalid configuration; out-of-domain integers and duplicate keys
// are rejected by the TOML parser without truncation (MD-044 T13-T19, T24,
// T47).
//
// Rules:
//   - rules/projects/projects.md — Amendment stack budgets SB(3), SB(5)
//   - rules/tooling/diagnostics.md — §§ 5(14), 9(6A)
func TestStackBudgetConfigurationDiagnostics(t *testing.T) {
	for name, check := range map[string]struct {
		text string
		id   string
		line int
	}{
		"negative":           {"[analysis.stack]\nmain = -1\n", diagnostics.ConfigurationStackInvalidByteCount, 2},
		"float":              {"[analysis.stack]\nmain = 4096.0\n", diagnostics.ConfigurationStackInvalidByteCount, 2},
		"unit string":        {"[analysis.stack]\nmain = \"4 KiB\"\n", diagnostics.ConfigurationStackInvalidByteCount, 2},
		"boolean":            {"[analysis.stack]\nthread = true\n", diagnostics.ConfigurationStackInvalidByteCount, 2},
		"unknown key":        {"[analysis.stack]\nmain = 1\nheap = 2\n", diagnostics.ConfigurationStackUnknownKey, 3},
		"measurement":        {"[analysis.stack]\nmeasurement = \"Machine\"\n", diagnostics.ConfigurationStackInvalidMeasurement, 2},
		"unselected variant": {"[variant.other.stack]\nmain = -5\n", diagnostics.ConfigurationStackInvalidByteCount, 2},
		"not a table":        {"[analysis]\nstack = 4096\n", diagnostics.ConfigurationStackInvalidTable, 2},
	} {
		t.Run(name, func(t *testing.T) {
			problems := ValidateStackBudgetTables(check.text)
			if len(problems) != 1 || problems[0].ID != check.id || problems[0].Line != check.line {
				t.Fatalf("problems = %+v, want %s at line %d", problems, check.id, check.line)
			}
			definition, registered := diagnostics.Lookup(check.id)
			if !registered || definition.Namespace != diagnostics.NamespaceConfiguration || !definition.Mandatory {
				t.Fatalf("%s is not a registered mandatory C diagnostic: %+v", check.id, definition)
			}
			settings, resolved := ResolveStackBudgets(check.text, "", "", "board")
			if len(resolved) == 0 || len(settings.Effective) != 0 {
				t.Fatalf("invalid configuration produced budgets %v", settings.Effective)
			}
		})
	}
	for name, text := range map[string]string{
		"out of domain": "[analysis.stack]\nmain = 99999999999999999999\n",
		"duplicate":     "[analysis.stack]\nmain = 1\nmain = 2\n",
	} {
		if _, err := ParseManifestDocument(text); err == nil {
			t.Errorf("%s accepted by the manifest parser", name)
		}
	}

	manifest := manifestFixture(t) + "\n[variant.linux-amd64.stack]\nmain = -5\n"
	published, problems := ParseManifest(filepath.Join(t.TempDir(), ".sec", "sec.toml"), manifest)
	if published != nil || len(problems) != 1 || problems[0].ID != diagnostics.ConfigurationStackInvalidByteCount || !strings.Contains(problems[0].Error(), "C1002") {
		t.Fatalf("manifest with an invalid stack table = %v, %v", published, problems)
	}
}
