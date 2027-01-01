package main

import (
	"os"
	"path/filepath"
	"sort"

	"sec/internal/sema"
)

// validateDiscoveredProjectManifests validates versions, identity, Targets,
// Variants, compiler options, Target sources and project boundaries before body analysis, deduplicating governing manifests.
// Source spans belong to sec.toml rather than the source that caused discovery.
// Rules: rules/projects/projects.md — §§5,7–11,17–22,26,36,48(1–3);
// rules/tooling/testing.md — §8.1.
func validateDiscoveredProjectManifests(sources []string) diagnosticSummary {
	return validateProjectManifests(sources, true)
}

// validateProjectManifests is validateDiscoveredProjectManifests; without
// configuration it leaves everything but versions and boundaries to the
// caller, as `sec init` completes a Target that is still incomplete.
// Rules: rules/projects/projects.md — §§39,41,48(1–3).
func validateProjectManifests(sources []string, configuration bool) diagnosticSummary {
	paths := map[string]bool{}
	for _, source := range sources {
		if source != "" {
			start := filepath.Dir(source)
			if info, err := os.Stat(source); err == nil && info.IsDir() {
				start = source
			}
			if path, found := findNearestProjectManifest(start); found {
				paths[path] = true
			}
		}
	}
	ordered := make([]string, 0, len(paths))
	for path := range paths {
		ordered = append(ordered, path)
	}
	sort.Strings(ordered)
	summary := diagnosticSummary{}
	boundarySeen := map[string]bool{}
	boundaryChecked := map[string]bool{}
	for _, path := range ordered {
		if !boundaryChecked[path] {
			boundaryChecked[path] = true
			for _, issue := range sema.ValidateProjectBoundary(path, nil) {
				boundaryChecked[issue.File] = true
				if issue.PreviousFile != "" {
					boundaryChecked[issue.PreviousFile] = true
				}
				if !boundarySeen[issue.File] {
					boundarySeen[issue.File] = true
					printSemaError(os.Stderr, issue)
					summary.Errors++
				}
			}
		}
		text, err := os.ReadFile(path)
		if err != nil {
			reportToolError("project", "%v", err)
			summary.Errors++
			continue
		}
		for _, issue := range sema.ValidateProjectVersion(path, string(text)) {
			printSemaError(os.Stderr, issue)
			summary.Errors++
		}
		if configuration {
			for _, issue := range sema.ValidateProjectConfiguration(path, string(text)) {
				printSemaError(os.Stderr, issue)
				summary.Errors++
			}
		}
		for _, issue := range sema.ValidateProjectTargetSources(path, string(text)) {
			printSemaError(os.Stderr, issue)
			summary.Errors++
		}
	}
	return summary
}
