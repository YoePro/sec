package sema

import (
	"reflect"

	"sec/internal/ast"
)

// arenaDemandParameter keys a query-local bound by canonical declaration and
// parameter domain, never spelling or caller argument names.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §81.
type arenaDemandParameter struct {
	Declaration sourceTokenKey
	Domain      string
}

// indexArenaDemandBodies retains final source bodies by resolved declaration
// identity before any caller is summarized, making source order irrelevant.
// Generic templates are indexed but never treated as concrete demand proofs.
// Missing source bodies and foreign contracts remain unavailable.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§77–81,130;
// rules/compiler/compiler_analysis.md — §14.
func (a *Analyzer) indexArenaDemandBodies(program *ast.Program) {
	a.arenaDemandBodies = map[sourceTokenKey]*ast.FunctionDeclaration{}
	a.withProgramModules(program, func(statement ast.Statement) {
		add := func(fn *ast.FunctionDeclaration) {
			if fn != nil && fn.Name != nil && fn.Body != nil && !fn.Extern {
				a.arenaDemandBodies[sourceTokenLocation(fn.Name.Token)] = fn
			}
		}
		switch node := statement.(type) {
		case *ast.FunctionDeclaration:
			add(node)
		case *ast.ImplStatement:
			if !a.validImplStatements[node] {
				return
			}
			for _, member := range node.Members {
				if fn, ok := member.(*ast.FunctionDeclaration); ok {
					add(fn)
				}
			}
		}
	})
}

// closedArenaCallDemand bounds a closed helper's allocations on the parameter
// domains supplied by this call, using recorded bindings and operation plans.
// Every Reset is ignored for charging: the sum across windows is a safe upper
// bound even when a Reset is conditional; it never grants caller storage reuse.
// Multiple parameters aliasing this Arena are charged separately, conservatively.
// This query performs no inference, domain allocation or argument substitution.
// Unknown counts, loops, nested/open calls and recursive targets remain unknown
// or unbounded through the existing demand walker and call graph.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§79–81;
// rules/memory/arena.md — §§16,38,68,114.
func (w arenaDemandWalker) closedArenaCallDemand(call *ast.CallExpression, resolved ResolvedCall, domain string) (arenaDemand, bool) {
	fn := resolved.Function
	declaration := w.analyzer.arenaDemandBodies[sourceTokenLocation(fn.Token)]
	if declaration == nil || len(fn.GenericParameters) != 0 || fn.InstantiationIdentity != "" || resolved.Arguments != nil || len(call.Arguments) != len(declaration.Parameters) {
		return arenaDemand{}, false
	}
	key := sourceTokenLocation(fn.Token)
	if w.visiting[key] {
		return demandUnbounded("recursion through " + fn.Name), true
	}
	visiting := make(map[sourceTokenKey]bool, len(w.visiting)+1)
	for key, active := range w.visiting {
		visiting[key] = active
	}
	visiting[key] = true
	if w.calleeBounds == nil {
		w.calleeBounds = map[arenaDemandParameter]arenaDemand{}
	}
	child := arenaDemandWalker{analyzer: w.analyzer, ignoreResets: true, visiting: visiting, inLambda: map[*ast.CallExpression]bool{}, calleeBounds: w.calleeBounds}
	walkASTValue(reflect.ValueOf(declaration.Body), func(value any) {
		if lambda, ok := value.(*ast.LambdaExpression); ok {
			walkASTValue(reflect.ValueOf(lambda), func(value any) {
				if call, ok := value.(*ast.CallExpression); ok {
					child.inLambda[call] = true
				}
			})
		}
	})
	total, matched := demandZero(), false
	for index, argument := range call.Arguments {
		if arenaArgumentDomain(w.analyzer.expressionTypes[argument]) != domain {
			continue
		}
		parameter := declaration.Parameters[index]
		binding, found := w.analyzer.ResolvedBindingOf(parameter.Name)
		if !found || !isArenaReferenceType(binding.Type) {
			return arenaDemand{}, false
		}
		parameterDomain := binding.Type.ArenaDomainID
		if parameterDomain == "" {
			parameterDomain = arenaArgumentDomain(binding.Type)
		}
		if parameterDomain == "" {
			return arenaDemand{}, false
		}
		cacheKey := arenaDemandParameter{Declaration: key, Domain: parameterDomain}
		bound, cached := w.calleeBounds[cacheKey]
		if !cached {
			state := child.block(declaration.Body, parameterDomain, zeroDemandState())
			bound = demandMax(state.peak, state.cur)
			w.calleeBounds[cacheKey] = bound
		}
		total = demandSum(total, bound)
		matched = true
	}
	return total, matched
}
