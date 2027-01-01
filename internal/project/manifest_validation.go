package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"sec/internal/diagnostics"
)

// manifestTables are the top-level tables of a Project manifest. `hardware`
// and `diagnostics` belong to other rulebooks.
// Rules: rules/projects/projects.md — §§ 5(3), 6(1)–(2), 6(8), 6(13); rules/tooling/diagnostics.md — § 18.
var manifestTables = []string{"project", "version", "build", "analysis", "format", "profile", "target", "variant", "parameters", "diagnostics", "hardware"}

// ValidateManifestShape reports text that is not TOML and every top-level key
// that no rulebook defines.
// Rules: rules/projects/projects.md — §§ 5(2)–(3), 48(1)–(3).
func ValidateManifestShape(text string) []ManifestError {
	doc, err := ParseManifestDocument(text)
	if err != nil {
		if len(ValidateVersionSnapshot(text)) != 0 {
			// The version reader names the field whose value cannot be read.
			return nil
		}
		line := 1
		message := err.Error()
		var syntax toml.ParseError
		if errors.As(err, &syntax) {
			line, message = syntax.Position.Line, "invalid manifest TOML: "+syntax.Message
		}
		return []ManifestError{{Line: line, ID: diagnostics.ProjectInvalidManifest, Message: message}}
	}
	var problems []ManifestError
	for _, name := range sortedKeys(doc.Values) {
		if slices.Contains(manifestTables, name) {
			continue
		}
		problems = append(problems, ManifestError{Line: manifestFirstLine(text, name), ID: diagnostics.ProjectInvalidManifest,
			Message: fmt.Sprintf("%q is not a table of a Project manifest; the manifest has %s", name, joinAlternatives(manifestTables))})
	}
	return problems
}

// manifestFirstLine locates a top-level key, also one that only names nested
// tables such as [name.inner].
// Rules: rules/projects/projects.md — § 48(2).
func manifestFirstLine(text, name string) int {
	if line := manifestKeyLine(text, []string{name}); line != 0 {
		return line
	}
	for index, line := range strings.Split(text, "\n") {
		header := strings.TrimLeft(strings.TrimSpace(line), "[ ")
		if strings.HasPrefix(strings.TrimSpace(line), "[") && (strings.HasPrefix(header, name+".") || strings.HasPrefix(header, fmt.Sprintf("%q.", name))) {
			return index + 1
		}
	}
	return 1
}

// ValidateTargetSourcePaths checks on disk that the source of every Target is a
// Module directory of the Project with a source file of its own, or names such
// a file. Whether the Module is a valid entry is decided when it is compiled.
// Rules: rules/projects/projects.md — §§ 15, 17(3)–(5), 18, 48(1)–(2).
func ValidateTargetSourcePaths(root, text string) []ManifestError {
	var problems []ManifestError
	for _, target := range ParseManifestTargets(text) {
		if strings.TrimSpace(target.Source) == "" {
			// ValidateTargetConfiguration reports the missing source.
			continue
		}
		if problem := targetSourceProblem(root, target); problem != "" {
			problems = append(problems, ManifestError{Line: max(manifestKeyLine(text, []string{"target", target.Name, "source"}), 1),
				ID: diagnostics.ProjectInvalidTargetConfiguration, Message: fmt.Sprintf("target.%s.source %q %s", target.Name, target.Source, problem)})
		}
	}
	return problems
}

// targetSourceProblem says what is wrong with one Target source, or nothing.
// Rules: rules/projects/projects.md — §§ 15, 17(3)–(5), 18, 48(2).
func targetSourceProblem(root string, target Target) string {
	source := filepath.FromSlash(target.Source)
	if filepath.IsAbs(source) {
		return "must be relative to the Project root"
	}
	path := filepath.Join(root, source)
	if relative, err := filepath.Rel(root, path); err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "leaves the Project; name a directory below the Project root"
	}
	info, err := os.Stat(path)
	if err != nil {
		return "does not exist; create the entry Module directory or correct the path"
	}
	if !info.IsDir() {
		if filepath.Ext(path) != ".sec" {
			return "is not a Module directory"
		}
		if _, err := SourceLocation(root, path); err != nil {
			return "cannot be an entry Module: " + err.Error()
		}
		return ""
	}
	if _, err := SourceLocation(root, filepath.Join(path, "main.sec")); err != nil {
		return "cannot be an entry Module: " + err.Error()
	}
	files, _ := filepath.Glob(filepath.Join(path, "*.sec"))
	if !slices.ContainsFunc(files, func(file string) bool {
		return target.Kind == "test" || !strings.HasSuffix(file, "_test.sec")
	}) {
		return "has no source file; an entry Module needs at least one .sec file that is not a test file"
	}
	return ""
}

// validateManifestParameters checks the compile-time parameters and every
// override of them, in selected and unselected scopes.
// Rules: rules/projects/projects.md — §§ 24(6)–(7), 24(11)–(12), 48(1)–(2).
func validateManifestParameters(text string) []ManifestError {
	doc, err := ParseManifestDocument(text)
	if err != nil {
		return nil
	}
	var problems []ManifestError
	report := func(path []string, format string, args ...any) {
		problems = append(problems, ManifestError{Line: max(manifestKeyLine(text, path), 1), ID: diagnostics.ProjectInvalidManifest, Message: fmt.Sprintf(format, args...)})
	}
	declared, _ := doc.Table("parameters")
	for _, name := range sortedKeys(declared) {
		if _, ok := parameterValue(declared[name]); !ok {
			report([]string{"parameters", name}, "parameters.%s must be a boolean, an integer, a float or a string", name)
		}
	}
	for _, scope := range buildOptionScopes(doc) {
		if family := scope.path[0]; family != "variant" && family != "target" {
			continue
		}
		overrides, _ := scope.table["parameters"].(map[string]any)
		for _, name := range sortedKeys(overrides) {
			path := append(slices.Clone(scope.path), "parameters", name)
			base, known := parameterValue(declared[name])
			if declared[name] == nil {
				report(path, "%s is no declared parameter; declare %s in [parameters] first", strings.Join(path, "."), name)
				continue
			}
			if value, ok := parameterValue(overrides[name]); known && (!ok || value.Kind != base.Kind) {
				report(path, "%s must be a value of type %s like [parameters].%s", strings.Join(path, "."), base.Kind, name)
			}
		}
	}
	return problems
}

// ValidateManifestConfiguration reports every problem of a manifest outside
// [version], whose reader has its own occurrences: its shape, the Project
// identity, Targets, Variants and profiles, compile-time parameters, the sources of Targets on disk,
// compiler options, output paths and build counters. Text that is not TOML reports only that.
// Rules: rules/projects/projects.md — §§ 5(2)–(3), 7, 17–22, 24, 26, 28, 48.
func ValidateManifestConfiguration(path, text string) []ManifestError {
	problems := ValidateManifestShape(text)
	if _, err := ParseManifestDocument(text); err != nil {
		return problems
	}
	_, identity := ParseManifestIdentity(text)
	problems = append(problems, identity...)
	problems = append(problems, ValidateTargetConfiguration(text)...)
	problems = append(problems, validateManifestParameters(text)...)
	problems = append(problems, ValidateTargetSourcePaths(filepath.Dir(filepath.Dir(path)), text)...)
	for _, issue := range append(ValidateBuildOptions(text), ValidateOutputPaths(text, "")...) {
		problems = append(problems, ManifestError{Line: issue.Line, Message: issue.Message, ID: issue.ID})
	}
	if versions, failures := ParseManifestVersions(text); len(failures) == 0 {
		// Counters store their numbers in resolved versions.
		_, counters := resolveBuildCounters(text, ParseManifestTargets(text), versions)
		problems = append(problems, counters...)
	}
	sort.SliceStable(problems, func(i, j int) bool { return problems[i].Line < problems[j].Line })
	return problems
}
