package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAnalyseArenaDemand: `sec analyse arena-demand` presents Sema's
// byte-accurate peak demand per created Arena domain with its derivation and
// fixed backing (verbose) and carries every domain in the JSON report.
// A large upper bound does not establish a capacity violation (MD-152 §5).
// Rules: rules/memory/arena.md — § 114; rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 79-81, 130.
func TestAnalyseArenaDemand(t *testing.T) {
	fixture := "../../testdata/sema/arena_demand_report.sec"
	out, stderr, code := runCLIForDiagnostics(t, "analyse", "arena-demand", "--verbose", fixture)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, stderr)
	}
	for _, want := range []string{"arena demand:", "Fits: Arena domain #", "peak demand upper bound 19 bytes of a 64-byte backing", "Overflows: Arena domain #", "peak demand upper bound 30 bytes of a 16-byte backing; proven capacity exceedance (at least 24 payload bytes)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("verbose report lacks %q:\n%s", want, out)
		}
	}
	out, _, _ = runCLIForDiagnostics(t, "analyse", "arena-demand", "--json", fixture)
	var document struct {
		ArenaDemand []struct {
			Callable, Kind, Bytes, CapacityBytes string
			ProvenPayloadBytes                   string `json:"proven_payload_bytes"`
		} `json:"arena_demand"`
	}
	if err := json.Unmarshal([]byte(out), &document); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(document.ArenaDemand) != 2 || document.ArenaDemand[0].Kind != "constant" || document.ArenaDemand[1].Bytes != "30" || document.ArenaDemand[1].ProvenPayloadBytes != "24" {
		t.Fatalf("JSON arena_demand: %+v", document.ArenaDemand)
	}
}

// TestAnalyseArenaDemandPolicy exercises the shared diagnostic occurrence
// projection, including the default deep analysis and limited-backing warning.
// Rules: rules/memory/arena.md §114A(6)-(8).
func TestAnalyseArenaDemandPolicy(t *testing.T) {
	fixture := "../../testdata/sema/arena_demand_policy.sec"
	out, stderr, code := runCLIForDiagnostics(t, "analyse", "arena-demand", "--json", fixture)
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	var document analysisReportDocument
	if err := json.Unmarshal([]byte(out), &document); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, diagnostic := range document.Diagnostics {
		if diagnostic.ID != nil {
			seen[*diagnostic.ID] = string(diagnostic.Severity)
		}
	}
	if len(seen) != 2 || seen["A2014"] != "information" || seen["A2015"] != "warning" {
		t.Fatalf("occurrences = %v", seen)
	}
}

// TestStrictArenaDemandCLI establishes that the manifest policy reaches
// source diagnostics before the backend or capacity verifier is invoked.
// Rules: rules/platform/target_profiles.md §41B; rules/memory/arena.md §114A.
func TestStrictArenaDemandCLI(t *testing.T) {
	root := writeCBindingProject(t, `[version]
major = 0
minor = 1
revision = 0
build = 0
format = "[major].[minor].[revision].[build]"
`+glibcVariant+"\n[variant.linux-amd64.allocation]\nbounded_memory = \"strict\"\n")
	source := filepath.Join(root, "app", "app.sec")
	data, err := os.ReadFile("../../testdata/sema/arena_demand_report.sec")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, data, 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLIForDiagnostics(t, "check", "--target", "linux-amd64", source)
	for _, want := range []string{"S1307", "proven capacity exceedance", "variant.linux-amd64.allocation", "24 bytes", "16-byte backing"} {
		if code == 0 || !strings.Contains(stderr, want) {
			t.Fatalf("exit %d, missing %q in %s", code, want, stderr)
		}
	}
}

// TestAnalyseExactLoopArenaDemand retains exact repeated payload witnesses in
// JSON without confusing alignment upper bounds or duplicating loop sites.
// Rules: rules/memory/arena.md — §§84,114A(3),(8).
func TestAnalyseExactLoopArenaDemand(t *testing.T) {
	out, stderr, code := runCLIForDiagnostics(t, "analyse", "arena-demand", "--json", "../../testdata/sema/arena_capacity_loops.sec")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	var document struct {
		ArenaDemand []analysisArenaDemand `json:"arena_demand"`
	}
	if err := json.Unmarshal([]byte(out), &document); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"Repeated": "24", "Inclusive": "24", "Nested": "1000000000000000000", "ResetBridge": "24", "BeforeLoop": "24", "AfterLoop": "24"}
	if len(document.ArenaDemand) != 16 {
		t.Fatal(document.ArenaDemand)
	}
	for _, summary := range document.ArenaDemand {
		if summary.ProvenPayloadBytes != want[summary.Callable] {
			t.Fatalf("%s: wrong payload proof %q", summary.Callable, summary.ProvenPayloadBytes)
		}
		delete(want, summary.Callable)
	}
	if len(want) != 0 {
		t.Fatal("missing proofs", want)
	}
}

// TestAnalyseClosedHelperArenaDemand exposes the canonical helper payload
// proof without charging callee Reset-separated windows together.
// Rules: rules/memory/arena.md — §§84–87,114A(3),(8).
func TestAnalyseClosedHelperArenaDemand(t *testing.T) {
	out, stderr, code := runCLIForDiagnostics(t, "analyse", "arena-demand", "--json", "../../testdata/sema/arena_capacity_callees.sec")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, stderr)
	}
	var document struct {
		ArenaDemand []analysisArenaDemand `json:"arena_demand"`
	}
	if err := json.Unmarshal([]byte(out), &document); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"Calls": true, "ExplicitBorrow": true, "LoopCalls": true, "BridgeCalls": true, "StaticCalls": true}
	if len(document.ArenaDemand) != 13 {
		t.Fatal(document.ArenaDemand)
	}
	for _, summary := range document.ArenaDemand {
		if want[summary.Callable] {
			if summary.ProvenPayloadBytes != "24" {
				t.Fatalf("lost helper proof: %+v", summary)
			}
			delete(want, summary.Callable)
		} else if summary.ProvenPayloadBytes != "" {
			t.Fatalf("invented proof: %+v", summary)
		}
	}
	if len(want) != 0 {
		t.Fatal("missing helpers", want)
	}
}
