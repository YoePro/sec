package main

import (
	"os"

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
		reportToolError("target", "%s", unsupportedTarget(target))
		summary.Errors++
		printDiagnosticSummary(summary)
		exitCLI(1)
	}
	analyzer, problems := newPlanAnalyzer(program, target, targetDefinition, sourceFiles, depth)
	for _, problem := range problems {
		reportPlanProblem(problem)
		summary.Errors++
	}
	if len(problems) > 0 {
		printDiagnosticSummary(summary)
		if problems[0].Category == "target" {
			exitCLI(1)
		}
		exitCLI(3)
	}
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

// deferSemaWarnings lets a command that filters and presents warnings itself
// (`sec analyse`, rules/tooling/cli.md § 5.4) take over successful-run warning
// output from the shared analysis pipeline.
var deferSemaWarnings bool
