package sema

import "sec/internal/ast"

// runSemanticAnalysisPipeline makes producer/consumer dependencies explicit
// after foundational declaration/conformance resolution. Body analysis owns
// local ownership, borrowing, escape, capture and call facts; existing summary
// solvers retain their domains and widening rules inside coordinated passes.
// Rules: rules/compiler/compiler_analysis.md — §§9–10, §14;
// rules/analysis/parameter_usage_analysis.md — "Calls propagate demand";
// rules/analysis/pitfall_analysis.md — "Semantic recognition, not syntax matching".
func (a *Analyzer) runSemanticAnalysisPipeline(program *ast.Program) {
	passes := a.semanticAnalysisPasses(program)
	for i := range passes {
		run := passes[i].run
		passes[i].run = func() analysisStepResult {
			a.checkAnalysisCancellation()
			result := run()
			a.checkAnalysisCancellation()
			return result
		}
	}
	records, err := runAnalysisSchedule(passes, []string{"declaration-facts"})
	if err != nil {
		// This graph is compiler configuration, not user source. An invalid
		// graph must never silently produce a partially analyzed program.
		panic(err)
	}
	a.analysisSchedule = records
}

// semanticAnalysisPasses declares the one production producer/consumer graph.
// Declaration facts are the external seed; registrations are descriptions rather
// than an execution list. The scheduler validates the whole graph and determines
// the order, including coordinated fixed-point producers and late validators.
// Rules: rules/compiler/compiler_analysis.md §§9–10,14; compiler_pipeline.md §27.
func (a *Analyzer) semanticAnalysisPasses(program *ast.Program) []analysisPass {
	once := func(run func()) func() analysisStepResult {
		return func() analysisStepResult {
			run()
			return analysisStepResult{Iterations: 1, Converged: true}
		}
	}
	return []analysisPass{
		{id: "reference-summaries", dependencies: []string{"declaration-facts"}, priority: 10,
			run: func() analysisStepResult { return a.inferFunctionReferenceSummaries(program) }},
		{id: "module-bodies", dependencies: []string{"reference-summaries"}, priority: 20,
			run: once(func() { a.analyzeModuleBodies(program) })},
		{id: "callable-bodies", dependencies: []string{"module-bodies", "reference-summaries"}, priority: 30,
			run: once(func() {
				a.analyzeFunctionBodies(program)
				a.analyzeImplBodies(program)
				a.linkGeneratedFieldCleanup()
				a.analyzeTestBodies(program)
				a.linkFunctionValueCalls()
				a.linkOwnedCleanupEffects()
				a.validateLengthIndexBounds(program)
			})},
		{id: "string-materializations", dependencies: []string{"callable-bodies"}, priority: 40,
			run: once(func() {
				a.reportStringMaterializations()
				a.reportSetLiteralConstructions()
				a.reportCollectionGrowthWithoutContext()
				a.reportCheckedConversions()
				a.rejectNonConvergingSpecializations()
				a.validateArenaGenericRequirements()
				a.validateGenericEmptyFields()
				a.validateRawAccessGenericRequirements()
				a.validateOwnerGenericRequirements()
				a.linkGenericSpecializations()
				a.validateForeignCallbackContexts()
				a.validateStructuralCalls()
			})},
		{id: "static-write-calls", dependencies: []string{"callable-bodies", "string-materializations"}, priority: 45,
			run: once(a.reportCalleeStaticWriteConflicts)},
		{id: "ownership-bookkeeping", dependencies: []string{"callable-bodies", "string-materializations"}, priority: 46,
			run: once(a.rejectForbiddenOwnershipBookkeeping)},
		{id: "no-panic", dependencies: []string{"callable-bodies", "string-materializations"}, priority: 50,
			run: once(func() { a.validateNoPanicGuarantees(program) })},
		{id: "no-alloc", dependencies: []string{"callable-bodies", "string-materializations"}, priority: 60,
			run: once(func() {
				a.validateNoAllocGuarantees(program)
				a.validateInterruptAllocationCoverage(program)
				a.validateNoAllocTargetRoots(program)
			})},
		{id: "no-block", dependencies: []string{"callable-bodies", "string-materializations"}, priority: 70,
			run: once(func() {
				a.validateNoBlockGuarantees(program)
				a.validateAsmClaims()
			})},
		{id: "interface-effect-guarantees", dependencies: []string{"callable-bodies", "no-panic", "no-alloc", "no-block"}, priority: 70,
			run: once(a.validateInterfaceEffectGuarantees)},
		{id: "named-function-type-effects", dependencies: []string{"callable-bodies", "no-panic", "no-alloc", "no-block"}, priority: 70,
			run: once(a.validateNamedFunctionTypeIntroductions)},
		{id: "execution-context", dependencies: []string{"callable-bodies", "string-materializations"}, priority: 71,
			run: once(func() {
				a.verifyExecutionRequirementContracts(program)
				a.validateExecutionContextRequirements()
			})},
		{id: "atomic-capability", dependencies: []string{"callable-bodies"}, priority: 72,
			run: once(func() { a.resolveAtomicCapabilities(program) })},
		{id: "wall-clock-capability", dependencies: []string{"callable-bodies"}, priority: 72,
			run: once(a.validateWallClockCapability)},
		{id: "arena-demand-report", dependencies: []string{"callable-bodies"}, priority: 73,
			run: once(func() { a.collectArenaDemandReports(program) })},
		{id: "parameter-demand", dependencies: []string{"callable-bodies", "no-panic", "no-alloc", "no-block"}, priority: 80,
			run: func() analysisStepResult {
				a.parameterUsageAnalysis = buildParameterUsageAnalysis(program, a)
				iterations, converged := a.parameterUsageAnalysis.InterproceduralStatus()
				return analysisStepResult{Iterations: iterations, Converged: converged, Widened: !converged}
			}},
		{id: "parameter-advice", dependencies: []string{"parameter-demand"}, priority: 90,
			run: once(a.emitLargeValueParameterAdvisories)},
		{id: "pitfalls", dependencies: []string{"callable-bodies", "no-panic", "no-alloc", "no-block", "parameter-demand", "parameter-advice"}, priority: 100,
			run: once(func() { a.pitfallAnalysis = buildPitfallAnalysis(program, a) })},
	}
}

// analyzeModuleBodies resets transient reference-inference facts before the
// final semantic traversal and checks allowed module-level statements.
// Rules: rules/compiler/compiler_analysis.md — §10(2,5);
// rules/projects/modules.md — "Module declaration".
func (a *Analyzer) analyzeModuleBodies(program *ast.Program) {
	a.expressionTypes = a.associatedInitializerTypes(program)
	a.expressionReferenceOrigins = map[ast.Expression]localReferenceOrigin{}
	a.spreadReferents = map[*ast.SpreadExpression]ast.Expression{}
	a.withProgramModules(importedModulesFirst(program), func(stmt ast.Statement) {
		switch stmt.(type) {
		case *ast.CAliasDeclaration, *ast.TargetDirective, *ast.TargetGroup, *ast.TypeDeclStatement, *ast.UnitDeclStatement, *ast.EnumDeclaration, *ast.InterfaceDeclaration, *ast.ImplStatement, *ast.FunctionDeclaration, *ast.TestDeclaration, *ast.HardwareDeclaration:
			// Hardware fact declarations are metadata, validated with the
			// hardware facts (MD-111 § 8(4)); they never execute.
			return
		}
		if !isAllowedModuleStatement(stmt) {
			a.addTopLevelStatementError(stmt)
			return
		}
		a.analyzeModuleStatement(stmt)
	})
}

// associatedInitializerTypes keeps the resolved types of the initializers of
// static impl members. They are checked before the bodies and are not analyzed
// again, while compile-time execution still reads them.
// Rules: rules/declarations/static.md — § 15;
// rules/compiler/compile_time_evaluation.md — § 9.
func (a *Analyzer) associatedInitializerTypes(program *ast.Program) map[ast.Expression]Type {
	kept := map[ast.Expression]Type{}
	a.withProgramModules(program, func(stmt ast.Statement) {
		impl, ok := stmt.(*ast.ImplStatement)
		if !ok || impl == nil {
			return
		}
		for _, member := range impl.Members {
			let, ok := member.(*ast.LetStatement)
			if !ok || let == nil || !let.Static || let.Value == nil {
				continue
			}
			visitStatementExpressions(let, func(expression ast.Expression) {
				if typ, known := a.expressionTypes[expression]; known {
					kept[expression] = typ
				}
			})
		}
	})
	return kept
}
