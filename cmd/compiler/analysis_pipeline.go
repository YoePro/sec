package main

import (
	"os"
	"path/filepath"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/sema"
)

// analyzeProgram validates project and target inputs, assembles modules and runs shared Sema.
// Rules: rules/projects/projects.md — §§8–11,48(1–3);
// rules/compiler/compiler_pipeline.md — §26 semantic validation boundary;
// rules/compiler/compiler_analysis.md — §62 analysis-depth modes.
func analyzeProgram(program *ast.Program, target CompilerTarget) {
	analyzeProgramWithSources(program, target, nil, diagnosticSummary{})
}

// analyzeProgramWithSources validates project and target inputs, assembles modules and runs shared Sema.
// Rules: rules/projects/projects.md — §§8–11,48(1–3);
// rules/compiler/compiler_pipeline.md — §26 semantic validation boundary;
// rules/compiler/compiler_analysis.md — §62 analysis-depth modes.
func analyzeProgramWithSources(program *ast.Program, target CompilerTarget, sourceFiles []string, summary diagnosticSummary) {
	_ = analyzeProgramWithSourcesRetained(program, target, sourceFiles, summary, true)
}

// analyzeProgramWithSourcesRetained validates project and target inputs, assembles modules and runs shared Sema.
// Rules: rules/projects/projects.md — §§8–11,48(1–3);
// rules/compiler/compiler_pipeline.md — §26 semantic validation boundary;
// rules/compiler/compiler_analysis.md — §62 analysis-depth modes.
func analyzeProgramWithSourcesRetained(program *ast.Program, target CompilerTarget, sourceFiles []string, summary diagnosticSummary, printSuccessSummary bool) *sema.Analyzer {
	return analyzeProgramWithSourcesAtDepth(program, target, sourceFiles, summary, printSuccessSummary, sema.AnalysisStandard)
}

// analyzeProgramWithSourcesAtDepth validates project and target inputs, assembles modules and runs shared Sema.
// Rules: rules/projects/projects.md — §§8–11,48(1–3);
// rules/compiler/compiler_pipeline.md — §26 semantic validation boundary;
// rules/compiler/compiler_analysis.md — §62 analysis-depth modes.
func analyzeProgramWithSourcesAtDepth(program *ast.Program, target CompilerTarget, sourceFiles []string, summary diagnosticSummary, printSuccessSummary bool, depth sema.AnalysisDepth) *sema.Analyzer {
	analyzer, _ := analyzeProgramWithSourcesForReport(program, target, sourceFiles, summary, printSuccessSummary, depth, false)
	return analyzer
}

// analyzeProgramWithSourcesForReport retains rejected Sema facts only for an
// analysis report. Source/project/target validation still blocks analysis;
// callers must report every retained error and reject the command accordingly.
// Rules: rules/compiler/compiler_pipeline.md §26; rules/tooling/lsp.md — Interface conformance code lens;
// rules/tooling/cli.md §§5–6.
func analyzeProgramWithSourcesForReport(program *ast.Program, target CompilerTarget, sourceFiles []string, summary diagnosticSummary, printSuccessSummary bool, depth sema.AnalysisDepth, retainErrors bool) (*sema.Analyzer, []sema.Error) {
	versions := validateDiscoveredProjectManifests(sourceFiles)
	if versions.Errors > 0 {
		summary.Errors += versions.Errors
		printDiagnosticSummary(summary)
		exitCLI(3)
	}
	siblings := assembleCLIModuleSources(program, target)
	summary.Errors += siblings.Errors
	summary.Warnings += siblings.Warnings
	if siblings.Errors > 0 {
		printDiagnosticSummary(summary)
		exitCLI(2)
	}
	if err := validateProgramTarget(program, target); err != nil {
		reportToolError("target", "%s", err)
		summary.Errors++
		printDiagnosticSummary(summary)
		exitCLI(1)
	}

	resolveCoreLibraryWithSources(program, sourceFiles)
	resolveStdlibImportsWithSources(program, target, sourceFiles)

	targetDefinition, ok := findTargetDefinition(target)
	if !ok {
		reportToolError("target", "unsupported target %s", target.String())
		summary.Errors++
		printDiagnosticSummary(summary)
		exitCLI(1)
	}
	scalarPlan, err := targetDefinition.scalarPlan()
	if err != nil {
		reportToolError("target", "%s", err)
		summary.Errors++
		printDiagnosticSummary(summary)
		exitCLI(1)
	}
	// MD-021 § 8.6(5): the Variant's C binding environment is resolved and
	// frozen before declaration collection.
	// MD-139: profile and allocation selections are validated before analysis.
	profile, selectionProblems := resolveCLIPlanProfile(sourceFiles, target, targetDefinition.Definition)
	for _, problem := range selectionProblems {
		reportToolError("manifest", "%s", problem)
		summary.Errors++
	}
	if len(selectionProblems) > 0 {
		printDiagnosticSummary(summary)
		exitCLI(3)
	}
	scalarPlan.BoundedMemory = profile.BoundedMemory
	analyzer := sema.NewAnalyzerWithScalarPlanAndDepth(scalarPlan, depth)
	if _, variant, ok := cliPlanVariant(sourceFiles, target); ok {
		analyzer.SetPlanVariant(cliPlanTarget, variant)
	}
	bindingPlan, bindingProblems := resolveCLICBindingPlan(sourceFiles, target)
	for _, problem := range bindingProblems {
		reportToolError("c-bindings", "%s", problem)
		summary.Errors++
	}
	if len(bindingProblems) > 0 {
		printDiagnosticSummary(summary)
		exitCLI(3)
	}
	if problems := applyCLICBindingPlan(bindingPlan, program, analyzer); len(problems) > 0 {
		for _, problem := range problems {
			reportToolError("c-bindings", "%s", problem)
			summary.Errors++
		}
		printDiagnosticSummary(summary)
		exitCLI(3)
	}
	// MD-143 § 113B: BuildInfo.Current() reads the plan's frozen metadata.
	if snapshot := cliBuildInfo(sourceFiles, target); snapshot != nil {
		analyzer.SetBuildInfo(*snapshot)
	}
	analyzer.SetHardwareModuleContext(cliHardwareModuleContext(program, target, sourceFiles))
	analyzer.SetDiagnosticRules(projectDiagnosticRules(sourceFiles))
	// Requested sources receive optional analysis before imported core bodies.
	// Rules: rules/analysis/pitfall_analysis.md — "Interactive analysis";
	// rules/compiler/compiler_analysis.md — §15.
	analyzer.SetPitfallSourcePriority(sourceFiles)
	// The owning Target's kind is known before analysis, so a library
	// Target never acquires a program-entry root (initialization.md § 26).
	if len(sourceFiles) > 0 {
		analyzer.SetProgramTargetKind(buildTargetKind(sourceFiles[0]))
	}
	// attributes.md § 13: @target and @when select active source from the
	// plan's target identity and the manifest's typed parameters.
	selection, parameterProblems := cliSourceSelection(target, sourceFiles)
	for _, problem := range parameterProblems {
		reportToolError("manifest", "%s", problem)
		summary.Errors++
	}
	if len(parameterProblems) > 0 {
		printDiagnosticSummary(summary)
		exitCLI(3)
	}
	analyzer.SetSourceSelection(selection)
	errors := analyzer.Analyze(program)
	if retainErrors {
		onlyConformance := true
		for _, err := range errors {
			if err.ID != diagnostics.InterfaceMemberMissing && err.ID != diagnostics.InterfaceMemberIncompatible {
				onlyConformance = false
			}
		}
		if onlyConformance {
			return analyzer, errors
		}
	}
	// `sec analyse` prints its warnings itself after resolving its analysis
	// selection and function focus; on rejection every warning is shown here.
	if !deferSemaWarnings || len(errors) > 0 {
		printSemaWarnings(analyzer)
	}
	for _, warning := range append(analyzer.Warnings(), analyzer.UnsafeAdvisories()...) {
		if warning.Severity == diagnostics.SeverityInformation {
			summary.Information++
		} else {
			summary.Warnings++
		}
	}
	if len(errors) > 0 {
		for _, err := range errors {
			printSemaError(os.Stderr, err)
		}
		summary.Errors += len(errors)
		printDiagnosticSummary(summary)
		exitCLI(3)
	}
	if printSuccessSummary {
		printDiagnosticSummary(summary)
	}
	return analyzer, nil
}

// projectDiagnosticRules reads the `[diagnostics.rules]` policy of the
// project governing the first source, so a configurable diagnostic such as
// A2005 can be disabled or promoted (rules/tooling/diagnostics.md § 18).
// Without a manifest the registered defaults apply.
func projectDiagnosticRules(sourceFiles []string) diagnostics.RulePolicy {
	if len(sourceFiles) == 0 {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(findProjectRoot(sourceFiles[0]), ".sec", "sec.toml"))
	if err != nil {
		return nil
	}
	return diagnostics.ParseRulePolicy(string(data))
}

// deferSemaWarnings lets a command that filters and presents warnings itself
// (`sec analyse`, rules/tooling/cli.md § 5.4) take over successful-run warning
// output from the shared analysis pipeline.
var deferSemaWarnings bool
