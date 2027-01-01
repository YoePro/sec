package main

import (
	"fmt"
	"path/filepath"

	"sec/internal/project"
	"sec/internal/project/selection"
)

// testPlanContext identifies the declared configuration of one reported test
// compilation, independently of the test module's canonical source identity.
// Rules: rules/tooling/cli.md §12.5; rules/tooling/testing.md §§26,31.
type testPlanContext struct {
	Target   string `json:"target"`
	Variant  string `json:"variant"`
	Profile  string `json:"profile"`
	Platform string `json:"platform"`
}

// selectTestCommandPlans selects every declared Variant, or the requested
// subset, without substituting a host plan. Project validators and ordinary
// plan resolution retain ownership of option values, parameters and policies.
// Named Target default graph discovery remains an explicit unsupported boundary.
// Rules: rules/tooling/cli.md §§12.2.1,12.3.3,12.5;
// rules/projects/projects.md §§19-22,25.
func selectTestCommandPlans(command testCommand) ([]testCommand, error) {
	explicit := len(command.modules)+len(command.files) != 0
	if len(command.inputs) == 0 {
		if command.variant != "" || command.profile != "" {
			return nil, fmt.Errorf("--variant/--profile require a declared Target name")
		}
		return []testCommand{command}, nil
	}
	if !explicit && command.variant == "" && command.profile == "" {
		return []testCommand{command}, nil // existing legacy input diagnostics
	}
	if len(command.inputs) != 1 || !project.ValidProjectKey(command.inputs[0]) {
		return nil, fmt.Errorf("project selectors accept one declared Target name; positional source inputs cannot be mixed with --module/--file")
	}
	path, found := findNearestProjectManifest(".")
	if !found {
		return nil, fmt.Errorf("a named test Target requires an active Project manifest")
	}
	manifest, err := project.LoadManifest(path)
	if err != nil {
		return nil, err
	}
	var target project.Target
	for _, candidate := range manifest.Targets() {
		if candidate.Name == command.inputs[0] {
			target = candidate
			break
		}
	}
	if target.Source == "" {
		return nil, fmt.Errorf("unknown declared Target %q; use --module or --file for project source scope", command.inputs[0])
	}
	if !explicit {
		return nil, fmt.Errorf("named Target default production-graph test selection is not implemented yet; use %s with explicit --module or --file", target.Name)
	}
	doc, _ := project.ParseManifestDocument(manifest.Text())
	table, _ := doc.Table("target", target.Name)
	variants, _ := table["variants"].([]any) // validated by LoadManifest
	profile := command.profile
	if profile == "" {
		build, _ := doc.Table("build")
		profile, _ = build["profile"].(string)
	}
	var jobs []testCommand
	for _, value := range variants {
		name := value.(string)
		if command.variant != "" && name != command.variant {
			continue
		}
		variant, _ := doc.Table("variant", name)
		osName, _ := variant["os"].(string)
		arch, _ := variant["arch"].(string)
		platform, valid := parseCompilerTarget(osName + "-" + arch)
		if !valid {
			return nil, fmt.Errorf("Variant %s has an unsupported platform", name)
		}
		if command.targetSet && platform != command.target {
			continue
		}
		options, problems := project.ResolveBuildOptions(manifest.Text(), target.Name, name, profile)
		if len(problems) == 0 {
			problems = unsupportedBuildOptions(options, platform)
		}
		if len(problems) != 0 {
			return nil, fmt.Errorf("Target %s Variant %s profile %s: %v", target.Name, name, profile, problems[0])
		}
		job := command
		job.inputs = nil
		job.logicalTarget, job.variant, job.profile = target.Name, name, profile
		job.target, job.productionModule = platform, target.Source
		jobs = append(jobs, job)
	}
	if len(jobs) == 0 {
		return nil, fmt.Errorf("no declared Variant of Target %s matches the requested --variant/--target", target.Name)
	}
	return jobs, nil
}

// validateNamedTestProduction validates the named Target's own production
// graph even when explicit test scope is an unrelated integration module.
// Canonical catalog ownership and the existing production analyzer are reused;
// test-only declarations never satisfy production references.
// Rules: rules/tooling/cli.md §12.3.3; rules/tooling/testing.md §§25,26.2.
func validateNamedTestProduction(command testCommand) (*testModuleResult, error) {
	if command.logicalTarget == "" {
		return nil, nil
	}
	scopes, err := selectProjectCommandSources(command.target, selection.Request{Modules: []string{command.productionModule}, ProductionOnly: true})
	if err != nil {
		return nil, fmt.Errorf("Target %s production source: %w", command.logicalTarget, err)
	}
	if len(scopes) != 1 || len(scopes[0].SelectedSources) == 0 {
		return nil, fmt.Errorf("Target %s has no applicable production source", command.logicalTarget)
	}
	files := scopes[0].SelectedSources
	parsed, summary := parseSourceFileWithDiagnostics(files[0])
	diagnostics := summary.Errors
	if diagnostics != 0 {
		cliDiagnostics.parserDiagnostics(files[0], parsed.Diagnostics, parsed.Errors)
	} else {
		diagnostics = validateProductionGraph(parsed.Program, command.target)
	}
	if diagnostics == 0 {
		return nil, nil
	}
	identity := scopes[0].Instance.Identity
	return &testModuleResult{Module: command.logicalTarget + " production graph", ModuleIdentity: &identity,
		Directory: filepath.Dir(files[0]), Files: files, Diagnostics: diagnostics, Tests: []testResult{}}, nil
}

// testCommandContext projects only the configuration a named plan selected.
// Rules: rules/tooling/cli.md §12.5; rules/tooling/testing.md §31.2.
func testCommandContext(command testCommand) *testPlanContext {
	if command.logicalTarget == "" {
		return nil
	}
	return &testPlanContext{Target: command.logicalTarget, Variant: command.variant, Profile: command.profile, Platform: command.target.String()}
}
