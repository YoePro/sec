package planning

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/layout"
	platformtarget "sec/internal/platform/target"
	"sec/internal/sema"
)

// The external contracts that a plan trusts are part of its identity before
// any proof is published. Changing the trust or the package changes the plan
// and its execution facts, and nothing that cannot depend on a contract.
// Rules: rules/platform/platform_model.md — § 23; rules/platform/ffi.md — § 57.6;
// rules/projects/projects.md — § 54 (MD-045 T62).
func TestContractTrustIsPartOfThePlan(t *testing.T) {
	const project = "[project]\nname = \"demo\"\n\n[variant.linux]\nos = \"linux\"\narch = \"amd64\"\nabi = \"gnu\"\nc_runtime = \"glibc\"\nc_bindings = { id = \"vendor.c\" }\n"
	const trust = "trust]\nexternal_contracts = [\"vendor.crypto\"]\n"
	const bindings = "schema_version = 1\n\n[bindings]\nid = \"vendor.c\"\nversion = \"1.0.0\"\nsource_root = \"bindings\"\n\n[modules]\ncommon = []\n\n[environments.linux-glibc]\nos = \"linux\"\narch = \"amd64\"\nabi = \"gnu\"\nc_runtime = \"glibc\"\nmodules = []\n"
	const contracts = "schema_version = 1\n\n[package]\nid = \"vendor.crypto\"\nversion = \"1.2.0\"\n"
	platform := platformtarget.Target{OS: "linux", Arch: "amd64"}
	definition, _ := platformtarget.Find(platform)
	plan := func(manifest, contracts, profile string) layout.PlanFingerprints {
		t.Helper()
		root := t.TempDir()
		for file, text := range map[string]string{".sec/sec.toml": manifest, ".sec/platform/c-bindings.toml": bindings, "analysis-contracts.toml": contracts} {
			path := filepath.Join(root, filepath.FromSlash(file))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		request := Request{Platform: platform, Sources: []string{filepath.Join(root, "main.sec")}, Manifest: manifest,
			ManifestPath: filepath.Join(root, ".sec", "sec.toml"), Variant: "linux", BuildProfile: profile}
		resolved, problems := request.ScalarPlan(definition)
		if len(problems) != 0 {
			t.Fatal(problems)
		}
		analyzer := sema.NewAnalyzerWithScalarPlan(resolved)
		request.Configure(analyzer, nil)
		return analyzer.PlanFingerprints()
	}
	none := plan(project, contracts, "")
	trusted := plan(project+"\n[analysis."+trust, contracts, "")
	if none.Contracts != "" || trusted.Contracts == "" {
		t.Fatalf("contracts %q without trust and %q with it", none.Contracts, trusted.Contracts)
	}
	same := func(name string, got, want layout.PlanFingerprints) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	differs := func(name string, got, from layout.PlanFingerprints) {
		t.Helper()
		if got.Plan == from.Plan || got.Execution == from.Execution {
			t.Errorf("%s reuses the plan", name)
		}
		got.Plan, got.Execution, got.Contracts = from.Plan, from.Execution, from.Contracts
		same(name+", other domains", got, from)
	}
	differs("trust", trusted, none)
	differs("package version", plan(project+"\n[analysis."+trust, strings.Replace(contracts, "1.2.0", "1.2.1", 1), ""), trusted)
	same("another scope", plan(project+"\n[variant.linux."+trust, contracts, ""), trusted)
	same("revoked", plan(project+"\n[analysis."+trust+"\n[variant.linux.trust]\nexternal_contracts = []\n", contracts, ""), none)
	same("unused package", plan(project, strings.Replace(contracts, "1.2.0", "1.2.1", 1), ""), none)
	byProfile := project + "\n[profile.careful." + trust
	same("another profile", plan(byProfile, contracts, ""), none)
	same("the manifest's profile", plan("[build]\nprofile = \"careful\"\n\n"+byProfile, contracts, ""), trusted)
	same("the invocation's profile", plan(byProfile, contracts, "careful"), trusted)
}
