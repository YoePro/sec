package main

import (
	"fmt"
	"os"

	"sec/internal/project"
	"sec/internal/project/selection"
)

// selectProjectCommandSources adapts the active disk project to the same
// compiler catalog and selector resolver for test, check and analyse. Commands
// supply their source mode; none independently scans or guesses module names.
// Rules: rules/tooling/cli.md §§12.2-12.6; rules/projects/modules.md §§2,7.
func selectProjectCommandSources(target CompilerTarget, selectors selection.Request) ([]selection.Scope, error) {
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
	request := cliPlanRequest(nil, target)
	request.ManifestPath, request.Manifest = scope.Manifest, string(text)
	registry, err := request.ProjectSourceRegistry()
	if err != nil {
		return nil, err
	}
	return registry.Select(selectors)
}

// selectFrontendCommandInputs resolves explicit project scope before the usual
// frontend pipeline assembles complete modules and dependencies. Selected files
// remain the analysis-report scope; sibling diagnostics stay mandatory.
// Rules: rules/tooling/cli.md §§12.2.3,12.4,12.6;
// rules/compiler/compiler_pipeline.md §26; rules/tooling/cli.md §5.3.
func selectFrontendCommandInputs(inputs, modules, files []string, target CompilerTarget) ([]string, error) {
	if len(modules)+len(files) == 0 {
		return inputs, nil
	}
	if len(inputs) != 0 {
		return nil, fmt.Errorf("--module/--file cannot be combined with positional source inputs; use explicit selectors for project scope")
	}
	scopes, err := selectProjectCommandSources(target, selection.Request{Modules: modules, Files: files, ProductionOnly: true})
	if err != nil {
		return nil, err
	}
	selected := []string{}
	for _, scope := range scopes {
		selected = append(selected, scope.SelectedSources...)
	}
	return selected, nil
}

// projectSelectorValue rejects an absent selector before another option can be
// consumed as its value. Selector grammar and ownership remain in selection.
// Rules: rules/tooling/cli.md §§12.2.2-12.2.3,12.4,12.6.
func projectSelectorValue(args []string, index *int) (string, error) {
	option := args[*index]
	if *index+1 == len(args) || args[*index+1] == "" || args[*index+1][0] == '-' {
		return "", fmt.Errorf("%s requires a nonempty selector", option)
	}
	*index++
	return args[*index], nil
}
