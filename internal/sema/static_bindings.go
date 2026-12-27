package sema

import (
	"strings"

	"sec/internal/ast"
)

// StaticBindingID is the stable identity of one static-duration binding,
// allocated in declaration-analysis order.
type StaticBindingID uint32

// ResolvedStatic is the read-only resolution of a binding with static
// storage duration: a module-level `let` / `let mut` (static by storage
// duration) or a function-local `static let` / `static let mut`. A function
// -local static keeps one storage location across calls, so it must never be
// lowered as automatic local storage.
//
// Rules:
//   - rules/declarations/static.md — §§ 2, 3, 4
//   - rules/compiler/semantic_ir.md — § 28
type ResolvedStatic struct {
	ID          StaticBindingID
	Name        string
	Module      string
	Initializer ResolvedStaticInitializer
	Type        Type
	Mutable     bool
	// Function names the enclosing function of a function-local static;
	// empty at module level.
	Function string
	// Generic marks the template of one storage location for each concrete
	// instance of the generic type or function that owns the binding.
	// Rules: rules/declarations/static.md — § 14; rules/declarations/generics.md — § 17.
	Generic     bool
	Declaration *ast.LetStatement
}

// recordStaticBinding publishes the static resolution of a let statement
// whose binding has static storage duration (not an addressed register).
func (a *Analyzer) recordStaticBinding(stmt *ast.LetStatement, symbol Symbol) {
	a.recordOwnedStaticBinding("", stmt, symbol)
}

// recordAssociatedStatic publishes a `static let` of an impl as one static
// storage location named by its owner, `Counter.Total`. A generic owner's
// binding is the template of one location for each concrete specialization
// (StaticMemberOwner).
// Rules: rules/declarations/static.md — §§ 6-8, 14; rules/declarations/impl.md — "Static members".
func (a *Analyzer) recordAssociatedStatic(owner string, stmt *ast.LetStatement, symbol Symbol) {
	a.recordOwnedStaticBinding(owner, stmt, symbol)
}

// staticMemberTypeName is the declared name of the type `T` in a `T.Name` or
// `T[A].Name` member path.
// Rules: rules/declarations/static.md — §§ 8, 14.
func (a *Analyzer) staticMemberTypeName(expr *ast.MemberExpression) (string, bool) {
	object := expr.Object
	if indexed, ok := object.(*ast.IndexExpression); ok && len(expr.OwnerGenericArguments) > 0 {
		object = indexed.Left
	}
	path, ok := typePathFromExpression(object)
	if !ok {
		return "", false
	}
	name := a.resolveTypeName(path)
	_, known := a.types[name]
	return name, known
}

// staticMemberTypeOf is the type a static member has in the owner's concrete
// instance.
// Rules: rules/declarations/static.md — § 14; rules/declarations/generics.md — § 17.
func (a *Analyzer) staticMemberTypeOf(typeName string, owner, declared Type) Type {
	substitution := make(map[string]Type)
	for index, parameter := range a.types[typeName].GenericParameters {
		if index < len(owner.TypeArgs) {
			substitution[parameter] = owner.TypeArgs[index]
		}
	}
	return substituteGenericType(declared, substitution)
}

// recordStaticMemberOwner publishes which instance of a generic type a static
// member use names.
// Rules: rules/declarations/static.md — § 14.
func (a *Analyzer) recordStaticMemberOwner(expr *ast.MemberExpression, owner Type) {
	if expr == nil || expr.Property == nil || len(owner.TypeArgs) == 0 && len(owner.GenericParameters) == 0 {
		return
	}
	if a.staticMemberOwners == nil {
		a.staticMemberOwners = map[*ast.Identifier]Type{}
	}
	a.staticMemberOwners[expr.Property] = semanticSnapshotType(owner)
}

// StaticMemberOwner is the generic owner type written at a use of its static
// storage; every concrete instance has its own location.
// Rules: rules/declarations/static.md — § 14.
func (a *Analyzer) StaticMemberOwner(member *ast.Identifier) (Type, bool) {
	if a == nil {
		return Type{}, false
	}
	owner, ok := a.staticMemberOwners[member]
	return semanticSnapshotType(owner), ok
}

// recordOwnedStaticBinding records one static binding, named by the type that
// owns it when it has one.
// Rules: rules/declarations/static.md — §§ 2-4, 8.
func (a *Analyzer) recordOwnedStaticBinding(owner string, stmt *ast.LetStatement, symbol Symbol) {
	if a.summaryPass || stmt == nil || stmt.Name == nil || stmt.Address != nil || symbol.Storage != StorageOriginStatic || !validDefinitionToken(stmt.Name.Token) {
		return
	}
	key := sourceTokenLocation(stmt.Name.Token)
	if a.staticBindings == nil {
		a.staticBindings = map[sourceTokenKey]ResolvedStatic{}
	}
	if _, exists := a.staticBindings[key]; exists {
		return
	}
	function, generic := "", len(a.types[owner].GenericParameters) != 0
	if a.inFunctionBody {
		function = a.currentFunctionName
		enclosing := a.currentFunctionMetadata
		generic = len(enclosing.GenericParameters) != 0 || len(a.types[enclosing.ImplTarget].GenericParameters) != 0
	}
	name := stmt.Name.Value
	if owner != "" {
		name = owner + "." + name
	}
	a.staticBindings[key] = ResolvedStatic{
		ID: StaticBindingID(len(a.staticBindings) + 1), Name: name, Type: symbol.Type,
		Mutable: symbol.Mutable, Module: a.currentModule, Function: function, Generic: generic, Declaration: stmt,
	}
}

// ResolvedModuleStatic returns the static storage of a module-level variable
// named by its module and name, or of associated storage named by its owner.
// A generic owner has one location for each instance, so its name is not one.
// Rules: rules/declarations/static.md — §§ 3, 5A.
func (a *Analyzer) ResolvedModuleStatic(module, name string) (ResolvedStatic, bool) {
	symbol, exists := a.moduleVariables[module][name]
	if !exists {
		dot := strings.LastIndex(name, ".")
		if dot < 0 || len(a.types[name[:dot]].GenericParameters) != 0 {
			return ResolvedStatic{}, false
		}
		symbol, exists = a.symbols.lookup(name)
	}
	if !exists || symbol.Local {
		return ResolvedStatic{}, false
	}
	static, exists := a.staticBindings[sourceTokenLocation(symbol.Token)]
	return static, exists
}

// ResolvedStaticOf returns the static binding an identifier use or
// declaration resolves to.
func (a *Analyzer) ResolvedStaticOf(identifier *ast.Identifier) (ResolvedStatic, bool) {
	if a == nil || identifier == nil {
		return ResolvedStatic{}, false
	}
	use := sourceTokenLocation(identifier.Token)
	if static, ok := a.staticBindings[use]; ok {
		return cloneResolvedStaticInitializer(static), true
	}
	definitions := a.definitionTokens[use]
	if len(definitions) != 1 {
		return ResolvedStatic{}, false
	}
	static, ok := a.staticBindings[sourceTokenLocation(definitions[0])]
	return cloneResolvedStaticInitializer(static), ok
}

// ResolvedStaticDeclarations returns module and function-local static bindings
// in identity order, with isolated initializer snapshots.
// Rules: rules/declarations/static.md §§3–4,15–16.
func (a *Analyzer) ResolvedStaticDeclarations() []ResolvedStatic {
	statics := make([]ResolvedStatic, len(a.staticBindings))
	for _, static := range a.staticBindings {
		statics[static.ID-1] = cloneResolvedStaticInitializer(static)
	}
	return statics
}

// qualifiedStaticName is the member identifier of `Type.Name` or
// `module.Name` when it names static storage.
// Rules: rules/declarations/static.md — §§ 8, 166.
func (a *Analyzer) qualifiedStaticName(expr ast.Expression) (*ast.Identifier, bool) {
	member, ok := expr.(*ast.MemberExpression)
	if !ok || member.Property == nil {
		return nil, false
	}
	_, static := a.ResolvedStaticOf(member.Property)
	return member.Property, static
}
