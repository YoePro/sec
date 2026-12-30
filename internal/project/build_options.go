package project

import (
	"fmt"
	"slices"
	"strings"

	"sec/internal/diagnostics"
	"sec/internal/layout"
)

// BuildOptionKey names one compiler option of the manifest.
type BuildOptionKey string

const (
	OptionOptimization         BuildOptionKey = "optimization"
	OptionDebug                BuildOptionKey = "debug"
	OptionDebugPlacement       BuildOptionKey = "debug_placement"
	OptionStrip                BuildOptionKey = "strip"
	OptionLTO                  BuildOptionKey = "lto"
	OptionDiagnostics          BuildOptionKey = "diagnostics"
	OptionOwnershipBookkeeping BuildOptionKey = "ownership_bookkeeping"
)

// buildOption is one catalog entry. A string option lists its values; an
// option without values is a TOML boolean. An empty unset value means that
// the rulebook owning the option decides (diagnostics.md § 18).
type buildOption struct {
	key    BuildOptionKey
	values []string
	unset  string
}

// buildOptionCatalog is the compiler-versioned option set of Sec 0.1.1.
// Rules: rules/projects/projects.md — § 22(6).
var buildOptionCatalog = []buildOption{
	{OptionOptimization, []string{"none", "speed", "size"}, "none"},
	{OptionDebug, []string{"none", "line", "full"}, "none"},
	{OptionDebugPlacement, []string{"embedded", "separate"}, "embedded"},
	{OptionStrip, nil, "false"},
	{OptionLTO, []string{"none", "thin", "full"}, "none"},
	{OptionDiagnostics, []string{"minimal", "default", "mentor", "strict"}, ""},
	{OptionOwnershipBookkeeping, []string{"allowed", "forbidden"}, string(layout.OwnershipBookkeepingAllowed)},
}

// replacedBuildOptions says what to write instead of a key that is no
// compiler option any more, or never was one.
// Rules: rules/projects/projects.md — § 22(12).
var replacedBuildOptions = map[string]string{
	"backend":         "remove it: Sec has one compilation track",
	"warnings":        "write diagnostics = \"minimal\", \"default\", \"mentor\" or \"strict\"",
	"bounds_checks":   "it is an editor setting: write it under [analysis]; compiled programs always have the mandatory bounds checks",
	"overflow_checks": "it is an editor setting: write it under [analysis]; compiled programs always have the mandatory arithmetic checks",
}

// BuildOptions is the effective option set of one Target–Variant–profile
// plan. Source names the scope that set each option; an option no scope set
// is absent there. Diagnostics is empty when no scope chose a preset.
// Rules: rules/projects/projects.md — §§ 22(6), 25(2), 25(5a).
type BuildOptions struct {
	Optimization         string
	Debug                string
	DebugPlacement       string
	Strip                bool
	LTO                  string
	Diagnostics          string
	OwnershipBookkeeping layout.OwnershipBookkeepingFacts
	Source               map[BuildOptionKey]string
	// allowedScope is the last scope that set ownership_bookkeeping to
	// "allowed", also when a more specific scope overrides it.
	allowedScope string
}

// buildOptionScope is one manifest table that may set compiler options.
type buildOptionScope struct {
	path  []string
	table map[string]any
}

// buildOptionScopes lists the tables of the option scopes, selected or not,
// from least to most specific.
// Rules: rules/projects/projects.md — § 25(2).
func buildOptionScopes(doc *ManifestDocument) []buildOptionScope {
	var scopes []buildOptionScope
	if build, ok := doc.Values["build"].(map[string]any); ok {
		scopes = append(scopes, buildOptionScope{[]string{"build"}, build})
	}
	for _, family := range []string{"profile", "variant", "target"} {
		entries, _ := doc.Values[family].(map[string]any)
		for _, name := range sortedKeys(entries) {
			table, ok := entries[name].(map[string]any)
			if !ok {
				continue
			}
			scopes = append(scopes, buildOptionScope{[]string{family, name}, table})
			if family != "target" {
				continue
			}
			variants, _ := table["variant"].(map[string]any)
			for _, variant := range sortedKeys(variants) {
				if inner, ok := variants[variant].(map[string]any); ok {
					scopes = append(scopes, buildOptionScope{[]string{"target", name, "variant", variant}, inner})
				}
			}
		}
	}
	return scopes
}

// ownedBuildTables are the keys of [build] and [profile.<name>] that other
// rules define. Every other key there is a compiler option.
// Rules: rules/projects/projects.md — §§ 22(6)–(7), 54(1), Amendment stack budgets SB(2).
func ownedBuildTables(family string) []string {
	if family == "build" {
		return []string{"profile"}
	}
	return []string{"stack", "trust"}
}

// ValidateBuildOptions checks every compiler option of the manifest, in
// selected and unselected scopes, and the two editor settings of [analysis].
// Rules: rules/projects/projects.md — §§ 22(6)–(7), 22(12), 23(5), 48(1)–(2).
func ValidateBuildOptions(text string) []ConfigurationDiagnostic {
	doc, err := ParseManifestDocument(text)
	if err != nil {
		return nil
	}
	var problems []ConfigurationDiagnostic
	report := func(id string, path []string, key, format string, args ...any) {
		line := manifestKeyLine(text, append(slices.Clone(path), key))
		if line == 0 {
			line = manifestKeyLine(text, path)
		}
		problems = append(problems, ConfigurationDiagnostic{ID: id, Scope: joinScope(path), Line: line, Message: fmt.Sprintf(format, args...)})
	}
	for _, scope := range buildOptionScopes(doc) {
		name, family := joinScope(scope.path), scope.path[0]
		closed := family == "build" || family == "profile"
		for _, key := range sortedKeys(scope.table) {
			value := scope.table[key]
			if advice, replaced := replacedBuildOptions[key]; replaced {
				report(diagnostics.ConfigurationBuildOptionReplaced, scope.path, key, "[%s].%s is not a compiler option; %s", name, key, advice)
				continue
			}
			index := slices.IndexFunc(buildOptionCatalog, func(option buildOption) bool { return string(option.key) == key })
			if index >= 0 {
				if key == string(OptionDiagnostics) && !closed {
					// [target.<name>.diagnostics] is the rule and category
					// policy of a Target (diagnostics.md § 18(9)).
					if _, policy := value.(map[string]any); policy {
						continue
					}
				}
				if _, valid := buildOptionCatalog[index].parse(value); !valid {
					report(diagnostics.ConfigurationBuildOptionInvalidValue, scope.path, key, "[%s].%s = %s must be %s", name, key, quoteValue(value), buildOptionCatalog[index].expected())
				}
				continue
			}
			if !closed || slices.Contains(ownedBuildTables(family), key) {
				continue
			}
			if family == "profile" && key == "profile" {
				report(diagnostics.ConfigurationBuildOptionUnknown, scope.path, key, "[%s].profile is not an option of a profile; [build].profile selects one", name)
				continue
			}
			report(diagnostics.ConfigurationBuildOptionUnknown, scope.path, key, "[%s].%s is not a compiler option; use %s", name, key, buildOptionNames())
		}
	}
	if analysis, ok := doc.Values["analysis"].(map[string]any); ok {
		for _, key := range []string{"bounds_checks", "overflow_checks"} {
			if value, found := analysis[key]; found {
				if _, valid := value.(bool); !valid {
					report(diagnostics.ConfigurationBuildOptionInvalidValue, []string{"analysis"}, key, "[analysis].%s = %s must be true or false", key, quoteValue(value))
				}
			}
		}
	}
	return problems
}

// parse returns the canonical text of a value the option accepts.
// Rules: rules/projects/projects.md — § 22(6)–(7).
func (option buildOption) parse(value any) (string, bool) {
	if len(option.values) == 0 {
		flag, ok := value.(bool)
		return fmt.Sprint(flag), ok
	}
	text, ok := value.(string)
	return text, ok && slices.Contains(option.values, text)
}

// expected spells the values of an option as the manifest writes them.
// Rules: rules/projects/projects.md — § 48(2).
func (option buildOption) expected() string {
	if len(option.values) == 0 {
		return "true or false"
	}
	quoted := make([]string, len(option.values))
	for index, value := range option.values {
		quoted[index] = fmt.Sprintf("%q", value)
	}
	return joinAlternatives(quoted)
}

// buildOptionNames lists the catalog for an unknown key.
// Rules: rules/projects/projects.md — § 48(2).
func buildOptionNames() string {
	names := make([]string, len(buildOptionCatalog))
	for index, option := range buildOptionCatalog {
		names[index] = string(option.key)
	}
	return joinAlternatives(names)
}

// joinAlternatives writes "a, b or c".
// Rules: rules/projects/projects.md — § 48(2).
func joinAlternatives(values []string) string {
	if len(values) < 2 {
		return strings.Join(values, "")
	}
	return strings.Join(values[:len(values)-1], ", ") + " or " + values[len(values)-1]
}

// ResolveBuildOptions merges the options of one plan: compiler defaults,
// [build], the build profile, the Variant, the Target and the
// Target-specific Variant. An empty profile selects [build].profile; an
// empty target or variant skips its scopes. A manifest with an invalid
// option resolves to nothing.
// Rules: rules/projects/projects.md — §§ 22(6), 22(13), 25(1)–(5a).
func ResolveBuildOptions(text, target, variant, profile string) (BuildOptions, []ConfigurationDiagnostic) {
	if problems := ValidateBuildOptions(text); len(problems) != 0 {
		return BuildOptions{}, problems
	}
	options := BuildOptions{Source: map[BuildOptionKey]string{}}
	values := map[BuildOptionKey]string{}
	for _, option := range buildOptionCatalog {
		values[option.key] = option.unset
	}
	doc, err := ParseManifestDocument(text)
	if err == nil {
		if build, _ := doc.Values["build"].(map[string]any); profile == "" {
			profile, _ = build["profile"].(string)
		}
		selected := [][]string{{"build"}, {"profile", profile}, {"variant", variant}, {"target", target}, {"target", target, "variant", variant}}
		scopes := buildOptionScopes(doc)
		for _, path := range selected {
			index := slices.IndexFunc(scopes, func(scope buildOptionScope) bool { return slices.Equal(scope.path, path) })
			if index < 0 {
				continue
			}
			for _, option := range buildOptionCatalog {
				value, found := scopes[index].table[string(option.key)]
				if !found {
					continue
				}
				if text, valid := option.parse(value); valid {
					values[option.key], options.Source[option.key] = text, joinScope(path)
					if option.key == OptionOwnershipBookkeeping && text == string(layout.OwnershipBookkeepingAllowed) {
						options.allowedScope = joinScope(path)
					}
				}
			}
		}
	}
	options.Optimization, options.Debug, options.DebugPlacement = values[OptionOptimization], values[OptionDebug], values[OptionDebugPlacement]
	options.Strip, options.LTO, options.Diagnostics = values[OptionStrip] == "true", values[OptionLTO], values[OptionDiagnostics]
	if source := options.Source[OptionOwnershipBookkeeping]; source != "" {
		options.OwnershipBookkeeping = layout.OwnershipBookkeepingFacts{Policy: layout.OwnershipBookkeepingPolicy(values[OptionOwnershipBookkeeping]), Provenance: source}
	}
	return options, nil
}

// MandatoryOwnershipBookkeeping is the selection to check against a target
// that forbids ownership bookkeeping: a scope that allows it is an error also
// when a more specific scope forbids it.
// Rules: rules/platform/target_profiles.md — § 41C(2).
func (options BuildOptions) MandatoryOwnershipBookkeeping() layout.OwnershipBookkeepingFacts {
	if options.allowedScope != "" {
		return layout.OwnershipBookkeepingFacts{Policy: layout.OwnershipBookkeepingAllowed, Provenance: options.allowedScope}
	}
	return options.OwnershipBookkeeping
}

// canonical lists the option values that identify an artifact, in catalog
// order. The scope that set a value is no part of the identity.
// Rules: rules/projects/projects.md — § 34(1)–(2).
func (options BuildOptions) canonical() []string {
	return []string{
		"optimization=" + options.Optimization, "debug=" + options.Debug, "debug_placement=" + options.DebugPlacement,
		fmt.Sprintf("strip=%t", options.Strip), "lto=" + options.LTO,
		"ownership_bookkeeping=" + string(options.OwnershipBookkeeping.WithDefault().Policy),
	}
}
