package sema

import (
	"reflect"
	"slices"
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// staticDeclaration is the frontend dependency node required by
// rules/declarations/static.md, sections 15-16.
type staticDeclaration struct {
	name  string
	owner string
	token lexer.Token
	value ast.Expression
}

// predeclareModuleStaticStorage makes explicitly typed module storage visible
// independently of source-file discovery order (static.md, sections 3 and 16).
func (a *Analyzer) predeclareModuleStaticStorage(program *ast.Program) {
	a.withProgramModules(program, func(statement ast.Statement) {
		var declarations []*ast.LetStatement
		switch statement := statement.(type) {
		case *ast.LetStatement:
			declarations = []*ast.LetStatement{statement}
		case *ast.LetGroupStatement:
			declarations = statement.Lets
		case *ast.ImplStatement:
			a.predeclareAssociatedStatics(statement)
			return
		default:
			return
		}
		for _, declaration := range declarations {
			if declaration == nil || declaration.Name == nil || declaration.Type == nil {
				continue
			}
			// What the written type reports is reported where the storage is
			// declared, not here.
			reported, warned := len(a.errors), len(a.warnings)
			typ, ok := a.resolveType(declaration.Type)
			failed := slices.ContainsFunc(a.errors[reported:], func(err Error) bool { return err.Severity == diagnostics.SeverityError })
			a.dropErrorsFrom(reported)
			a.warnings = a.warnings[:warned]
			if !ok || failed {
				continue
			}
			a.withModuleVariableLayer(func() {
				if a.defineSymbol(declaration.Name.Value, typ, declaration.Mutable, declaration.Name.Token) {
					a.predeclaredStatic[sourceTokenLocation(declaration.Name.Token)] = true
				}
			})
		}
	})
}

// predeclareAssociatedStatics makes the explicitly typed static storage of an
// impl visible before any initializer reads it, whichever comes first in the
// source. A generic owner's storage has its template type, which each concrete
// instance substitutes.
// Rules: rules/declarations/static.md — §§ 6, 14, 16.
func (a *Analyzer) predeclareAssociatedStatics(impl *ast.ImplStatement) {
	if impl == nil || impl.Target == nil {
		return
	}
	for _, member := range impl.Members {
		let, ok := member.(*ast.LetStatement)
		if !ok || !let.Static || let.Name == nil || let.Type == nil {
			continue
		}
		name := impl.Target.Name + "." + let.Name.Value
		if _, exists := a.symbols.lookup(name); exists {
			continue
		}
		var typ Type
		// The declaration itself reports a type that does not resolve.
		errorsBefore := len(a.errors)
		scoped := a.inImplOwnerScope(impl, func() {
			a.withImplTarget(impl.Target.Name, func() {
				_, known := a.types[a.resolveTypeName(let.Type.Name)]
				if _, parameter := a.genericTypes[let.Type.Name]; known || parameter {
					typ, ok = a.resolveType(let.Type)
				} else {
					ok = false
				}
			})
		})
		a.dropErrorsFrom(errorsBefore)
		if !scoped || !ok {
			continue
		}
		symbol := Symbol{Name: name, Type: typ, Mutable: let.Mutable, Token: let.Name.Token, Storage: StorageOriginStatic, Local: false}
		a.symbols.set(name, symbol)
		if a.predeclaredAssociated == nil {
			a.predeclaredAssociated = map[string]lexer.Token{}
		}
		a.predeclaredAssociated[name] = let.Name.Token
	}
}

// withdrawRejectedStatics removes the predeclared names of impl members that
// registration rejected, such as one in a foreign impl or in conflict with a
// field, so nothing can read them.
// Rules: rules/declarations/static.md — §§ 6, 13.
func (a *Analyzer) withdrawRejectedStatics() {
	for name := range a.predeclaredAssociated {
		a.symbols.del(name)
	}
	a.predeclaredAssociated = nil
}

func (a *Analyzer) validateStaticInitialization(program *ast.Program) {
	if program == nil {
		return
	}
	declarations := map[string]staticDeclaration{}
	a.collectFunctionStaticHolders(program)
	for _, statement := range program.Statements {
		switch statement := statement.(type) {
		case *ast.LetStatement:
			if statement == nil {
				continue
			}
			a.addStaticDeclaration(declarations, "", statement, true)
		case *ast.LetGroupStatement:
			if statement == nil {
				continue
			}
			for _, declaration := range statement.Lets {
				a.addStaticDeclaration(declarations, "", declaration, true)
			}
		case *ast.ImplStatement:
			if statement == nil || statement.Target == nil {
				continue
			}
			for _, member := range statement.Members {
				if declaration, ok := member.(*ast.LetStatement); ok {
					a.addStaticDeclaration(declarations, statement.Target.Name, declaration, false)
				}
			}
		}
	}

	names := make([]string, 0, len(declarations))
	for name := range declarations {
		names = append(names, name)
	}
	sort.SliceStable(names, func(i, j int) bool {
		left, right := declarations[names[i]].token, declarations[names[j]].token
		if left.File != right.File {
			return left.File < right.File
		}
		if left.Line != right.Line {
			return left.Line < right.Line
		}
		if left.Column != right.Column {
			return left.Column < right.Column
		}
		return names[i] < names[j]
	})
	staticRoots := map[string]bool{}
	for _, name := range names {
		staticRoots[name] = true
	}
	for _, name := range names {
		declaration := declarations[name]
		a.validateStaticInitializerExpression(declaration.name, declaration.value, declaration.token, staticRoots)
	}
	a.validateStaticDependencyCycles(declarations)
}

// addStaticDeclaration adds module storage and explicitly static impl storage
// to the shared compile-time dependency graph. Instance initializers are excluded.
//
// Rules:
//   - rules/declarations/static.md — "Static initialization"
//   - rules/declarations/static.md — "Static initialization dependency order"
func (a *Analyzer) addStaticDeclaration(declarations map[string]staticDeclaration, owner string, declaration *ast.LetStatement, module bool) {
	if declaration == nil || declaration.Name == nil || (!module && !declaration.Static) {
		return
	}
	name := declaration.Name.Value
	if owner != "" {
		name = owner + "." + name
	}
	declarations[name] = staticDeclaration{name: name, owner: owner, token: declaration.Name.Token, value: declaration.Value}
}

// validateStaticInitializerExpression rejects operations that require hidden
// runtime startup execution (static.md, section 15). staticRoots names the
// module and type-owned static declarations of the module pass, whose symbols
// may not be defined yet when it runs.
func (a *Analyzer) validateStaticInitializerExpression(name string, expression ast.Expression, token lexer.Token, staticRoots map[string]bool) {
	if expression == nil {
		return
	}
	invalid, reported := false, false
	executes := false
	settled := map[ast.Expression]bool{}
	visitStatementExpressions(&ast.LetStatement{Value: expression}, func(candidate ast.Expression) {
		if invalid || settled[candidate] {
			return
		}
		switch candidate := candidate.(type) {
		case *ast.RuntimeCallExpression, *ast.TryExpression,
			*ast.SpawnExpression, *ast.AwaitExpression:
			invalid = true
		case *ast.LambdaExpression:
			// A lambda passed to a function runs inside the evaluation; as
			// the value itself it has no static representation.
			if candidate == expression {
				invalid = true
				return
			}
			executes = true
			if candidate.Body != nil {
				for _, statement := range candidate.Body.Statements {
					visitStatementExpressions(statement, func(inner ast.Expression) { settled[inner] = true })
				}
			}
		case *ast.NewExpression:
			// An init is ordinary Sec code the evaluator executes.
			executes = true
		case *ast.OkExpression, *ast.ErrExpression:
			// Tagged static values use the same CTE value graph as calls.
			// Rules: rules/compiler/compile_time_evaluation.md — §§32,46.
			executes = true
		case *ast.RefExpression:
			// MD-081: `ref S` / `ref mut S` of a static Place, or of a field or
			// constant-index element of one, is a materializable static
			// reference. Authority, overlap, bounds and lifetime are checked by
			// the ordinary borrow analysis of the initializer.
			if !a.validateStaticReferenceInitializer(name, candidate, token, staticRoots, settled) {
				invalid, reported = true, true
				return
			}
		case *ast.CallExpression:
			callee, ok := typePathFromExpression(candidate.Callee)
			if !ok && candidate.Function != nil {
				callee = candidate.Function.Value
				ok = true
			}
			// A call to an ordinary Sec function is executed by semantic CTE
			// (static.md § 15; compile_time_evaluation.md § 9); a direct
			// foreign call is a runtime operation.
			if ok && a.externSymbols[callee].Name != "" {
				invalid = true
			} else if ok && len(a.functions[callee]) > 0 {
				executes = true
			}
			if ok && callee == "Some" {
				executes = true
			}
			if member, ok := candidate.Callee.(*ast.MemberExpression); ok {
				if typ, known := a.nominalMemberOwner(member, Type{}); known && typ.Kind == UnionType && unionVariantHasPayload(typ, member.Property.Value) {
					executes = true
				}
			}
		case *ast.Identifier:
			if candidate.Value == "None" {
				executes = true
			}
			// A clock read is runtime nondeterministic input, even though it is
			// spelled as a value rather than a call.
			//
			// Rules:
			//   - rules/types/temporal.md — §3 "UTC wall-clock access"
			//   - rules/compiler/compiler_known_members.md — "Private core UTC wall-clock intrinsic"
			if _, known := compilerKnownValue(candidate.Value); known {
				invalid = true
				return
			}
			// A function-local static initializer cannot capture an invocation's
			// parameters or automatic locals (static.md, sections 4 and 15).
			if symbol, ok := a.symbols.lookup(candidate.Value); ok && symbol.Local {
				invalid = true
			}
		case *ast.MemberExpression:
			if path, ok := typePathFromExpression(candidate.Object); ok {
				if typ, exists := a.types[a.resolveTypeName(path)]; exists {
					if typ.Kind == UnionType && unionVariantDeclared(typ, candidate.Property.Value) && !payloadlessUnion(typ) {
						executes = true
					}
					// A static getter is ordinary Sec code executed by
					// semantic CTE (static.md § 15).
					if property, found := lookupProperty(typ, candidate.Property.Value); found && property.Static {
						executes = true
					}
				}
			}
		}
	})
	if invalid && !reported {
		a.addErrorAtToken(token, "static initializer for %s must be compile-time evaluable; runtime execution or invocation-local state is not allowed", name)
		return
	}
	// A struct or fixed-array literal is a fixed aggregate the semantic CTE
	// executor materializes recursively (compile_time_evaluation.md § 32).
	// One holding a reference keeps the static-held borrow boundary instead
	// (MD-081).
	switch expression.(type) {
	case *ast.StructLiteral, *ast.ArrayLiteral:
		holdsReference := false
		visitStatementExpressions(&ast.LetStatement{Value: expression}, func(candidate ast.Expression) {
			if _, isRef := candidate.(*ast.RefExpression); isRef {
				holdsReference = true
			}
		})
		if !holdsReference {
			executes = true
		}
	}
	if executes && !invalid {
		a.requireStaticInitializerExecution(name, expression)
	}
}

// requireStaticInitializerExecution routes a static initializer that calls
// Sec functions to the semantic CTE executor: the probe defers it, and this
// analysis either reads the established value or reports the failure. No
// runtime initializer is ever substituted (compile_time_evaluation.md §§ 9(4), 65).
func (a *Analyzer) requireStaticInitializerExecution(name string, expression ast.Expression) {
	if a.cteProbe {
		a.deferCompileTimeExecution(expression)
		return
	}
	if result, ok := a.cteResults[expression]; ok {
		if result.Failure != nil {
			a.reportCompileTimeExecutionFailure(expression, "static initializer for "+name)
		}
		return
	}
	// Without a probe the initializer executes after this analysis has
	// analyzed every body (executeDeferredStaticInitializers).
	a.deferredStatics = append(a.deferredStatics, deferredStaticInitializer{name: name, value: expression, module: a.currentModule, file: a.currentSourceFile})
}

// validateStaticReferenceInitializer checks the origin of a reference in a
// static initializer: a named static root (module, type-owned or
// function-local static storage) reached through fields and compile-time
// indexes only. It reports a reference-specific diagnostic, marks the Place
// path as settled so its parts are not re-reported as runtime state, and
// returns whether the origin is valid; a rejected origin replaces the generic
// runtime-initializer error.
//
// Rules:
//   - rules/declarations/static.md — §§ 5, 15 (Amendment MD-081)
//   - rules/corrections/applied/MD-081-static-reference-initializers-approved-20261030.md — §§ 2-5, 10(1)
func (a *Analyzer) validateStaticReferenceInitializer(name string, reference *ast.RefExpression, token lexer.Token, staticRoots map[string]bool, settled map[ast.Expression]bool) bool {
	settled[reference.Value] = true
	place := reference.Value
	for {
		switch node := place.(type) {
		case *ast.MemberExpression:
			// A type-owned static is reached as `Owner.Name`.
			if path, ok := typePathFromExpression(node); ok && staticRoots[path] {
				markExpressionTree(node, settled)
				return true
			}
			place = node.Object
			settled[place] = true
			continue
		case *ast.IndexExpression:
			if _, known := a.integerConstantValue(node.Index); !known {
				a.addErrorAtToken(expressionToken(node.Index), "static reference initializer for %s needs a compile-time index; a runtime index cannot select static storage", name)
				return a.settleRejectedStaticReference(reference, settled)
			}
			markExpressionTree(node.Index, settled)
			place = node.Left
			settled[place] = true
			continue
		case *ast.Identifier:
			symbol, exists := a.symbols.lookup(node.Value)
			if staticRoots[node.Value] && (!exists || !symbol.Local) || exists && symbol.Storage == StorageOriginStatic {
				return true
			}
			if exists {
				a.addErrorAtTokenWithMetadata(node.Token, "",
					"Borrow a static instead, or initialize the static with a value rather than a reference.",
					"static reference initializer for %s borrows %s, which is not static storage; a reference held by a static must have a static root", name, node.Value)
				return a.settleRejectedStaticReference(reference, settled)
			}
			return true
		}
		// A computed value is not addressable; the ordinary borrow check
		// reports it with its stable identity (S1168, MD-081 § 10(3)).
		markExpressionTree(reference.Value, settled)
		return true
	}
}

// settleRejectedStaticReference marks the rejected reference as settled so the
// reported origin error stays its only diagnostic (MD-081 § 10(1)).
func (a *Analyzer) settleRejectedStaticReference(reference *ast.RefExpression, settled map[ast.Expression]bool) bool {
	markExpressionTree(reference.Value, settled)
	settled[reference] = true
	return false
}

// markExpressionTree marks every expression of a subtree as settled.
func markExpressionTree(expression ast.Expression, settled map[ast.Expression]bool) {
	visitStatementExpressions(&ast.LetStatement{Value: expression}, func(candidate ast.Expression) {
		settled[candidate] = true
	})
}

func (a *Analyzer) validateStaticDependencyCycles(declarations map[string]staticDeclaration) {
	dependencies := map[string][]string{}
	for name, declaration := range declarations {
		seen := map[string]bool{}
		visitStatementExpressions(&ast.LetStatement{Value: declaration.value}, func(expression ast.Expression) {
			candidate := ""
			switch expression := expression.(type) {
			case *ast.Identifier:
				candidate = expression.Value
				if declaration.owner != "" {
					if _, exists := declarations[declaration.owner+"."+candidate]; exists {
						candidate = declaration.owner + "." + candidate
					}
				}
			case *ast.MemberExpression:
				if path, ok := typePathFromExpression(expression); ok {
					candidate = path
				}
			}
			if declarations[candidate].name != "" && !seen[candidate] {
				seen[candidate] = true
				dependencies[name] = append(dependencies[name], candidate)
			}
		})
		sort.Strings(dependencies[name])
	}

	state := map[string]uint8{}
	stack := []string{}
	reported := map[string]bool{}
	var visit func(string)
	visit = func(name string) {
		state[name] = 1
		stack = append(stack, name)
		for _, dependency := range dependencies[name] {
			if state[dependency] == 0 {
				visit(dependency)
				continue
			}
			if state[dependency] != 1 {
				continue
			}
			start := 0
			for stack[start] != dependency {
				start++
			}
			cycle := append(append([]string{}, stack[start:]...), dependency)
			key := strings.Join(cycle, " -> ")
			if !reported[key] {
				reported[key] = true
				a.addErrorAtToken(declarations[name].token, "cyclic static initialization: %s", key)
			}
		}
		stack = stack[:len(stack)-1]
		state[name] = 2
	}
	names := make([]string, 0, len(declarations))
	for name := range declarations {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if state[name] == 0 {
			visit(name)
		}
	}
}

// staticHolderBorrows keeps the borrows held by module and type-owned static
// reference holders when a callable body starts: such a holder can be used
// at any time, so its shared or exclusive borrow stays live in every body and
// the ordinary conflict checks reject overlapping direct access.
//
// Rules:
//   - rules/declarations/static.md — § 5 (Amendment MD-081)
//   - rules/memory/lifetime_analysis.md — § 19.2(3)
//   - rules/corrections/applied/MD-081-static-reference-initializers-approved-20261030.md — § 6(3)
func (a *Analyzer) staticHolderBorrows() map[string][]borrowRecord {
	held := map[string][]borrowRecord{}
	for root, records := range a.borrows {
		for _, record := range records {
			holder, exists := a.symbols.lookup(record.Holder)
			if exists && !holder.Local && holder.Storage == StorageOriginStatic {
				held[root] = append(held[root], record)
			}
		}
	}
	for _, holder := range a.functionStaticHolders {
		place, ok := a.resolvePlace(holder.reference.Value)
		if !ok {
			continue
		}
		kind := sharedBorrow
		if holder.reference.Mutable {
			kind = mutableBorrow
		}
		for _, alternative := range placeOriginAlternatives(place) {
			held[alternative.Root] = append(held[alternative.Root], borrowRecord{
				Root: alternative.Root, Place: alternative, Holder: holder.name, Kind: kind, Token: holder.reference.Token,
			})
		}
	}
	return held
}

// functionStaticHolder is a function-local `static let` initialized with a
// reference: its borrow persists across invocations, so it is live in every
// callable that can reach the same static storage.
type functionStaticHolder struct {
	name      string
	reference *ast.RefExpression
}

// collectFunctionStaticHolders records every function-local static reference
// holder before any callable body is analyzed, so the conflict check does not
// depend on the order in which bodies are analyzed (MD-081 § 6(3)).
func (a *Analyzer) collectFunctionStaticHolders(program *ast.Program) {
	a.functionStaticHolders = nil
	var bodies []struct {
		owner string
		body  *ast.BlockStatement
	}
	for _, statement := range program.Statements {
		switch statement := statement.(type) {
		case *ast.FunctionDeclaration:
			if statement != nil && statement.Name != nil && statement.Body != nil {
				bodies = append(bodies, struct {
					owner string
					body  *ast.BlockStatement
				}{statement.Name.Value, statement.Body})
			}
		case *ast.ImplStatement:
			if statement == nil || statement.Target == nil {
				continue
			}
			for _, member := range statement.Members {
				if fn, ok := member.(*ast.FunctionDeclaration); ok && fn != nil && fn.Name != nil && fn.Body != nil {
					bodies = append(bodies, struct {
						owner string
						body  *ast.BlockStatement
					}{statement.Target.Name + "." + fn.Name.Value, fn.Body})
				}
			}
		}
	}
	for _, body := range bodies {
		walkASTValue(reflect.ValueOf(body.body), func(node any) {
			let, ok := node.(*ast.LetStatement)
			if !ok || let == nil || !let.Static || let.Name == nil {
				return
			}
			if reference, ok := let.Value.(*ast.RefExpression); ok && reference != nil {
				a.functionStaticHolders = append(a.functionStaticHolders, functionStaticHolder{name: body.owner + "." + let.Name.Value, reference: reference})
			}
		})
	}
}

// dropStaticHolderBorrow removes the borrow a function-local static holder was
// seeded with, before its own initializer registers that borrow again.
func (a *Analyzer) dropStaticHolderBorrow(reference *ast.RefExpression) {
	for root, records := range a.borrows {
		kept := records[:0]
		for _, record := range records {
			if !sameSourceToken(record.Token, reference.Token) {
				kept = append(kept, record)
			}
		}
		if len(kept) == 0 {
			delete(a.borrows, root)
		} else {
			a.borrows[root] = kept
		}
	}
}
