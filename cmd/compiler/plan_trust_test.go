package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/compiler/planning"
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
		_, problems := cliScalarPlan(cliPlanRequest([]string{filepath.Join(root, "main.sec")}, linux), definition)
		return problemTexts(problems)
	}
	base := "[project]\nname = \"demo\"\nuuid = '550e8400-e29b-41d4-a716-446655440000'\n\n[target.app]\nkind = \"executable\"\nsource = \".\"\n"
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

// The contract file at the root of the selected binding package makes its
// package eligible. A file that is not valid is an error only for a project
// that authorizes a package, and no file is read without a selected binding.
// Rules: rules/platform/ffi.md — §§ 57.5, 57.6; rules/projects/projects.md — § 54(3)-(4).
func TestCLIPlanFindsSelectedContractPackage(t *testing.T) {
	linux, _ := parseCompilerTarget("linux-amd64")
	const manifest = "[project]\nname = \"demo\"\nuuid = '550e8400-e29b-41d4-a716-446655440000'\n\n[variant.linux]\nos = \"linux\"\narch = \"amd64\"\nabi = \"gnu\"\nc_runtime = \"glibc\"\n"
	// The compiler's own C package fits this Variant too, so the project says which it means.
	const own = manifest + "c_bindings = { id = \"vendor.c\" }\n"
	const trust = "\n[analysis.trust]\nexternal_contracts = [\"vendor.crypto-bindings\"]\n"
	const bindings = "schema_version = 1\n\n[bindings]\nid = \"vendor.c\"\nversion = \"1.0.0\"\nsource_root = \"bindings\"\n\n[modules]\ncommon = []\n\n[environments.linux-glibc]\nos = \"linux\"\narch = \"amd64\"\nabi = \"gnu\"\nc_runtime = \"glibc\"\nmodules = []\n"
	const contracts = "schema_version = 1\n\n[package]\nid = \"vendor.crypto-bindings\"\nversion = \"1.2.0\"\n"
	for _, test := range []struct {
		name, manifest, bindings, contracts string
		want                                []string
	}{
		{"eligible", own + trust, bindings, contracts, nil},
		{"another package", own + trust, bindings, strings.Replace(contracts, "crypto", "other", 1), []string{"C1008"}},
		{"invalid file", own + trust, bindings, contracts + "trust = \"Verified\"\n", []string{"C1005", "C1008"}},
		{"invalid file, nothing authorized", own, bindings, contracts + "trust = \"Verified\"\n", nil},
		{"the compiler's package is selected", manifest + trust, "", contracts, []string{"C1008"}},
		{"the compiler's package is named", manifest + "c_bindings = { id = \"sec.hosted-c\" }\n" + trust, bindings, contracts, []string{"C1008"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			for file, text := range map[string]string{".sec/sec.toml": test.manifest, ".sec/platform/c-bindings.toml": test.bindings, "analysis-contracts.toml": test.contracts} {
				if text == "" {
					continue
				}
				path := filepath.Join(root, filepath.FromSlash(file))
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			definition, _ := findTargetDefinition(linux)
			_, rejected := cliScalarPlan(planning.Request{Manifest: test.manifest, ManifestPath: filepath.Join(root, ".sec", "sec.toml"), Variant: "linux", Platform: linux}, definition)
			problems := problemTexts(rejected)
			matches := len(problems) == len(test.want)
			for index := range test.want {
				matches = matches && strings.Contains(problems[index], test.want[index])
			}
			if !matches {
				t.Errorf("problems = %q, want %q", problems, test.want)
			}
		})
	}
}
