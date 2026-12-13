package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// The CLI activates the selected plan's external-contracts authorization
// before analysis: with no eligible analysis-contract package, an explicitly
// authorized ID is the mandatory C1008 configuration error, while an empty
// or replaced selection and unselected scopes are not (MD-045 T53-T55).
// Rules: rules/projects/projects.md — § 54(1)-(4).
func TestCLIPlanActivatesSelectedTrust(t *testing.T) {
	linux, _ := parseCompilerTarget("linux-amd64")
	definition, _ := findTargetDefinition(linux)
	run := func(manifest, target string) []string {
		t.Helper()
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, ".sec"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
		old := cliPlanTarget
		cliPlanTarget = target
		defer func() { cliPlanTarget = old }()
		_, problems := resolveCLIPlanProfile([]string{filepath.Join(root, "main.sec")}, linux, definition.Definition)
		return problems
	}
	base := "[project]\nname = \"demo\"\n\n[target.app]\nkind = \"executable\"\nsource = \".\"\n"
	authorized := base + "\n[analysis.trust]\nexternal_contracts = [\"vendor.crypto-bindings\"]\n"
	problems := run(authorized, "")
	if len(problems) != 1 || !strings.Contains(problems[0], diagnostics.ConfigurationAnalysisTrustUnresolved) ||
		!strings.Contains(problems[0], `authorizes "vendor.crypto-bindings", but the selected plan has no eligible analysis-contract package`) {
		t.Fatalf("problems = %q", problems)
	}
	revoked := authorized + "\n[target.app.trust]\nexternal_contracts = []\n"
	if problems := run(revoked, "app"); len(problems) != 0 {
		t.Fatalf("revoked selection reported %q", problems)
	}
	unselected := base + "\n[target.other.trust]\nexternal_contracts = [\"vendor.crypto-bindings\"]\n"
	if problems := run(unselected, "app"); len(problems) != 0 {
		t.Fatalf("unselected Target activated: %q", problems)
	}
}
