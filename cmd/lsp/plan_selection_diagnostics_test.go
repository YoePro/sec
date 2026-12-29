package main

import (
	platformtarget "sec/internal/platform/target"
	"strings"
	"testing"
)

// MD-139: the editor reports the profile/allocation selection errors the CLI
// rejects before analysis, on the owning table header; a valid manifest
// reports none.
func TestPlanSelectionDiagnosticsOnManifest(t *testing.T) {
	manifest := `[project]
name = "demo"

[variant.linux-amd64]
os = "linux"
arch = "amd64"
profile = "baremetal"

[variant.linux-arm64]
os = "linux"
arch = "arm64"

[variant.linux-arm64.allocation]
mode = "sometimes"

[variant.windows-amd64]
os = "windows"
arch = "amd64"
profile = "hosted"
`
	var got []diagnostic
	for _, d := range planSelectionDiagnostics("", manifest) {
		if d.Code == "manifest.plan-selection" {
			got = append(got, d)
		}
	}
	if len(got) != 2 {
		t.Fatalf("diagnostics = %+v", got)
	}
	lines := map[int]string{}
	for _, d := range got {
		lines[d.Range.Start.Line] = d.Message
	}
	if !strings.Contains(lines[3], "reclassify") || !strings.Contains(lines[12], "sometimes") {
		t.Fatalf("diagnostics by line = %v", lines)
	}
	if extra := planSelectionDiagnostics("", "[project]\nname = \"demo\"\n\n[variant.linux-amd64]\nos = \"linux\"\narch = \"amd64\"\nprofile = \"hosted\"\n"); len(extra) != 0 {
		t.Fatalf("valid manifest: %+v", extra)
	}
}

// The editor reports the same MD-045 activation as the CLI on the
// authorizing list: every selectable plan resolves its effective
// external-contracts list, an empty list revokes, and each problem is
// reported once (projects.md § 54(3)).
func TestPlanTrustDiagnostics(t *testing.T) {
	manifest := "[project]\nname = \"demo\"\n\n[analysis.trust]\nexternal_contracts = [\"vendor.crypto-bindings\"]\n\n[target.app]\nkind = \"executable\"\n\n[target.app.trust]\nexternal_contracts = []\n"
	var trust []diagnostic
	for _, d := range planSelectionDiagnostics("", manifest) {
		if d.Code == "C1008" {
			trust = append(trust, d)
		}
	}
	if len(trust) != 1 || trust[0].Range.Start.Line != 4 || !strings.Contains(trust[0].Message, `[analysis.trust].external_contracts authorizes "vendor.crypto-bindings"`) {
		t.Fatalf("trust diagnostics = %+v", trust)
	}
	if extra := planSelectionDiagnostics("", "[project]\nname = \"demo\"\n\n[analysis.trust]\nexternal_contracts = []\n"); len(extra) != 0 {
		t.Fatalf("empty authorization reported %+v", extra)
	}
}

// MD-152 §2(4): editor plans use the same frozen policy and manifest scope.
func TestBoundedMemoryLSP(t *testing.T) {
	definition, ok := platformtarget.Find(platformtarget.Target{OS: "linux", Arch: "amd64"})
	if !ok {
		t.Fatal("missing test target")
	}
	manifest := "[variant.v]\nos = \"linux\"\narch = \"amd64\"\n[variant.v.allocation]\nbounded_memory = \"strict\"\n"
	plan, err := lspProfileScalarPlan(definition, manifest, "", "v")
	if err != nil || plan.BoundedMemory.Policy != "strict" || plan.BoundedMemory.Provenance != "variant.v.allocation" {
		t.Fatalf("plan = %+v, %v", plan.BoundedMemory, err)
	}
	base, err := definition.ScalarPlan()
	if err != nil || base.Fingerprints().Plan == plan.Fingerprints().Plan {
		t.Fatalf("missing plan identity change: %v", err)
	}
	if got := planSelectionDiagnostics("", manifest); len(got) != 0 {
		t.Fatal(got)
	}
	got := planSelectionDiagnostics("", strings.Replace(manifest, "\"strict\"", "\"invalid\"", 1))
	if len(got) != 1 || got[0].Range.Start.Line != 3 || !strings.Contains(got[0].Message, "bounded_memory") {
		t.Fatalf("diagnostics = %+v", got)
	}
}
