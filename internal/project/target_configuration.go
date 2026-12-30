package project

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"sec/internal/diagnostics"
	platformtarget "sec/internal/platform/target"
)

// targetKinds are the initial Target kinds (projects.md § 17(3)).
var targetKinds = map[string]bool{"command": true, "library": true, "firmware": true, "test": true}

// canonicalOperatingSystems and canonicalArchitectures are the rulebook's
// initial canonical names (projects.md § 19(4), (6)); the target registry
// adds the names of every registered target.
var (
	canonicalOperatingSystems = []string{"linux", "windows", "macos", "freebsd", "netbsd", "baremetal", "freertos"}
	canonicalArchitectures    = []string{"amd64", "arm64", "arm32", "riscv32"}
)

// ValidateTargetConfiguration checks the Target, Variant and build-profile
// declarations of one manifest snapshot (projects.md §§ 17, 19, 22, 48(1)):
// Target and Variant names are ProjectKeys; a Target has a known kind, a
// non-empty source, an optional plain-file-name artifact and a non-empty
// list of distinct declared Variants; a Variant has canonical os and arch
// names (macos, not darwin); profile names and [build].profile are
// ProjectKeys (§ 22(5)). Every problem is a
// located S1299 projects.invalid-target-configuration naming the key, the
// invalid value and the expected form (§ 48(2)).
//
// Rules:
//   - rules/projects/projects.md — §§ 17, 19, 22, 48
func ValidateTargetConfiguration(text string) []ManifestError {
	doc, err := ParseManifestDocument(text)
	if err != nil {
		return nil
	}
	problems := []ManifestError{}
	report := func(path []string, format string, args ...any) {
		line := manifestKeyLine(text, path)
		for line == 0 && len(path) > 1 {
			path = path[:len(path)-1]
			line = manifestKeyLine(text, path)
		}
		problems = append(problems, ManifestError{Line: line, ID: diagnostics.ProjectInvalidTargetConfiguration, Message: fmt.Sprintf(format, args...)})
	}

	variants, _ := doc.Table("variant")
	operatingSystems, architectures := PlatformNames()
	for _, name := range sortedKeys(variants) {
		table, ok := variants[name].(map[string]any)
		if !ok {
			report([]string{"variant", name}, "variant.%s must be a table", name)
			continue
		}
		if !ValidProjectKey(name) {
			report([]string{"variant", name}, "Variant name %q is not a ProjectKey (lowercase letter first, then lowercase letters, digits, '_' or '-')", name)
		}
		checkPlatformName(report, name, "os", table, operatingSystems, map[string]string{"darwin": "macos"})
		checkPlatformName(report, name, "arch", table, architectures, map[string]string{"arm": "arm32"})
	}

	targets, _ := doc.Table("target")
	for _, name := range sortedKeys(targets) {
		table, ok := targets[name].(map[string]any)
		if !ok {
			report([]string{"target", name}, "target.%s must be a table", name)
			continue
		}
		if !ValidProjectKey(name) {
			report([]string{"target", name}, "Target name %q is not a ProjectKey (lowercase letter first, then lowercase letters, digits, '_' or '-')", name)
		}
		switch kind, isString := table["kind"].(string); {
		case table["kind"] == nil:
			report([]string{"target", name}, "target.%s has no kind; declare kind = \"command\", \"library\", \"firmware\" or \"test\"", name)
		case !isString || !targetKinds[kind]:
			report([]string{"target", name, "kind"}, "target.%s.kind %v is not a Target kind; use \"command\", \"library\", \"firmware\" or \"test\"", name, quoteValue(table["kind"]))
		}
		if source, isString := table["source"].(string); !isString || strings.TrimSpace(source) == "" {
			report([]string{"target", name, "source"}, "target.%s has no source; declare the entry Module directory relative to the Project root", name)
		}
		if value, found := table["artifact"]; found {
			artifact, isString := value.(string)
			if !isString || artifact == "" || artifact == "." || artifact == ".." || strings.ContainsAny(artifact, `/\`) || filepath.Base(artifact) != artifact {
				report([]string{"target", name, "artifact"}, "target.%s.artifact %v must be a plain file name; output directories are derived per Target, Variant and profile", name, quoteValue(value))
			}
		}
		list, isList := table["variants"].([]any)
		if !isList || len(list) == 0 {
			report([]string{"target", name, "variants"}, "target.%s needs a non-empty variants list naming declared [variant.<name>] tables", name)
			continue
		}
		seen := map[string]bool{}
		for _, entry := range list {
			variant, isString := entry.(string)
			switch {
			case !isString:
				report([]string{"target", name, "variants"}, "target.%s.variants entry %v is not a Variant name", name, quoteValue(entry))
			case seen[variant]:
				report([]string{"target", name, "variants"}, "target.%s.variants lists %q twice", name, variant)
			case variants[variant] == nil:
				report([]string{"target", name, "variants"}, "target.%s.variants references undeclared Variant %q; declare [variant.%s] with os and arch", name, variant, variant)
			}
			seen[variant] = true
		}
	}

	profiles, _ := doc.Table("profile")
	for _, name := range sortedKeys(profiles) {
		if !ValidProjectKey(name) {
			report([]string{"profile", name}, "profile name %q is not a ProjectKey (lowercase letter first, then lowercase letters, digits, '_' or '-')", name)
		}
	}
	if build, err := doc.Table("build"); err == nil {
		if value, found := build["profile"]; found {
			if profile, isString := value.(string); !isString || !ValidProjectKey(profile) {
				report([]string{"build", "profile"}, "[build].profile %v is not a profile name (ProjectKey)", quoteValue(value))
			}
		}
	}
	sort.SliceStable(problems, func(i, j int) bool { return problems[i].Line < problems[j].Line })
	return problems
}

// checkPlatformName requires a Variant's os or arch and accepts only
// canonical names, naming the canonical spelling of a known alias.
func checkPlatformName(report func([]string, string, ...any), variant, key string, table map[string]any, known map[string]bool, aliases map[string]string) {
	value, found := table[key]
	if !found {
		report([]string{"variant", variant}, "variant.%s has no %s", variant, key)
		return
	}
	name, isString := value.(string)
	if isString && known[name] {
		return
	}
	if canonical, alias := aliases[name]; isString && alias {
		report([]string{"variant", variant, key}, "variant.%s.%s %q is not canonical; write %q", variant, key, name, canonical)
		return
	}
	names := make([]string, 0, len(known))
	for candidate := range known {
		names = append(names, candidate)
	}
	sort.Strings(names)
	report([]string{"variant", variant, key}, "variant.%s.%s %v is not a canonical %s name; use one of %s", variant, key, quoteValue(value), key, strings.Join(names, ", "))
}

// PlatformNames joins the rulebook's canonical names with the names of
// every registered target definition.
// Rules: rules/projects/projects.md — § 19(4)–(6).
func PlatformNames() (map[string]bool, map[string]bool) {
	operatingSystems, architectures := map[string]bool{}, map[string]bool{}
	for _, name := range canonicalOperatingSystems {
		operatingSystems[name] = true
	}
	for _, name := range canonicalArchitectures {
		architectures[name] = true
	}
	for _, definition := range platformtarget.Definitions() {
		if definition.OS != "" {
			operatingSystems[definition.OS] = true
		}
		if definition.Arch != "" && definition.Arch != "any" {
			architectures[definition.Arch] = true
		}
	}
	return operatingSystems, architectures
}

func quoteValue(value any) string {
	if text, isString := value.(string); isString {
		return fmt.Sprintf("%q", text)
	}
	return fmt.Sprintf("%v", value)
}
