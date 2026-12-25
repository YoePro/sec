package sema

import (
	"reflect"
	"sec/internal/ast"
	"sec/internal/lexer"
)

// untypedStatic is static storage whose type is its initializer's.
type untypedStatic struct {
	name, owner string
	impl        *ast.ImplStatement
	let         *ast.LetStatement
	module      string
	file        string
	order       int
	visiting    bool
	done        bool
}

// predeclareUntypedStatics makes static storage without a written type visible
// to the initializers that stand before it in the source. Only storage that an
// earlier initializer reads or a function borrows is inferred here, after the storage its own
// initializer reads; the rest keeps its place in source order. A cycle stays
// undeclared and is reported by validateStaticDependencyCycles, and a value
// that cannot be inferred yet is reported where it is declared. The final pass
// runs when every function is registered; module storage whose type it cannot
// infer becomes invalid, so its readers do not repeat the error.
// Rules: rules/declarations/static.md — §§ 3, 6, 16.
func (a *Analyzer) predeclareUntypedStatics(program *ast.Program, final bool) {
	untyped := map[string]*untypedStatic{}
	type reader struct {
		owner, module string
		value         ast.Expression
		order         int
	}
	var readers []reader
	declared := 0
	add := func(owner string, impl *ast.ImplStatement, let *ast.LetStatement) {
		if let == nil || let.Name == nil || let.Value == nil {
			return
		}
		order := declared
		declared++
		readers = append(readers, reader{owner: owner, module: a.currentModule, value: let.Value, order: order})
		if let.Type != nil {
			return
		}
		name := let.Name.Value
		if owner != "" {
			name = owner + "." + name
		}
		key := a.currentModule + "\x00" + name
		if untyped[key] == nil {
			untyped[key] = &untypedStatic{name: name, owner: owner, impl: impl, let: let, module: a.currentModule, file: a.currentSourceFile, order: order}
		}
	}
	// The origin of a returned reference is settled before module storage is
	// analyzed in order, so storage a function borrows counts as read first.
	borrows := func(owner string, function *ast.FunctionDeclaration) {
		if function == nil {
			return
		}
		walkASTValue(reflect.ValueOf(function.Body), func(node any) {
			if borrow, ok := node.(*ast.RefExpression); ok && borrow != nil {
				readers = append(readers, reader{owner: owner, module: a.currentModule, value: borrow, order: -1})
			}
		})
	}
	a.withProgramModules(importedModulesFirst(program), func(statement ast.Statement) {
		switch statement := statement.(type) {
		case *ast.FunctionDeclaration:
			borrows("", statement)
		case *ast.LetStatement:
			add("", nil, statement)
		case *ast.LetGroupStatement:
			for _, let := range statement.Lets {
				add("", nil, let)
			}
		case *ast.ImplStatement:
			if statement == nil || statement.Target == nil {
				return
			}
			for _, member := range statement.Members {
				if let, ok := member.(*ast.LetStatement); ok && let.Static {
					add(statement.Target.Name, statement, let)
				}
				if function, ok := member.(*ast.FunctionDeclaration); ok {
					borrows(statement.Target.Name, function)
				}
			}
		}
	})
	if len(untyped) == 0 {
		return
	}
	reads := func(owner, module string, value ast.Expression) []*untypedStatic {
		var found []*untypedStatic
		visitStatementExpressions(&ast.LetStatement{Value: value}, func(expression ast.Expression) {
			switch expression := expression.(type) {
			case *ast.Identifier:
				if static := untyped[module+"\x00"+owner+"."+expression.Value]; static != nil && owner != "" {
					found = append(found, static)
				} else if static := untyped[module+"\x00"+expression.Value]; static != nil {
					found = append(found, static)
				}
			case *ast.MemberExpression:
				if path, ok := typePathFromExpression(expression); ok && untyped[module+"\x00"+path] != nil {
					found = append(found, untyped[module+"\x00"+path])
				} else if imported, ok := expression.Object.(*ast.Identifier); ok && expression.Property != nil {
					// `lib.Total`: the qualifier is the imported module's identity.
					if static := untyped[imported.Value+"\x00"+expression.Property.Value]; static != nil && static.owner == "" {
						found = append(found, static)
					}
				}
			}
		})
		return found
	}
	var declare func(static *untypedStatic)
	declare = func(static *untypedStatic) {
		if static.done || static.visiting {
			return
		}
		static.visiting = true
		for _, needed := range reads(static.owner, static.module, static.let.Value) {
			declare(needed)
		}
		static.visiting, static.done = false, true
		a.predeclareUntypedStatic(static, final)
	}
	for _, reader := range readers {
		for _, static := range reads(reader.owner, reader.module, reader.value) {
			if static.order > reader.order {
				declare(static)
			}
		}
	}
}

// inImplOwnerScope runs visit where an impl's static storage is declared: a
// generic owner's own type parameters are in scope, so the storage keeps its
// template type for every concrete instance. It reports false, without
// running visit, when the impl does not name the owner's parameters.
// Rules: rules/declarations/static.md — §§ 6, 14; rules/declarations/generics.md — §§ 8, 17.
func (a *Analyzer) inImplOwnerScope(impl *ast.ImplStatement, visit func()) bool {
	if impl == nil {
		visit()
		return true
	}
	target := a.types[impl.Target.Name]
	if len(target.GenericParameters) == 0 {
		visit()
		return true
	}
	parameters := a.implGenericParametersForTarget(impl, target)
	if parameters == nil {
		return false
	}
	a.withGenericTypeParameters(parameters, visit)
	return true
}

// predeclareUntypedStatic publishes one storage under the type its initializer
// has. The declaration itself checks and reports the initializer.
// Rules: rules/declarations/static.md — §§ 3, 6, 16.
func (a *Analyzer) predeclareUntypedStatic(static *untypedStatic, final bool) {
	if a.predeclaredStatic[sourceTokenLocation(static.let.Name.Token)] {
		return
	}
	if static.owner != "" {
		if _, exists := a.symbols.lookup(static.name); exists {
			return
		}
	}
	previousModule, previousFile, errorsBefore := a.currentModule, a.currentSourceFile, len(a.errors)
	warningsBefore := len(a.warnings)
	a.currentModule, a.currentSourceFile = static.module, static.file
	var typ Type
	a.withModuleVariableLayer(func() {
		if !a.inImplOwnerScope(static.impl, func() { typ, _ = a.inferExpression(static.let.Value) }) {
			typ = Type{Kind: InvalidType}
		}
		if failed := len(a.errors) != errorsBefore || typ.Kind == InvalidType; static.owner != "" || failed && !final {
			return
		} else if failed {
			typ = Type{Kind: InvalidType}
		}
		if token := static.let.Name.Token; a.defineSymbol(static.name, typ, static.let.Mutable, token) {
			a.predeclaredStatic[sourceTokenLocation(token)] = true
		}
	})
	a.currentModule, a.currentSourceFile = previousModule, previousFile
	failed := len(a.errors) != errorsBefore
	a.dropErrorsFrom(errorsBefore)
	a.warnings = a.warnings[:warningsBefore]
	if failed || typ.Kind == InvalidType {
		return
	}
	token := static.let.Name.Token
	if static.owner == "" {
		return
	}
	a.symbols.set(static.name, Symbol{Name: static.name, Type: typ, Mutable: static.let.Mutable, Token: token, Storage: StorageOriginStatic})
	if a.predeclaredAssociated == nil {
		a.predeclaredAssociated = map[string]lexer.Token{}
	}
	a.predeclaredAssociated[static.name] = token
}
