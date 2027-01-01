package project

import (
	"slices"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/platform/target"
)

const optionManifest = `[build]
profile = "debug"
diagnostics = "strict"
ownership_bookkeeping = "forbidden"

[profile.debug]
optimization = "none"
debug = "full"

[profile.release]
optimization = "speed"
strip = true
lto = "thin"

[variant.linux]
debug_placement = "separate"
optimization = "size"

[target.app]
lto = "full"

[target.app.diagnostics.rules]
"A2004" = "off"

[target.app.variant.linux]
lto = "none"
ownership_bookkeeping = "allowed"
`

// projects.md §§ 22(6), 25(2): every option resolves through the ordinary
// scope order, keeps its source and has the documented default.
func TestResolveBuildOptions(t *testing.T) {
	defaults, problems := ResolveBuildOptions("", "", "", "")
	if len(problems) != 0 || defaults.Optimization != "none" || defaults.Debug != "none" || defaults.DebugPlacement != "embedded" || defaults.Strip ||
		defaults.LTO != "none" || defaults.Diagnostics != "" || defaults.OwnershipBookkeeping != (layout.OwnershipBookkeepingFacts{}) || len(defaults.Source) != 0 {
		t.Fatalf("defaults = %+v, %v", defaults, problems)
	}
	for _, test := range []struct {
		name, target, variant, profile string
		check                          func(BuildOptions) bool
	}{
		{"build profile", "", "", "", func(o BuildOptions) bool {
			return o.Optimization == "none" && o.Debug == "full" && o.Source[OptionDebug] == "profile.debug" && o.Diagnostics == "strict" && o.Source[OptionDiagnostics] == "build"
		}},
		{"invocation profile", "", "", "release", func(o BuildOptions) bool {
			return o.Optimization == "speed" && o.Debug == "none" && o.Strip && o.LTO == "thin" && o.Source[OptionStrip] == "profile.release"
		}},
		{"variant over profile", "", "linux", "release", func(o BuildOptions) bool {
			return o.Optimization == "size" && o.Source[OptionOptimization] == "variant.linux" && o.DebugPlacement == "separate"
		}},
		{"target over variant", "app", "", "release", func(o BuildOptions) bool { return o.LTO == "full" && o.Diagnostics == "strict" }},
		{"target variant last", "app", "linux", "release", func(o BuildOptions) bool {
			return o.LTO == "none" && o.OwnershipBookkeeping == layout.OwnershipBookkeepingFacts{Policy: "allowed", Provenance: "target.app.variant.linux"}
		}},
		{"undeclared profile", "", "", "other", func(o BuildOptions) bool { return o.Debug == "none" && o.OwnershipBookkeeping.Policy == "forbidden" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			options, problems := ResolveBuildOptions(optionManifest, test.target, test.variant, test.profile)
			if len(problems) != 0 || !test.check(options) {
				t.Fatalf("options = %+v, %v", options, problems)
			}
		})
	}
}

// projects.md §§ 22(7), 22(12), 23(5): unknown keys, wrong types, values
// outside the catalog, misplaced and replaced keys are located errors.
func TestValidateBuildOptions(t *testing.T) {
	const (
		unknown  = diagnostics.ConfigurationBuildOptionUnknown
		invalid  = diagnostics.ConfigurationBuildOptionInvalidValue
		replaced = diagnostics.ConfigurationBuildOptionReplaced
	)
	if problems := ValidateBuildOptions(optionManifest); len(problems) != 0 {
		t.Fatal(problems)
	}
	for _, test := range []struct{ text, id, want string }{
		{"[build]\noptimisation = \"speed\"", unknown, "[build].optimisation is not a compiler option"},
		{"[profile.x]\nprofile = \"y\"", unknown, "[build].profile selects one"},
		{"[build]\noptimization = \"O2\"", invalid, `"none", "speed" or "size"`},
		{"[profile.x]\ndebug = \"None\"", invalid, `"none", "line" or "full"`},
		{"[profile.x]\ndebug_placement = \"split\"", invalid, `"embedded" or "separate"`},
		{"[build]\nstrip = \"true\"", invalid, "true or false"},
		{"[variant.x]\nlto = true", invalid, `"none", "thin" or "full"`},
		{"[target.x]\nownership_bookkeeping = \"no\"", invalid, `"allowed" or "forbidden"`},
		{"[target.x.variant.y]\ndiagnostics = \"loud\"", invalid, `"strict"`},
		{"[build]\ndiagnostics = { rules = {} }", invalid, `"strict"`},
		{"[build]\nbackend = \"mlir\"", replaced, "one compilation track"},
		{"[build]\nwarnings = \"default\"", replaced, "write diagnostics"},
		{"[profile.x]\nbounds_checks = true", replaced, "[analysis]"},
		{"[target.x]\noverflow_checks = false", replaced, "[analysis]"},
		{"[analysis]\nbounds_checks = \"yes\"", invalid, "[analysis].bounds_checks"},
		{"[analysis]\noverflow_checks = 1", invalid, "[analysis].overflow_checks"},
	} {
		problems := ValidateBuildOptions(test.text)
		if len(problems) != 1 || problems[0].ID != test.id || problems[0].Line != 2 || !strings.Contains(problems[0].Message, test.want) {
			t.Errorf("%q: got %+v, want %s %q", test.text, problems, test.id, test.want)
		}
	}
	valid := "[analysis]\nlsp_depth = \"deep\"\nbounds_checks = false\noverflow_checks = true\n[profile.x.stack]\nmain = 1\n[profile.x.trust]\nexternal_contracts = []"
	if problems := ValidateBuildOptions(valid); len(problems) != 0 {
		t.Fatal(problems)
	}
	if options, problems := ResolveBuildOptions("[build]\nlto = 1", "", "", ""); len(problems) == 0 || options.LTO != "" {
		t.Fatalf("invalid manifest resolved: %+v", options)
	}
}

// target_profiles.md § 41C: the policy defaults to allowed in every family,
// reaches the frozen profile and its identity, and cannot weaken a mandatory
// prohibition, not even from an overridden scope.
func TestOwnershipBookkeepingSelection(t *testing.T) {
	for _, family := range []string{"hosted", "rtos", "freestanding"} {
		definition := target.Definition{OS: map[string]string{"hosted": "linux", "rtos": "freertos", "freestanding": "baremetal"}[family], Profile: family}
		base, err := (PlanSelection{}).ResolveTargetProfile(definition)
		if err != nil || base.OwnershipBookkeeping != (layout.OwnershipBookkeepingFacts{Policy: "allowed", Provenance: "default"}) {
			t.Fatalf("%s default = %+v, %v", family, base.OwnershipBookkeeping, err)
		}
		selection, problems := ResolvePlanSelection(optionManifest, "", "linux")
		if len(problems) != 0 {
			t.Fatal(problems)
		}
		profile, err := selection.ResolveTargetProfile(definition)
		if err != nil || profile.OwnershipBookkeeping != (layout.OwnershipBookkeepingFacts{Policy: "forbidden", Provenance: "build"}) || profile.BoundedMemory != base.BoundedMemory {
			t.Fatalf("%s selected = %+v, %v", family, profile, err)
		}
		before, _ := definition.ProfileFingerprints(base)
		after, _ := definition.ProfileFingerprints(profile)
		if before.Profile == after.Profile {
			t.Fatal("policy did not change the profile identity")
		}
		definition.MandatoryOwnershipBookkeepingForbidden = "platform constraint"
		mandatory, err := (PlanSelection{}).ResolveTargetProfile(definition)
		if err != nil || mandatory.OwnershipBookkeeping != (layout.OwnershipBookkeepingFacts{Policy: "forbidden", Provenance: "platform constraint"}) {
			t.Fatalf("%s mandatory = %+v, %v", family, mandatory.OwnershipBookkeeping, err)
		}
		overridden, _ := ResolvePlanSelection("[build]\nownership_bookkeeping = \"allowed\"\n[target.app]\nownership_bookkeeping = \"forbidden\"", "app", "")
		if _, err := overridden.ResolveTargetProfile(definition); err == nil || !strings.Contains(err.Error(), "[build].ownership_bookkeeping") {
			t.Fatalf("%s weakening accepted: %v", family, err)
		}
	}
	plan := layout.ResolvedScalarPlan{}
	forbidden := plan
	forbidden.Ownership = layout.OwnershipBookkeepingFacts{Policy: "forbidden", Provenance: "build"}
	if plan.Fingerprints().Plan == forbidden.Fingerprints().Plan {
		t.Fatal("policy did not change the plan identity")
	}
}

// The catalog has one entry per documented option, and defaults its own values.
func TestBuildOptionCatalog(t *testing.T) {
	for _, option := range buildOptionCatalog {
		if len(option.values) != 0 && option.unset != "" && !slices.Contains(option.values, option.unset) {
			t.Errorf("%s defaults to %q", option.key, option.unset)
		}
	}
}
