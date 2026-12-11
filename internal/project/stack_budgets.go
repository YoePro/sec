package project

import (
	"fmt"
	"sort"

	"sec/internal/diagnostics"
)

// StackMeasurement is the measurement level of a project stack budget.
type StackMeasurement string

const (
	StackMeasurementMachine  StackMeasurement = "machine"
	StackMeasurementSemantic StackMeasurement = "semantic"
)

// StackSelector selects a class of canonical physical stack domains; the
// platform/runtime binds it to actual domains (stack_analysis.md,
// Amendment stack budgets SB-A(2)).
type StackSelector string

const (
	StackSelectorMain      StackSelector = "main"
	StackSelectorThread    StackSelector = "thread"
	StackSelectorTask      StackSelector = "task"
	StackSelectorInterrupt StackSelector = "interrupt"
)

// StackSelectors lists the selectors in canonical order.
var StackSelectors = []StackSelector{StackSelectorMain, StackSelectorThread, StackSelectorTask, StackSelectorInterrupt}

// StackBudgetDeclaration is one declared (MeasurementLevel, MaximumBytes)
// pair with its provenance: the table that declared it and the line of the
// selector key.
type StackBudgetDeclaration struct {
	Selector     StackSelector
	Measurement  StackMeasurement
	MaximumBytes int64
	Scope        string
	Line         int
}

// StackBudgetSettings is the effective project stack-budget configuration of
// one selected build profile, Target and Variant. Effective holds the merged
// pair of each declared selector; SelectedVariant holds the declarations of
// the explicitly selected Variant scopes, which stack analysis must check
// for applicability even when a more specific scope overrides them
// (SB-A(4)). The value is detached from the manifest text.
type StackBudgetSettings struct {
	Effective       map[StackSelector]StackBudgetDeclaration
	SelectedVariant []StackBudgetDeclaration
}

// ConfigurationDiagnostic is one registered configuration (C) diagnostic with
// its manifest provenance.
// Rules: rules/tooling/diagnostics.md — §§ 5(14), 9(6A).
type ConfigurationDiagnostic struct {
	ID      string
	Scope   string
	Line    int
	Message string
}

func (diagnostic ConfigurationDiagnostic) Error() string {
	if diagnostic.Line > 0 {
		return fmt.Sprintf("sec.toml:%d: %s: %s", diagnostic.Line, diagnostic.ID, diagnostic.Message)
	}
	return fmt.Sprintf("sec.toml: %s: %s", diagnostic.ID, diagnostic.Message)
}

// stackTable is one stack table of the manifest with its scope path.
type stackTable struct {
	path  []string
	value any
}

// manifestStackTables lists every stack table in the manifest, selected or
// not, in precedence order and then by name.
func manifestStackTables(doc *ManifestDocument) []stackTable {
	return manifestScopedTables(doc, "stack")
}

// manifestScopedTables lists every `key` table of the five analysis scopes
// ([analysis.key], [profile.P.key], [variant.V.key], [target.T.key],
// [target.T.variant.V.key]), selected or not, in precedence order and then
// by name.
// Rules: rules/projects/projects.md — § 25, § 54(1), Amendment stack budgets SB(2).
func manifestScopedTables(doc *ManifestDocument, key string) []stackTable {
	var tables []stackTable
	add := func(path []string, parent map[string]any) {
		if value, found := parent[key]; found {
			tables = append(tables, stackTable{path: append(append([]string(nil), path...), key), value: value})
		}
	}
	if analysis, ok := doc.Values["analysis"].(map[string]any); ok {
		add([]string{"analysis"}, analysis)
	}
	for _, family := range []string{"profile", "variant"} {
		entries, _ := doc.Values[family].(map[string]any)
		for _, name := range sortedKeys(entries) {
			if table, ok := entries[name].(map[string]any); ok {
				add([]string{family, name}, table)
			}
		}
	}
	targets, _ := doc.Values["target"].(map[string]any)
	for _, name := range sortedKeys(targets) {
		target, ok := targets[name].(map[string]any)
		if !ok {
			continue
		}
		add([]string{"target", name}, target)
		variants, _ := target["variant"].(map[string]any)
		for _, variant := range sortedKeys(variants) {
			if table, ok := variants[variant].(map[string]any); ok {
				add([]string{"target", name, "variant", variant}, table)
			}
		}
	}
	return tables
}

// parseStackTable validates one stack table and returns its declarations
// with the table-local measurement (default machine). A table with errors
// still reports every error but yields no declarations, so an invalid
// configuration never activates a partial budget.
// Rules: rules/projects/projects.md — Amendment stack budgets SB(3)-SB(5).
func parseStackTable(text string, table stackTable) ([]StackBudgetDeclaration, []ConfigurationDiagnostic) {
	scope := joinScope(table.path)
	fields, ok := table.value.(map[string]any)
	if !ok {
		return nil, []ConfigurationDiagnostic{{ID: diagnostics.ConfigurationStackInvalidTable, Scope: scope, Line: manifestKeyLine(text, table.path),
			Message: fmt.Sprintf("[%s] must be a TOML table with measurement, main, thread, task or interrupt", scope)}}
	}
	keyLine := func(key string) int {
		if line := manifestKeyLine(text, append(append([]string(nil), table.path...), key)); line != 0 {
			return line
		}
		return manifestKeyLine(text, table.path)
	}
	var problems []ConfigurationDiagnostic
	measurement := StackMeasurementMachine
	if value, found := fields["measurement"]; found {
		text, isString := value.(string)
		if !isString || StackMeasurement(text) != StackMeasurementMachine && StackMeasurement(text) != StackMeasurementSemantic {
			problems = append(problems, ConfigurationDiagnostic{ID: diagnostics.ConfigurationStackInvalidMeasurement, Scope: scope, Line: keyLine("measurement"),
				Message: fmt.Sprintf("[%s].measurement = %s is not \"machine\" or \"semantic\"", scope, tomlDisplay(value))})
		} else {
			measurement = StackMeasurement(text)
		}
	}
	known := map[string]bool{"measurement": true}
	for _, selector := range StackSelectors {
		known[string(selector)] = true
	}
	for _, key := range sortedKeys(fields) {
		if !known[key] {
			problems = append(problems, ConfigurationDiagnostic{ID: diagnostics.ConfigurationStackUnknownKey, Scope: scope, Line: keyLine(key),
				Message: fmt.Sprintf("[%s] has unknown key %q; only measurement, main, thread, task and interrupt are allowed", scope, key)})
		}
	}
	var declarations []StackBudgetDeclaration
	for _, selector := range StackSelectors {
		value, found := fields[string(selector)]
		if !found {
			continue
		}
		bytes, isInteger := value.(int64)
		if !isInteger || bytes < 0 {
			problems = append(problems, ConfigurationDiagnostic{ID: diagnostics.ConfigurationStackInvalidByteCount, Scope: scope, Line: keyLine(string(selector)),
				Message: fmt.Sprintf("[%s].%s = %s is not a nonnegative integer byte count", scope, selector, tomlDisplay(value))})
			continue
		}
		declarations = append(declarations, StackBudgetDeclaration{Selector: selector, Measurement: measurement, MaximumBytes: bytes, Scope: scope, Line: keyLine(string(selector))})
	}
	if len(problems) != 0 {
		return nil, problems
	}
	return declarations, nil
}

// tomlDisplay renders a decoded TOML value for a diagnostic.
func tomlDisplay(value any) string {
	if text, ok := value.(string); ok {
		return fmt.Sprintf("%q", text)
	}
	return fmt.Sprint(value)
}

// ValidateStackBudgetTables validates every stack table of the manifest,
// including those of unselected build profiles, Variants and Targets, and
// returns the registered configuration diagnostics.
// Rules: rules/projects/projects.md — Amendment stack budgets SB(5).
func ValidateStackBudgetTables(text string) []ConfigurationDiagnostic {
	doc, err := ParseManifestDocument(text)
	if err != nil {
		// Malformed TOML and duplicate keys are reported by the manifest
		// parser itself.
		return nil
	}
	var problems []ConfigurationDiagnostic
	for _, table := range manifestStackTables(doc) {
		_, tableProblems := parseStackTable(text, table)
		problems = append(problems, tableProblems...)
	}
	return problems
}

// ResolveStackBudgets merges the stack budgets of one selected build
// profile, Target and Variant. Scopes apply from least to most specific:
// `[analysis.stack]`, `[profile.P.stack]`, `[variant.V.stack]`,
// `[target.T.stack]`, `[target.T.variant.V.stack]`; a more specific
// declaration replaces the whole (measurement, bytes) pair of its selector
// and unmentioned selectors keep their earlier pair and provenance. Every
// stack table is validated first; any configuration error yields no budget.
// An empty profile, Target or Variant name skips its scopes.
//
// Rules:
//   - rules/projects/projects.md — § 6(2A), § 25, Amendment stack budgets SB(2)-SB(5)
//   - rules/analysis/stack_analysis.md — Amendment stack budgets SB-A(4)
func ResolveStackBudgets(text, profile, target, variant string) (StackBudgetSettings, []ConfigurationDiagnostic) {
	settings := StackBudgetSettings{Effective: map[StackSelector]StackBudgetDeclaration{}}
	doc, err := ParseManifestDocument(text)
	if err != nil {
		return settings, nil
	}
	if problems := ValidateStackBudgetTables(text); len(problems) != 0 {
		return settings, problems
	}
	for _, path := range selectedAnalysisScopes(profile, target, variant) {
		parent, err := doc.Table(path...)
		if err != nil || parent == nil {
			continue
		}
		value, found := parent["stack"]
		if !found {
			continue
		}
		declarations, _ := parseStackTable(text, stackTable{path: append(append([]string(nil), path...), "stack"), value: value})
		variantScope := path[0] == "variant" || len(path) == 4
		for _, declaration := range declarations {
			settings.Effective[declaration.Selector] = declaration
			if variantScope {
				settings.SelectedVariant = append(settings.SelectedVariant, declaration)
			}
		}
	}
	sort.SliceStable(settings.SelectedVariant, func(i, j int) bool {
		return settings.SelectedVariant[i].Line < settings.SelectedVariant[j].Line
	})
	return settings, nil
}

// selectedAnalysisScopes lists the manifest scopes of one selected build
// profile, Target and Variant from least to most specific: analysis,
// profile, variant, target, target variant. An empty name skips its scopes.
// Rules: rules/projects/projects.md — § 25(2), § 54(1).
func selectedAnalysisScopes(profile, target, variant string) [][]string {
	scopes := [][]string{{"analysis"}}
	if profile != "" {
		scopes = append(scopes, []string{"profile", profile})
	}
	if variant != "" {
		scopes = append(scopes, []string{"variant", variant})
	}
	if target != "" {
		scopes = append(scopes, []string{"target", target})
		if variant != "" {
			scopes = append(scopes, []string{"target", target, "variant", variant})
		}
	}
	return scopes
}
