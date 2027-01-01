package main

import (
	"sec/internal/sema"
	"sec/internal/testexec"
)

// runTestCommandPlan compiles and executes exactly one selected test plan.
// Named project context stays active through source selection, analysis, native
// lowering and linking, and is restored before the next plan or command.
// Rules: rules/tooling/cli.md §12.5; rules/tooling/testing.md §§26,28-31.
func runTestCommandPlan(command testCommand) (testRunReport, int) {
	previousTarget, previousVariant, previousProfile := cliPlanTarget, cliCBindingVariant, cliBuildProfile
	previousInvocation := cliBuildInvocation
	defer func() {
		cliPlanTarget, cliCBindingVariant, cliBuildProfile = previousTarget, previousVariant, previousProfile
		cliBuildInvocation = previousInvocation
	}()
	if command.logicalTarget != "" {
		cliPlanTarget, cliCBindingVariant, cliBuildProfile = command.logicalTarget, command.variant, command.profile
		cliBuildInvocation = nil // tests read stored version metadata; they are not a build
	}
	// § 26.1: sec test builds a TestCompilationPlan, not a production build.
	previousMode := cliCompilationMode
	cliCompilationMode = sema.CompilationTest
	defer func() { cliCompilationMode = previousMode }()
	if rejected, modules, err := validateNamedTestProduction(command); err != nil {
		reportToolError("test", "%v", err)
		return testRunReport{}, 1
	} else if rejected != nil {
		return testRunReport{Modules: []testModuleResult{*rejected}}, 0
	} else if command.logicalTarget != "" && len(command.modules)+len(command.files) == 0 {
		command.modules = modules
	}
	groups, err := selectTestCommandSources(command)
	if err != nil {
		reportToolError("test", "%v", err)
		return testRunReport{}, 1
	}
	versionSources := append([]string(nil), command.inputs...)
	if len(versionSources) == 0 {
		versionSources = append(versionSources, ".")
	}
	for _, group := range groups {
		versionSources = append(versionSources, group.dir)
	}
	if versions := validateDiscoveredProjectManifests(versionSources); versions.Errors > 0 {
		printDiagnosticSummary(versions)
		return testRunReport{}, testExitCompilationFailure
	}
	report := testRunReport{}
	if command.run != nil {
		report.Filter = command.run.String()
	}
	// § 26.3: every compiled test module of the run joins one plan and one
	// harness artifact; fail-fast and TestIds span the whole plan.
	units := make([]testPlanUnit, len(groups))
	var base uint32
	for index, group := range groups {
		var result testModuleResult
		result, units[index] = compileTestGroup(group, command, &report)
		units[index].base = base
		if units[index].analyzer != nil {
			base += uint32(len(units[index].analyzer.ResolvedTests()))
		}
		report.Modules = append(report.Modules, result)
	}
	var executions []testexec.Execution
	if !command.list {
		executions = executeTestPlan(units, command)
	}
	for index := range report.Modules {
		var execution testexec.Execution
		if executions != nil {
			execution = executions[index]
		}
		completeTestGroup(&report.Modules[index], units[index], execution, command)
	}
	return report, 0
}
