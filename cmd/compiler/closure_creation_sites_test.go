package main

import (
	"strings"
	"testing"
)

// Repeated creation is finite analysis insight, never a runtime-instance count
// or a promise of shared captured state. Default output remains silent.
// Rules: rules/analysis/closure_analysis.md §§22,41,79; rules/tooling/cli.md §5.2.
func TestClosureCreationSitesCLI(t *testing.T) {
	const fixture = "../../testdata/sema/closure_creation_sites.sec"
	stdout, stderr, code := runCLIForDiagnostics(t, "analyse", "closures", fixture)
	if code != 0 || stdout != "" || stderr != "" {
		t.Fatal(code, stdout, stderr)
	}
	stdout, stderr, code = runCLIForDiagnostics(t, "analyse", "closures", "--verbose", fixture)
	if code != 0 || stderr != "" {
		t.Fatal(code, stdout, stderr)
	}
	if strings.Count(stdout, "creation at ") != 7 || strings.Count(stdout, "environment identity: abstract creation site; potentially many runtime instances with distinct captured values") != 6 {
		t.Fatal("finite source abstractions not distinguished from runtime instances", stdout)
	}
	again, _, code := runCLIForDiagnostics(t, "analyse", "closures", "--verbose", fixture)
	if code != 0 || stdout != again {
		t.Fatal("creation abstraction depends on repeated analysis", again)
	}
}
