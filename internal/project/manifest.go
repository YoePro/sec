package project

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Facts separates stable identity, display name, location and structured version.
// Returned values are copies of one validated manifest snapshot.
// Rules: rules/projects/projects.md — §§3.2–3.3,8,49(1–3).
type Facts struct {
	ProjectUUID    ProjectUUID
	ProjectName    string
	ProjectRoot    string
	ProjectVersion Version
}

// Manifest is a read-only snapshot for compiler and tooling consumers. It owns
// the original text for precise future edits and resolved Target versions.
// Target/profile/variant completeness remains owned by their separate validators.
// Rules: rules/projects/projects.md — §§5(4–6),11,49(1–3),(5).
type Manifest struct {
	path           string
	text           string
	facts          Facts
	identity       Identity
	targets        []Target
	targetVersions map[string]Version
	buildCounters  map[string]BuildCounter
}

// Facts returns resolved project fields without I/O, string parsing or mutable
// aliases into the snapshot.
// Rules: rules/projects/projects.md — §49(1–3).
func (manifest *Manifest) Facts() Facts { return manifest.facts }
func (manifest *Manifest) Path() string { return manifest.path }
func (manifest *Manifest) Text() string { return manifest.text }

// Identity returns the parsed root-module override and located name warnings
// alongside identity. The warning slice is copied to preserve snapshot ownership.
// Rules: rules/projects/projects.md — §7,§49(1–2).
func (manifest *Manifest) Identity() Identity {
	result := manifest.identity
	result.Warnings = append([]ManifestError(nil), result.Warnings...)
	return result
}

// Targets returns the represented source/kind facts without rereading the TOML.
// This accessor does not claim complete Target validation.
// Rules: rules/projects/projects.md — §17,§49(2).
func (manifest *Manifest) Targets() []Target { return append([]Target(nil), manifest.targets...) }

// TargetVersion returns the inherited, resolved structured version of a declared
// Target. Unknown names do not acquire a default version or phantom identity.
// Rules: rules/projects/projects.md — §11(4–14),§49(2–3).
func (manifest *Manifest) TargetVersion(name string) (Version, bool) {
	version, ok := manifest.targetVersions[name]
	return version, ok
}

// ParseManifest resolves identity, version and counter storage from one snapshot,
// rejecting production Targets that select the project-root test-only tree.
// Invalid input publishes no resolved project. The root comes from the canonical
// manifest path, independently of display name or UUID; it is absolute and clean.
// Rules: rules/projects/projects.md — §§5(1),7–11,17–19,22,28,48,49(1–3), Amendment stack budgets SB(5);
// rules/tooling/testing.md — §8.1.
func ParseManifest(path, text string) (*Manifest, []ManifestError) {
	return parseManifest(path, text, "")
}

// parseManifest is ParseManifest; a non-empty completing names the one
// Target whose own declaration `sec init` is about to complete, so only
// that Target's S1299 configuration problems are tolerated. The completed
// proposal is validated again in full by ParseManifest.
// Rules: rules/projects/projects.md — §§ 39, 41, 48.
func parseManifest(path, text, completing string) (*Manifest, []ManifestError) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, []ManifestError{{Message: "cannot resolve manifest path: " + err.Error()}}
	}
	absolute = filepath.Clean(absolute)
	if filepath.Base(absolute) != "sec.toml" || filepath.Base(filepath.Dir(absolute)) != ".sec" {
		return nil, []ManifestError{{Message: "Project manifest must be located at .sec/sec.toml"}}
	}
	if problems := ValidateManifestShape(text); len(problems) != 0 {
		return nil, problems
	}
	identity, identityErrors := ParseManifestIdentity(text)
	versions, versionErrors := ParseManifestVersions(text)
	diagnostics := append(identityErrors, versionErrors...)
	targets := ParseManifestTargets(text)
	for _, problem := range ValidateTargetConfiguration(text) {
		if completing != "" && (strings.HasPrefix(problem.Message, "target."+completing+" ") || strings.HasPrefix(problem.Message, "target."+completing+".")) {
			continue
		}
		diagnostics = append(diagnostics, problem)
	}
	for _, issue := range ValidateTargetSourcesSnapshot(text) {
		diagnostics = append(diagnostics, ManifestError{Line: issue.Line, Message: issue.Message})
	}
	// MD-044: every stack table, selected or not, must be valid before any
	// plan can use the manifest (projects.md, Amendment stack budgets SB(5)).
	for _, issue := range ValidateStackBudgetTables(text) {
		diagnostics = append(diagnostics, ManifestError{Line: issue.Line, Message: issue.Message, ID: issue.ID})
	}
	// MD-045: every analysis-contract trust table, selected or not, must be
	// valid (projects.md § 54(3)).
	for _, issue := range ValidateTrustTables(text) {
		diagnostics = append(diagnostics, ManifestError{Line: issue.Line, Message: issue.Message, ID: issue.ID})
	}
	// MD-164: every compiler option and output path, selected or not, must be
	// valid (projects.md §§ 22(7), 26(10)).
	for _, issue := range append(ValidateBuildOptions(text), ValidateOutputPaths(text, "")...) {
		diagnostics = append(diagnostics, ManifestError{Line: issue.Line, Message: issue.Message, ID: issue.ID})
	}
	var counters map[string]BuildCounter
	if len(diagnostics) == 0 {
		var counterErrors []ManifestError
		counters, counterErrors = resolveBuildCounters(text, targets, versions)
		diagnostics = append(diagnostics, counterErrors...)
	}
	sort.SliceStable(diagnostics, func(i, j int) bool {
		if diagnostics[i].Line != diagnostics[j].Line {
			return diagnostics[i].Line < diagnostics[j].Line
		}
		return diagnostics[i].Message < diagnostics[j].Message
	})
	if len(diagnostics) != 0 {
		return nil, diagnostics
	}
	manifest := &Manifest{
		path: absolute, text: text, identity: identity,
		facts:   Facts{ProjectUUID: identity.UUID, ProjectName: identity.Name, ProjectRoot: filepath.Dir(filepath.Dir(absolute)), ProjectVersion: versions.Project},
		targets: targets, targetVersions: map[string]Version{}, buildCounters: counters,
	}
	for _, target := range manifest.targets {
		manifest.targetVersions[target.Name] = versions.Project.Resolve(versions.TargetOverrides[target.Name])
	}
	return manifest, nil
}

// ManifestErrors keeps all located validation failures from a single read.
// Rules: rules/projects/projects.md — §48(2).
type ManifestErrors struct {
	Path        string
	Diagnostics []ManifestError
}

func (failure *ManifestErrors) Error() string {
	if len(failure.Diagnostics) == 0 {
		return failure.Path + ": invalid Project manifest"
	}
	first := failure.Diagnostics[0]
	if first.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", failure.Path, first.Line, first.Message)
	}
	return failure.Path + ": " + first.Message
}

// LoadManifest reads once and resolves the project facts used by builds/tools.
// No cache hides subsequent edits; callers retain a snapshot for one operation
// and explicitly load another when the manifest changes.
// Rules: rules/projects/projects.md — §§43(1),49(1–3).
func LoadManifest(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	manifest, diagnostics := ParseManifest(path, string(data))
	if len(diagnostics) != 0 {
		return nil, &ManifestErrors{Path: path, Diagnostics: diagnostics}
	}
	return manifest, nil
}

// LoadManifestCompletingTarget is LoadManifest for `sec init <kind> <name>`:
// an existing partial `[target.<name>]` may still lack the fields init adds
// (projects.md §§ 39, 41), so only that Target's own S1299 problems are
// tolerated; every other manifest rule still applies.
func LoadManifestCompletingTarget(path, target string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	manifest, diagnostics := parseManifest(path, string(data), target)
	if len(diagnostics) != 0 {
		return nil, &ManifestErrors{Path: path, Diagnostics: diagnostics}
	}
	return manifest, nil
}
