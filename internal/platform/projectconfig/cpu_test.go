package projectconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/platform/target"
)

// A resolution shows the CPU the plan has and the scope that chose it, and an
// ABI or CPU of another platform is a problem of that plan.
// Rules: rules/tooling/cli.md — § 9(2); rules/platform/platform_model.md — §§ 6, 20, 24.
func TestResolutionShowsTheCPU(t *testing.T) {
	const manifest = `[project]
name = "demo"
uuid = "550e8400-e29b-41d4-a716-446655440000"

[version]
major = 1
minor = 0
revision = 0
build = 1
format = "[major].[minor].[revision]"

[variant.desktop]
os = "linux"
arch = "amd64"
abi = "gnu"
cpu = "x86-64-v2"

[target.demo]
kind = "library"
source = "."
variants = ["desktop"]
cpu = "x86-64-v3"
`
	entries, problems := Resolve(manifest)
	if len(problems) != 0 || len(entries) != 2 {
		t.Fatalf("%+v, %+v", entries, problems)
	}
	for _, entry := range entries {
		name, scope := "x86-64-v2", "[variant.desktop].cpu"
		if entry.Target != "" {
			name, scope = "x86-64-v3", "[target.demo].cpu"
		}
		if entry.CPU.Name != name || entry.Selection.CPU.CPUScope != scope {
			t.Errorf("Target %q: CPU %q from %q", entry.Target, entry.CPU.Name, entry.Selection.CPU.CPUScope)
		}
		if !slices.ContainsFunc(entry.Provenance, func(fact target.FactProvenance) bool {
			return fact.Fact == "cpu" && fact.Value == name && fact.Source == scope
		}) {
			t.Errorf("Target %q: provenance %+v", entry.Target, entry.Provenance)
		}
	}
	for _, change := range [][2]string{{`"x86-64-v3"`, `"cortex-m4"`}, {`"gnu"`, `"musl"`}} {
		if _, problems := Resolve(strings.Replace(manifest, change[0], change[1], 1)); len(problems) == 0 || !strings.Contains(problems[0].Message, strings.Trim(change[1], `"`)) || problems[0].Cause != diagnostics.UnsupportedCombination {
			t.Errorf("%s: %+v", change[1], problems)
		}
	}
}

// An approved plan that was saved as JSON is applied, whatever the manifest
// selects.
// Rules: rules/tooling/cli.md — § 9.
func TestSavedPlanAppliesWithEverySelection(t *testing.T) {
	root := fixture(t)
	text := strings.Replace(read(t, root), "[variant.linux-amd64]\n", "[variant.linux-amd64]\nabi = \"gnu\"\ncpu = \"x86-64-v3\"\nfeatures = [\"aes\"]\nallocation = { bounded_memory = \"permissive\" }\n", 1)
	if err := os.WriteFile(filepath.Join(root, File), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	workspace := open(t, root, func(string) bool { return true })
	plan, problems, err := workspace.PlanChange(Operation{Variant: "linux-amd64", Profile: ptr("hosted")})
	if err != nil || plan == nil || len(plan.Resolutions) == 0 {
		t.Fatalf("%+v, %+v, %v", plan, problems, err)
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	var saved Plan
	if err := json.Unmarshal(encoded, &saved); err != nil {
		t.Fatal(err)
	}
	if result, err := workspace.Apply(saved); err != nil || result.Rejected || !result.Changed {
		t.Fatalf("%+v, %v", result, err)
	}
}
