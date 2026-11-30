package sema

import "sec/internal/ast"

// rejectUnimplementedExecutionContracts keeps the explicit contracts whose
// semantics are not implemented yet from being erased by the inferred-only
// model: unsupported bodiless declaration forms. Interface requirements have
// fixed contracts; clauses on body-bearing native functions,
// methods and lambdas are verified by verifyExecutionRequirementContracts;
// interface-member and function-type clauses are fixed contracts (§24A(7),(9)).
// Source selection has already run.
// Rules: rules/concurrency/cancellation.md — §24A(5)–(9);
// rules/compiler/compiler_pipeline.md — §32(2)–(4).
func (a *Analyzer) rejectUnimplementedExecutionContracts(program *ast.Program) bool {
	accepted := map[*ast.ExecutionRequirementClause]bool{}
	ast.Visit(program, func(node any) bool {
		switch declaration := node.(type) {
		case *ast.InterfaceDeclaration:
			for _, method := range declaration.Methods {
				if method != nil && method.ExecutionRequirements != nil {
					accepted[method.ExecutionRequirements] = true
				}
			}
		case *ast.TypeReference:
			if declaration.ExecutionRequirements != nil {
				accepted[declaration.ExecutionRequirements] = true
			}
		case *ast.FunctionDeclaration:
			if declaration.ExecutionRequirements != nil && declaration.Body != nil && !declaration.Extern {
				accepted[declaration.ExecutionRequirements] = true
			}
		case *ast.LambdaExpression:
			if declaration.ExecutionRequirements != nil && declaration.Body != nil {
				accepted[declaration.ExecutionRequirements] = true
			}
		}
		return true
	})
	found := false
	ast.Visit(program, func(node any) bool {
		clause, ok := node.(*ast.ExecutionRequirementClause)
		if !ok || clause.Invalid || accepted[clause] {
			return true
		}
		found = true
		a.reportCapabilityUnavailable(clause.Token,
			"The require clause is parsed and retained. Contracts on bodiless or foreign declarations (MD-138) are not implemented yet; a body-bearing function, method or lambda an interface member and a function type may already declare one.",
			"compiler capability unavailable: explicit execution requirements on this declaration form")
		return false
	})
	return found
}
