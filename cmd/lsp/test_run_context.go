package main

import (
	"fmt"
	"path/filepath"

	"sec/internal/compiler/planning"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
	"sec/internal/project/selection"
	"sec/internal/testexec"
)

// testRunSelections prepares Run metadata once for the exact compiler request.
// CLI scope is admitted by the same disk-backed catalog, so unsaved/new sources
// or manifests that are not representable there stay explicitly unavailable.
// The editor may save sources and rediscover; it never runs a different plan.
// Rules: rules/tooling/cli.md §§12.2-12.7; rules/tooling/testing.md §§26,35,39.
func testRunSelections(request planning.Request) func(testDiscoverySelection) testDiscoverySelection {
	var registry *selection.Registry
	reason, profile, productionSource := "", request.BuildProfile, ""
	definition, known := platformtarget.Find(request.Platform)
	if !known {
		reason = "the compiler target is not registered"
	} else if plan, problems := request.ScalarPlan(definition); len(problems) != 0 {
		reason = problems[0].Message
	} else if err := testexec.NativePlanAvailability(plan); err != nil {
		reason = err.Error()
	}
	if reason == "" {
		options, problems := project.ResolveBuildOptions(request.Manifest, request.Target, request.SelectedVariant(), profile)
		if len(problems) == 0 {
			problems = planning.UnsupportedBuildOptions(options, request.Platform)
		}
		if len(problems) != 0 {
			reason = problems[0].Error()
		}
	}
	if request.ManifestPath != "" {
		if doc, err := project.ParseManifestDocument(request.Manifest); err == nil {
			if profile == "" {
				build, _ := doc.Table("build")
				profile, _ = build["profile"].(string)
			}
			if request.Target != "" {
				target, _ := doc.Table("target", request.Target)
				productionSource, _ = target["source"].(string)
				variants, _ := target["variants"].([]any)
				found := false
				for _, variant := range variants {
					if variant == request.Variant {
						found = true
					}
				}
				if !found {
					reason = "the selected logical Target/Variant is no longer declared; select a current plan"
				}
			}
		}
		if reason == "" {
			var err error
			registry, err = request.ProjectSourceRegistry()
			if err != nil {
				reason = fmt.Sprintf("save project sources and rediscover tests: %v", err)
			} else if request.Target != "" {
				production, err := registry.Select(selection.Request{Modules: []string{productionSource}, ProductionOnly: true})
				if err != nil || len(production) != 1 || len(production[0].SelectedSources) == 0 {
					reason = fmt.Sprintf("the selected Target production scope is unavailable to sec test: %v", err)
				}
			}
		}
	}
	return func(selected testDiscoverySelection) testDiscoverySelection {
		if request.Target != "" {
			selected.Profile = profile
		}
		selected.unavailable = reason
		if request.ManifestPath == "" {
			return selected
		}
		selected.ProjectRoot = request.Root()
		for _, file := range selected.Files {
			relative, err := filepath.Rel(request.Root(), file)
			if err != nil {
				selected.unavailable = err.Error()
				return selected
			}
			selected.ProjectFiles = append(selected.ProjectFiles, filepath.ToSlash(relative))
		}
		if registry != nil {
			if _, err := registry.Select(selection.Request{Files: selected.ProjectFiles, TestsOnly: true}); err != nil {
				selected.unavailable = fmt.Sprintf("save project sources and rediscover tests: %v", err)
			}
		}
		return selected
	}
}
