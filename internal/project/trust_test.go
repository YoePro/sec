package project

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const trustManifest = `[analysis.trust]
external_contracts = ["vendor.crypto-bindings"]

[profile.release.trust]
external_contracts = ["vendor.crypto-bindings", "vendor.release-runtime"]

[variant.board-m4]
os = "none"

[variant.board-m4.trust]
external_contracts = ["vendor.hardware-bindings"]

[target.controller.trust]
external_contracts = ["vendor.hardware-bindings", "vendor.controller"]

[target.controller.variant.board-m4.trust]
external_contracts = []

[target.tool.trust]
`

var trustPackages = []TrustPackage{
	{ID: "vendor.crypto-bindings", Version: "1.2.0", Fingerprint: "f1", Origin: "dependency"},
	{ID: "vendor.release-runtime", Version: "2.0.0", Fingerprint: "f2", Origin: "dependency"},
	{ID: "vendor.hardware-bindings", Version: "0.4.0", Fingerprint: "f3", Origin: "platform"},
	{ID: "vendor.controller", Version: "1.0.0", Fingerprint: "f4", Origin: "dependency"},
	{ID: "vendor.imported-only", Version: "1.0.0", Fingerprint: "f5", Origin: "import"},
	{ID: "vendor.transitive", Version: "1.0.0", Fingerprint: "f6", Origin: "dependency of vendor.crypto-bindings"},
}

// The most specific present list replaces the inherited one completely, an
// explicit empty list revokes, an omitted field inherits, and only listed
// providers are authorized: an imported or transitively depended-on package
// never is (MD-045 T51-T54).
//
// Rules:
//   - rules/projects/projects.md — § 54(1)-(4)
func TestResolveTrustPrecedence(t *testing.T) {
	cases := []struct {
		name, profile, target, variant string
		want                           []string
		scope                          string
	}{
		{"project default", "", "", "", []string{"vendor.crypto-bindings"}, "analysis.trust"},
		{"build profile replaces", "release", "", "", []string{"vendor.crypto-bindings", "vendor.release-runtime"}, "profile.release.trust"},
		{"variant replaces profile", "release", "", "board-m4", []string{"vendor.hardware-bindings"}, "variant.board-m4.trust"},
		{"target replaces variant", "release", "controller", "", []string{"vendor.controller", "vendor.hardware-bindings"}, "target.controller.trust"},
		{"T54 empty list revokes", "release", "controller", "board-m4", nil, "target.controller.variant.board-m4.trust"},
		{"T54 omitted field inherits", "", "tool", "", []string{"vendor.crypto-bindings"}, "analysis.trust"},
		{"unselected scopes stay inactive", "debug", "other", "board-m7", []string{"vendor.crypto-bindings"}, "analysis.trust"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			authorization, problems := ResolveTrust(trustManifest, tc.profile, tc.target, tc.variant, trustPackages)
			if len(problems) != 0 {
				t.Fatal(problems)
			}
			if !reflect.DeepEqual(authorization.ExternalContracts, tc.want) || authorization.Scope != tc.scope || authorization.Line == 0 {
				t.Fatalf("authorization = %+v, want %v from %s", authorization, tc.want, tc.scope)
			}
			for _, id := range tc.want {
				if !authorization.Authorizes(id) || authorization.Packages[id].ID != id {
					t.Fatalf("%s not authorized and resolved: %+v", id, authorization)
				}
			}
			// T51/T52: an imported package and a dependency of an
			// authorized package gain no authority.
			for _, id := range []string{"vendor.imported-only", "vendor.transitive"} {
				if authorization.Authorizes(id) {
					t.Fatalf("%s authorized without being listed", id)
				}
			}
		})
	}
	// T53: after replacement, the inherited provider is no longer authorized.
	variant, _ := ResolveTrust(trustManifest, "release", "", "board-m4", trustPackages)
	if variant.Authorizes("vendor.crypto-bindings") || variant.Authorizes("vendor.release-runtime") {
		t.Fatalf("replaced list still authorizes inherited providers: %+v", variant)
	}
	// The default authorized set is empty.
	none, problems := ResolveTrust("[project]\nname = \"demo\"\n", "", "", "", trustPackages)
	if len(problems) != 0 || len(none.ExternalContracts) != 0 || none.Scope != "" || none.Authorizes("vendor.crypto-bindings") {
		t.Fatalf("default authorization = %+v, %v", none, problems)
	}
}

// Invalid tables, entries and duplicates are mandatory C1007 configuration
// diagnostics in every scope, selected or not; an unresolved or ambiguous
// selected authorization is C1008/C1009, and any error authorizes nothing
// (MD-045 T55).
//
// Rules:
//   - rules/projects/projects.md — § 54(2)-(4)
//   - rules/tooling/diagnostics.md — §§ 5(14), 9(6A)
func TestTrustConfigurationDiagnostics(t *testing.T) {
	invalid := `[analysis.trust]
external_contracts = ["vendor.ok", "vendor.ok", "", "  ", "../contracts", "https://example.com/pkg", "vendor.*", "vendor.lib@1.2", "vendor.lib>=1.0", "analysis-contracts.toml", "vendor..lib", "vendor lib", 7]
authorize_all = true

[profile.never-selected.trust]
external_contracts = "vendor.ok"

[target.x]
trust = 1
`
	_, problems := ResolveTrust(invalid, "", "", "", trustPackages)
	want := []string{
		`lists "vendor.ok" more than once`,
		`[2] = "" is empty`,
		`[3] = "  " is empty`,
		`"../contracts" is a path`,
		`"https://example.com/pkg" is a URL`,
		`"vendor.*" is a wildcard pattern`,
		`"vendor.lib@1.2" names a version`,
		`"vendor.lib>=1.0" names a version`,
		`"analysis-contracts.toml" is a filename`,
		`"vendor..lib" has an empty dot-separated segment`,
		`"vendor lib" contains ' '`,
		"[12] = 7 is not a package ID string",
		`[analysis.trust] has unknown key "authorize_all"`,
		`[profile.never-selected.trust].external_contracts = "vendor.ok" is not an array`,
		"[target.x.trust] must be a TOML table",
	}
	messages := make([]string, 0, len(problems))
	for _, problem := range problems {
		if problem.ID != diagnostics.ConfigurationAnalysisTrustInvalid || problem.Line == 0 {
			t.Fatalf("diagnostic %+v is not C1007 with a line", problem)
		}
		messages = append(messages, problem.Message)
	}
	joined := strings.Join(messages, "\n")
	for _, fragment := range want {
		if !strings.Contains(joined, fragment) {
			t.Errorf("missing %q in\n%s", fragment, joined)
		}
	}
	if len(problems) != len(want) {
		t.Errorf("got %d diagnostics, want %d:\n%s", len(problems), len(want), joined)
	}
	if definition, ok := diagnostics.Lookup(diagnostics.ConfigurationAnalysisTrustInvalid); !ok || !definition.Mandatory {
		t.Fatalf("C1007 is not a registered mandatory diagnostic: %+v", definition)
	}

	unresolved := "[analysis.trust]\nexternal_contracts = [\"vendor.missing\"]\n\n[target.controller.trust]\nexternal_contracts = [\"vendor.twice\"]\n"
	authorization, problems := ResolveTrust(unresolved, "", "", "", trustPackages)
	if len(problems) != 1 || problems[0].ID != diagnostics.ConfigurationAnalysisTrustUnresolved || problems[0].Line != 2 ||
		!strings.Contains(problems[0].Message, `authorizes "vendor.missing", but the selected plan has no eligible`) || len(authorization.ExternalContracts) != 0 {
		t.Fatalf("unresolved = %+v, %+v", authorization, problems)
	}
	twice := append(append([]TrustPackage(nil), trustPackages...),
		TrustPackage{ID: "vendor.twice", Version: "1.0.0", Origin: "dependency"}, TrustPackage{ID: "vendor.twice", Version: "1.1.0", Origin: "platform"})
	authorization, problems = ResolveTrust(unresolved, "", "controller", "", twice)
	if len(problems) != 1 || problems[0].ID != diagnostics.ConfigurationAnalysisTrustAmbiguous || problems[0].Line != 5 ||
		!strings.Contains(problems[0].Message, "vendor.twice@1.0.0 (dependency), vendor.twice@1.1.0 (platform)") || authorization.Authorizes("vendor.twice") {
		t.Fatalf("ambiguous = %+v, %+v", authorization, problems)
	}
	// An unselected unresolved authorization activates nothing (§ 54(3)).
	if _, problems := ResolveTrust(unresolved, "", "tool", "", nil); len(problems) != 1 || problems[0].ID != diagnostics.ConfigurationAnalysisTrustUnresolved {
		t.Fatalf("only the selected analysis list resolves: %+v", problems)
	}
	if _, problems := ResolveTrust("[target.controller.trust]\nexternal_contracts = [\"vendor.missing\"]\n", "", "tool", "", nil); len(problems) != 0 {
		t.Fatalf("unselected Target list was resolved: %+v", problems)
	}
}

// A manifest with any invalid trust table is not published (§ 54(3)).
func TestParseManifestRejectsInvalidTrustTable(t *testing.T) {
	manifest := manifestFixture(t) + "\n[analysis.trust]\nexternal_contracts = [\"vendor/path\"]\n"
	published, problems := ParseManifest(filepath.Join(t.TempDir(), ".sec", "sec.toml"), manifest)
	if published != nil || len(problems) != 1 || problems[0].ID != diagnostics.ConfigurationAnalysisTrustInvalid || !strings.Contains(problems[0].Message, `"vendor/path" is a path`) {
		t.Fatalf("published = %v, problems = %+v", published, problems)
	}
	valid := manifestFixture(t) + "\n[analysis.trust]\nexternal_contracts = [\"vendor.crypto-bindings\"]\n"
	if published, problems := ParseManifest(filepath.Join(t.TempDir(), ".sec", "sec.toml"), valid); published == nil || len(problems) != 0 {
		t.Fatalf("valid trust table rejected: %+v", problems)
	}
}
