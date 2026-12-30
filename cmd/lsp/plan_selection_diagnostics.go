package main

import (
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"sec/internal/diagnostics"
	"sec/internal/platform/cbindingplan"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
)

// planSelectionDiagnostics reports the MD-139 profile and allocation
// selection errors of every declared Variant and Target-Variant pair on the
// manifest, matching the CLI's pre-analysis validation: invalid tables and
// keys from project.ResolvePlanSelection, then a profile, mode or provider
// the selected target cannot provide (ResolveTargetProfile). A diagnostic
// is placed on the table header that owns the selection.
// Rules: rules/platform/target_profiles.md — § 41; rules/projects/projects.md — § 19(11)-(16);
// rules/tooling/lsp.md — shared diagnostics.
func planSelectionDiagnostics(root, text string) []diagnostic {
	doc, err := project.ParseManifestDocument(text)
	if err != nil {
		return nil
	}
	variants, _ := doc.Table("variant")
	targets, _ := doc.Table("target")
	type pair struct{ target, variant string }
	var pairs []pair
	for name := range variants {
		pairs = append(pairs, pair{"", name})
	}
	for target, value := range targets {
		table, _ := value.(map[string]any)
		names := make(map[string]bool)
		if inner, ok := table["variant"].(map[string]any); ok {
			for name := range inner {
				names[name] = true
			}
		}
		if declared, ok := table["variants"].([]any); ok {
			for _, value := range declared {
				if name, ok := value.(string); ok {
					names[name] = true
				}
			}
		}
		for name := range names {
			pairs = append(pairs, pair{target, name})
		}
		if len(names) == 0 {
			pairs = append(pairs, pair{target, ""})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		return pairs[i].target+"\x00"+pairs[i].variant < pairs[j].target+"\x00"+pairs[j].variant
	})
	seen := map[string]bool{}
	var result []diagnostic
	report := func(header string, err error) {
		message := err.Error()
		if seen[message] {
			return
		}
		seen[message] = true
		allocation := strings.Contains(message, ".allocation")
		if start := strings.Index(message, "["); allocation && start >= 0 {
			if scope, _, ok := strings.Cut(message[start+1:], "].bounded_memory"); ok {
				header = strings.TrimSuffix(scope, ".allocation")
			}
		}
		line := manifestHeaderLine(text, header, allocation)
		result = append(result, diagnostic{Range: lspRange{Start: position{Line: line}, End: position{Line: line, Character: len(strings.Split(text, "\n")[line])}},
			Severity: 1, Code: "manifest.plan-selection", Source: "sec", Message: message,
			Data: &diagnosticData{Class: diagnostics.ClassConfiguration, Arguments: diagnostics.WithPlatformCause(nil, diagnostics.PlatformCauseOf(err))}})
	}
	for _, p := range pairs {
		header := "variant." + p.variant
		if p.target != "" {
			header = "target." + p.target
			if p.variant != "" {
				header += ".variant." + p.variant
			}
		}
		selection, errs := project.ResolvePlanSelection(text, p.target, p.variant)
		for _, err := range errs {
			// projectVersionDiagnostics reports the compiler options.
			if issue := (project.ConfigurationDiagnostic{}); errors.As(err, &issue) {
				continue
			}
			report(header, err)
		}
		if len(errs) != 0 || selection.Profile == "" && selection.AllocationMode == "" && selection.Provider == "" && selection.BoundedMemory.Policy == "" && selection.CPU.CPU == "" && len(selection.CPU.Enable) == 0 && selection.ABI == "" && !selection.SelectsOwnershipBookkeeping() {
			continue
		}
		table, _ := variants[p.variant].(map[string]any)
		osName, _ := table["os"].(string)
		arch, _ := table["arch"].(string)
		platform, ok := platformtarget.Parse(osName + "-" + arch)
		if !ok {
			continue
		}
		definition, found := platformtarget.Find(platform)
		if !found {
			continue
		}
		if _, err := selection.ResolveTargetProfile(definition); err != nil {
			report(header, fmt.Errorf("Variant %s: %w", p.variant, err))
		}
		if _, err := selection.ResolvePlatform(definition); err != nil {
			report(header, fmt.Errorf("Variant %s: %w", p.variant, err))
		}
	}
	// MD-045 (projects.md § 54(3)): each selectable plan activates its
	// external-contracts authorization; the project default and every
	// Target alone are selectable as well. Diagnostics sit on the list.
	trustPlans := append([]pair{{}}, pairs...)
	for _, name := range sortedTableNames(targets) {
		trustPlans = append(trustPlans, pair{name, ""})
	}
	lines := strings.Split(text, "\n")
	// A plan without a Variant is a source analyzed for the host, as in the CLI.
	host, _ := platformtarget.Parse(runtime.GOOS + "-" + runtime.GOARCH)
	for _, p := range trustPlans {
		_, problems := cbindingplan.ResolveContractTrust(root, text, "", p.target, p.variant, host)
		for _, problem := range problems {
			if seen[problem.Error()] {
				continue
			}
			seen[problem.Error()] = true
			line := problem.Line - 1
			if line < 0 || line >= len(lines) {
				line = 0
			}
			result = append(result, diagnostic{Range: lspRange{Start: position{Line: line}, End: position{Line: line, Character: len(lines[line])}},
				Severity: 1, Code: problem.ID, Source: "sec", Message: problem.Message})
		}
	}
	return result
}

// sortedTableNames lists the keys of a manifest table in order.
func sortedTableNames(table map[string]any) []string {
	names := make([]string, 0, len(table))
	for name := range table {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// manifestHeaderLine finds the 0-based line of the `[header]` table, or of
// `[header.allocation]` first for an allocation error, or 0 when the table is
// written another way.
func manifestHeaderLine(text, header string, allocation bool) int {
	lines := strings.Split(text, "\n")
	find := func(name string) (int, bool) {
		pattern := regexp.MustCompile(`^\s*\[\s*` + regexp.QuoteMeta(name) + `\s*\]`)
		for index, line := range lines {
			if pattern.MatchString(line) {
				return index, true
			}
		}
		return 0, false
	}
	if allocation {
		if line, found := find(header + ".allocation"); found {
			return line
		}
	}
	line, _ := find(header)
	return line
}
