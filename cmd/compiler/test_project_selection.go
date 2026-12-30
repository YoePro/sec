package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sec/internal/project"
	"sec/internal/project/selection"
)

// selectTestCommandSources resolves explicit project scope through the shared
// compiler catalog/resolver. Existing input/default discovery remains the
// compatibility path until named Target and positional migration are complete.
// Rules: rules/tooling/cli.md §§12.2-12.6; rules/tooling/testing.md §§28.3-28.7.
func selectTestCommandSources(command testCommand) ([]testSourceGroup, error) {
	if len(command.modules)+len(command.files) == 0 {
		if err := rejectUnimplementedProjectTestTarget(command.inputs); err != nil {
			return nil, err
		}
		return selectTestSourceGroups(command.inputs)
	}
	if len(command.inputs) != 0 {
		return nil, fmt.Errorf("project --module/--file scope cannot be combined with legacy positional inputs; named Target test execution is not implemented yet")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	scope, err := project.DiscoverSourceScope(cwd)
	if err != nil {
		return nil, err
	}
	if scope.Manifest == "" {
		return nil, fmt.Errorf("--module/--file require an active project (.sec/sec.toml)")
	}
	text, err := os.ReadFile(scope.Manifest)
	if err != nil {
		return nil, err
	}
	request := cliPlanRequest(nil, command.target)
	request.ManifestPath, request.Manifest = scope.Manifest, string(text)
	registry, err := request.ProjectSourceRegistry()
	if err != nil {
		return nil, err
	}
	selected, err := registry.Select(selection.Request{Modules: command.modules, Files: command.files, TestsOnly: true})
	if err != nil {
		return nil, err
	}
	groups := []testSourceGroup{}
	for _, module := range selected {
		if len(module.SelectedSources) == 0 {
			continue
		}
		group := testSourceGroup{dir: filepath.Dir(module.SelectedSources[0]), files: module.SelectedSources}
		identity := module.Instance.Identity
		group.identity = &identity
		// Compile every applicable test source so selected tests retain helpers
		// and support declarations from other files of their semantic module.
		for _, source := range module.ModuleSources {
			if strings.HasSuffix(source, "_test.sec") {
				group.moduleTests = append(group.moduleTests, source)
			}
		}
		groups = append(groups, group)
	}
	return groups, nil
}

// rejectUnimplementedProjectTestTarget keeps a declared logical Target from
// falling back to a same-named physical directory. Existing manifest validators
// retain ownership of malformed/unavailable project contexts on legacy inputs.
// Rules: rules/tooling/cli.md §§12.2.1,12.5-12.6.
func rejectUnimplementedProjectTestTarget(inputs []string) error {
	if len(inputs) == 0 {
		return nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	scope, err := project.DiscoverSourceScope(cwd)
	if err != nil || scope.Manifest == "" {
		return nil
	}
	manifest, err := project.LoadManifest(scope.Manifest)
	if err != nil {
		return nil
	}
	for _, target := range manifest.Targets() {
		for _, input := range inputs {
			if input == target.Name {
				return fmt.Errorf("named Target test execution for %q is not implemented yet; use --module or --file for explicit project scope", input)
			}
		}
	}
	return nil
}
