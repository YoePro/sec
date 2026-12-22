package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// untypedStatic is static storage whose type is its initializer's.
type untypedStatic struct {
	name, owner string
	let         *ast.LetStatement
	module      string
	file        string
	order       int
	visiting    bool
	done        bool
}

// predeclareUntypedStatics makes static storage without a written type visible
// to the initializers that stand before it in the source. Only storage that an
// earlier initializer reads is inferred here, after the storage its own
// initializer reads; the rest keeps its place in source order. A cycle stays
// undeclared and is reported by validateStaticDependencyCycles, and a value
// that cannot be inferred yet is reported where it is declared.
// Rules: rules/declarations/static.md — §§ 3, 6, 16.
func (a *Analyzer) predeclareUntypedStatics(program *ast.Program) {
	untyped := map[string]*untypedStatic{}
	type reader struct {
		owner, module string
		value         ast.Expression
		order         int
	}
	var readers []reader
	add := func(owner string, let *ast.LetStatement) {
		if let == nil || let.Name == nil || let.Value == nil {
			return
		}
		order := len(readers)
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
			untyped[key] = &untypedStatic{name: name, owner: owner, let: let, module: a.currentModule, file: a.currentSourceFile, order: order}
		}
	}
	a.withProgramModules(program, func(statement ast.Statement) {
		switch statement := statement.(type) {
		case *ast.LetStatement:
			add("", statement)
		case *ast.LetGroupStatement:
			for _, let := range statement.Lets {
				add("", let)
			}
		case *ast.ImplStatement:
			if statement == nil || statement.Target == nil || len(a.types[statement.Target.Name].GenericParameters) > 0 {
				return
			}
			for _, member := range statement.Members {
				if let, ok := member.(*ast.LetStatement); ok && let.Static {
					add(statement.Target.Name, let)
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
		a.predeclareUntypedStatic(static)
	}
	for _, reader := range readers {
		for _, static := range reads(reader.owner, reader.module, reader.value) {
			if static.order > reader.order {
				declare(static)
			}
		}
	}
}

// predeclareUntypedStatic publishes one storage under the type its initializer
// has. The declaration itself checks and reports the initializer.
// Rules: rules/declarations/static.md — §§ 3, 6, 16.
func (a *Analyzer) predeclareUntypedStatic(static *untypedStatic) {
	if _, exists := a.symbols.lookup(static.name); exists {
		return
	}
	previousModule, previousFile, errorsBefore := a.currentModule, a.currentSourceFile, len(a.errors)
	a.currentModule, a.currentSourceFile = static.module, static.file
	typ, _ := a.inferExpression(static.let.Value)
	a.currentModule, a.currentSourceFile = previousModule, previousFile
	failed := len(a.errors) != errorsBefore
	a.errors = a.errors[:errorsBefore]
	if failed || typ.Kind == InvalidType {
		return
	}
	token := static.let.Name.Token
	if static.owner == "" {
		if a.defineSymbol(static.name, typ, static.let.Mutable, token) {
			a.predeclaredStatic[sourceTokenLocation(token)] = true
		}
		a.errors = a.errors[:errorsBefore]
		return
	}
	a.symbols.set(static.name, Symbol{Name: static.name, Type: typ, Mutable: static.let.Mutable, Token: token, Storage: StorageOriginStatic})
	if a.predeclaredAssociated == nil {
		a.predeclaredAssociated = map[string]lexer.Token{}
	}
	a.predeclaredAssociated[static.name] = token
}
