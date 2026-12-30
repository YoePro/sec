package main

import (
	"sec/internal/ast"
	"sec/internal/compiler/planning"
	"sec/internal/layout"
	"sec/internal/platform/cbindingplan"
	"sec/internal/sema"
)

// cliPlanTarget names the Project Target of the plan being built; empty for
// commands that analyze a source for a bare target.
var cliPlanTarget string

// cliCBindingVariant names the Variant whose CompilationPlan is being
// analyzed. Empty means the command analyzes a source for a bare target;
// the plan then has the one Variant whose os/arch equal that target, if
// exactly one exists.
var cliCBindingVariant string

// cliPlanRequest names the plan of the running command to the shared plan
// resolution.
// Rules: rules/projects/projects.md — §§ 17, 19, 21.
func cliPlanRequest(sourceFiles []string, target CompilerTarget) planning.Request {
	request := planning.ForSources(sourceFiles, target)
	request.Target, request.Variant = cliPlanTarget, cliCBindingVariant
	request.BuildProfile, request.Invocation = cliBuildProfile, cliBuildInvocation
	request.CPU, request.Host = cliCPU, hostProcessor
	return request
}

// newPlanAnalyzer configures the analyzer for one plan. Every command that
// analyzes a program uses it, `sec test` included, so a source means the same
// in each. It reports the first part of the plan that has problems.
// Rules: rules/compiler/compiler_pipeline.md — § 26; rules/tooling/testing.md — § 26.
func newPlanAnalyzer(program *ast.Program, target CompilerTarget, definition TargetDefinition, sourceFiles []string, depth sema.AnalysisDepth) (*sema.Analyzer, []planning.Problem) {
	request := cliPlanRequest(sourceFiles, target)
	plan, problems := cliScalarPlan(request, definition)
	if len(problems) != 0 {
		return nil, problems
	}
	analyzer := sema.NewAnalyzerWithScalarPlanAndDepth(plan, depth)
	for _, problem := range request.Configure(analyzer, program) {
		if len(problems) == 0 || problem.Category == problems[0].Category {
			problems = append(problems, problem)
		}
	}
	if len(problems) != 0 {
		return nil, problems
	}
	return analyzer, nil
}

// cliScalarPlan resolves the scalar plan after activating the selected Target
// and Variant's external-contracts authorization (MD-045). An unresolved or
// ambiguous selected package is a configuration error (C1008/C1009), and so is
// a selected contract file that is not valid (C1005).
// Rules: rules/projects/projects.md — § 54(1)-(5); rules/platform/ffi.md — § 57.5.
func cliScalarPlan(request planning.Request, definition TargetDefinition) (layout.ResolvedScalarPlan, []planning.Problem) {
	var problems []planning.Problem
	if request.ManifestPath != "" && !cliContractInspection {
		_, untrusted := cbindingplan.ResolveContractTrust(request.Root(), request.Manifest, request.BuildProfile, request.Target, request.SelectedVariant(), request.Platform)
		for _, problem := range untrusted {
			problems = append(problems, planning.Problem{Category: "manifest", Message: problem.Error()})
		}
	}
	plan, rejected := request.ScalarPlan(definition.Definition)
	return plan, append(problems, rejected...)
}
