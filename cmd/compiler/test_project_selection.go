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
// compiler catalog/resolver, including the production modules already selected
// for a named Target default. Positional filesystem inputs keep their separate
// compatibility path until migration is complete.
// Rules: rules/tooling/cli.md §§12.2-12.6; rules/tooling/testing.md §§28.3-28.7.
func selectTestCommandSources(command testCommand) ([]testSourceGroup, error) {
	if len(command.modules)+len(command.files) == 0 {
		if err := rejectMixedNamedTestInputs(command.inputs); err != nil {
			return nil, err
		}
		return selectTestSourceGroups(command.inputs)
	}
	if len(command.inputs) != 0 {
		return nil, fmt.Errorf("project --module/--file scope cannot be combined with legacy positional inputs; use one declared Target name for plan context")
	}
	selected, err := selectProjectCommandSources(command.target, selection.Request{Modules: command.modules, Files: command.files, TestsOnly: true})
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

// rejectMixedNamedTestInputs keeps a logical Target in mixed legacy inputs from
// falling back to a same-named directory. Single named Targets were resolved by
// selectTestCommandPlans before source selection.
// Rules: rules/tooling/cli.md §§12.2.1,12.5-12.6.
func rejectMixedNamedTestInputs(inputs []string) error {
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
				return fmt.Errorf("named test Target %q cannot be mixed with positional source inputs; use one Target name and optional --module or --file scope", input)
			}
		}
	}
	return nil
}
