package sema

import (
	"sec/internal/ast"
	"sec/internal/lexer"
)

// inDeclarationScope captures the module, source file and generic parameters
// in scope now, and returns visit bound to them.
// Rules: rules/declarations/static.md — §§ 6, 14; rules/declarations/generics.md — §§ 8, 17.
func (a *Analyzer) inDeclarationScope(visit func()) func() {
	module, file := a.currentModule, a.currentSourceFile
	types, definitions := a.genericTypes, a.genericTypeDefinitions
	return func() {
		previousModule, previousFile := a.currentModule, a.currentSourceFile
		previousTypes, previousDefinitions := a.genericTypes, a.genericTypeDefinitions
		a.currentModule, a.currentSourceFile = module, file
		a.genericTypes, a.genericTypeDefinitions = types, definitions
		visit()
		a.currentModule, a.currentSourceFile = previousModule, previousFile
		a.genericTypes, a.genericTypeDefinitions = previousTypes, previousDefinitions
	}
}

// untypedAssociatedStatic is an untyped `static let` member that could not be
// registered with its implementation.
type untypedAssociatedStatic struct {
	name string
	let  *ast.LetStatement
	// infer reports whether the value's type is known now; register declares
	// the member and reports what is wrong with it.
	infer, register func()
	known           bool
}

// inferAssociatedStaticType is the type of an untyped `static let` member. A
// value that needs a function, or another such member, cannot be inferred
// while implementations are registered; the member is then registered after
// the functions of the program, and false is returned for now.
// Rules: rules/declarations/static.md — §§ 6, 15-16.
func (a *Analyzer) inferAssociatedStaticType(targetName string, stmt *ast.LetStatement) (Type, bool) {
	errorsBefore := len(a.errors)
	typ, _ := a.inferExpression(stmt.Value)
	known := len(a.errors) == errorsBefore && typ.Kind != InvalidType
	if known || a.associatedStaticsFinal {
		return typ, typ.Kind != InvalidType
	}
	a.dropErrorsFrom(errorsBefore)
	static := &untypedAssociatedStatic{name: targetName + "." + stmt.Name.Value, let: stmt}
	static.infer = a.inDeclarationScope(func() {
		errorsBefore := len(a.errors)
		typ, _ := a.inferExpression(stmt.Value)
		static.known = len(a.errors) == errorsBefore && typ.Kind != InvalidType
		a.dropErrorsFrom(errorsBefore)
	})
	static.register = a.inDeclarationScope(func() { a.analyzeImplAssociatedLet(targetName, stmt) })
	a.associatedUntyped = append(a.associatedUntyped, static)
	return Type{}, false
}

// registerDeferredStatics registers the static storage whose type needed the
// functions of the program. A value may read another static in any source
// order. One that no order resolves is reported, and is known as invalid to
// its readers so that they do not repeat the error.
// Rules: rules/declarations/static.md — §§ 6, 15-16.
func (a *Analyzer) registerDeferredStatics(program *ast.Program) {
	pending := a.associatedUntyped
	a.associatedUntyped = nil
	a.associatedStaticsFinal = true
	defer func() { a.associatedStaticsFinal = false }()
	a.predeclareUntypedStatics(program, false)
	for progress := true; progress && len(pending) > 0; {
		progress = false
		var unresolved []*untypedAssociatedStatic
		for _, static := range pending {
			if static.infer(); static.known {
				static.register()
				progress = true
			} else {
				unresolved = append(unresolved, static)
			}
		}
		if pending = unresolved; progress {
			a.predeclareUntypedStatics(program, false)
		}
	}
	if a.predeclaredAssociated == nil {
		a.predeclaredAssociated = map[string]lexer.Token{}
	}
	for _, static := range pending {
		token := static.let.Name.Token
		a.symbols.set(static.name, Symbol{Name: static.name, Type: Type{Kind: InvalidType}, Mutable: static.let.Mutable, Token: token, Storage: StorageOriginStatic})
		a.predeclaredAssociated[static.name] = token
	}
	a.predeclareUntypedStatics(program, true)
	for _, static := range pending {
		static.register()
	}
}
