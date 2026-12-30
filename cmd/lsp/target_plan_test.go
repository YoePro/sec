package main

import (
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"strings"
	"testing"
)

func TestLSPAnalyzerUsesProjectScalarPlan(t *testing.T) {
	dir := t.TempDir()
	manifestDir := filepath.Join(dir, ".sec")
	if err := os.MkdirAll(manifestDir, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := `[project]
name = "target-plan"

[variant.embedded]
os = "linux"
arch = "armv7"

[target.app]
kind = "command"
source = "cmd/app"
variants = [
    "embedded",
]
`
	if err := os.WriteFile(filepath.Join(manifestDir, "sec.toml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(dir, "cmd", "app", "main.sec")
	if err := os.MkdirAll(filepath.Dir(sourcePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sourcePath, []byte("module main\n"), 0644); err != nil {
		t.Fatal(err)
	}

	analyzer := newLSPAnalyzer(uriFromPath(sourcePath))
	if got := analyzer.Types()["int"].BitWidth; got != 32 {
		t.Fatalf("LSP int width = %d, want project-selected 32", got)
	}
	if got := analyzer.Types()["uint"].BitWidth; got != 32 {
		t.Fatalf("LSP uint width = %d, want project-selected 32", got)
	}
	if got := analyzer.Types()["float"].FloatBits; got != 32 {
		t.Fatalf("LSP float width = %d, want project-selected 32", got)
	}
	reported := analyze(uriFromPath(sourcePath), "module main\n\nfn Value() void {\n    let value: int := 3000000000\n    discard value\n}\n")
	assertDiagnosticMessage(t, reported, "overflows int")
}

func TestLSPScalarPlanRejectsAmbiguousProjectVariants(t *testing.T) {
	dir := t.TempDir()
	manifestDir := filepath.Join(dir, ".sec")
	if err := os.MkdirAll(manifestDir, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := `[variant.linux32]
os = "linux"
arch = "armv7"

[variant.linux64]
os = "linux"
arch = "amd64"

[target.app]
source = "."
variants = ["linux32", "linux64"]
`
	if err := os.WriteFile(filepath.Join(manifestDir, "sec.toml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	sourcePath := filepath.Join(dir, "main.sec")
	if _, err := lspScalarPlan(sourcePath); err == nil {
		t.Fatal("lspScalarPlan accepted a project with two distinct active scalar plans")
	}
	if got := newLSPAnalyzer(uriFromPath(sourcePath)).Types()["int"].BitWidth; got != 0 {
		t.Fatalf("ambiguous target unexpectedly selected %d-bit int", got)
	}
}

// TestLSPStrictArenaDemand uses strict and permissive project policies at editing depth
// and preserves proven excess, including repeated loop sites, with source spans.
// Rules: rules/platform/target_profiles.md §41B; rules/memory/arena.md §114A.
func TestLSPStrictArenaDemand(t *testing.T) {
	root := t.TempDir()
	manifest := `[project]
name = "arena-check"

[variant.linux]
os = "linux"
arch = "amd64"

[variant.linux.allocation]
bounded_memory = "strict"

[target.app]
kind = "command"
source = "cmd/app"
variants = ["linux"]
`
	data, err := os.ReadFile("../../testdata/sema/arena_demand_report.sec")
	if err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{".sec/sec.toml": manifest, "cmd/app/main.sec": string(data)} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(root, "cmd", "app", "main.sec")
	for _, fixture := range []struct {
		name, path string
		sites      int
	}{
		{"sequential", "../../testdata/sema/arena_demand_report.sec", 2},
		{"loop", "../../testdata/sema/arena_capacity_loops.sec", 1},
		{"helper", "../../testdata/sema/arena_capacity_callees.sec", 1},
	} {
		data, err := os.ReadFile(fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
		for _, policy := range []string{"strict", "permissive"} {
			t.Run(fixture.name+"/"+policy, func(t *testing.T) {
				selected := strings.Replace(manifest, `bounded_memory = "strict"`, `bounded_memory = "`+policy+`"`, 1)
				if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(selected), 0644); err != nil {
					t.Fatal(err)
				}
				wantID, wantSeverity := diagnostics.ArenaCapacityExceeded, 1
				if policy == "permissive" {
					wantID, wantSeverity = diagnostics.ArenaCapacityExceededAdvisory, 2
				}
				for _, reported := range analyze(uriFromPath(path), string(data)) {
					if reported.Code != wantID || (fixture.name == "loop" && !strings.Contains(reported.Message, "in Repeated ")) || (fixture.name == "helper" && !strings.Contains(reported.Message, "in Calls ")) {
						continue
					}
					if reported.Severity != wantSeverity || reported.Data == nil || reported.Data.ProofState != diagnostics.ProofInvalid ||
						len(reported.RelatedInformation) != fixture.sites || !strings.Contains(reported.Message, "24 bytes") || !strings.Contains(reported.Message, "help:") {
						t.Fatalf("unexpected proof diagnostic: %+v", reported)
					}
					for _, site := range reported.RelatedInformation {
						if site.Location.URI != uriFromPath(path) || site.Location.Range.End.Character <= site.Location.Range.Start.Character {
							t.Fatal("lost allocation-site span", site)
						}
					}
					return
				}
				t.Fatal("project plan did not report the proven Arena capacity violation")
			})
		}
	}
}

// The editor reports forbidden ownership bookkeeping with the ID, the paths
// and the policy of the command line, and nothing under the default policy.
//
// Rules: rules/memory/destruction.md — § 11.2(4)–(6); rules/platform/target_profiles.md — § 41C.
func TestLSPForbiddenOwnershipBookkeeping(t *testing.T) {
	const source = "module main\n\ntype Buf struct { id: int }\nimpl Buf { free { } }\n\nfn Run(c: bool) void {\n    let a := Buf { id: 1 }\n    if c { discard a }\n}\n"
	for policy, want := range map[string]int{"forbidden": 1, "allowed": 0} {
		dir := t.TempDir()
		manifest := "[project]\nname = \"plan\"\n[build]\nownership_bookkeeping = \"" + policy + "\"\n[variant.v]\nos = \"linux\"\narch = \"amd64\"\n[target.app]\nkind = \"command\"\nsource = \"cmd/app\"\nvariants = [\"v\"]\n"
		path := filepath.Join(dir, "cmd", "app", "main.sec")
		for name, text := range map[string]string{filepath.Join(dir, ".sec", "sec.toml"): manifest, path: source} {
			if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, []byte(text), 0644); err != nil {
				t.Fatal(err)
			}
		}
		found := 0
		for _, problem := range analyze(uriFromPath(path), source) {
			if problem.Code != diagnostics.ForbiddenOwnershipBookkeeping {
				continue
			}
			found++
			if len(problem.RelatedInformation) == 0 || !strings.Contains(problem.Message, "from build forbids") {
				t.Errorf("incomplete diagnostic: %+v", problem)
			}
		}
		if found != want {
			t.Errorf("%s: %d diagnostics, want %d", policy, found, want)
		}
	}
}
