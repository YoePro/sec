package sema

import (
	"slices"
	"strings"

	"sec/internal/ast"
)

// A type declared inside a generic implementation has one identity for each
// concrete owner, whether or not it uses the owner's parameters. It is
// therefore generic over them: the owner's parameters come first, and
// OwnerArguments counts how many belong to each enclosing type.
// Rules: rules/declarations/generics.md — §§ 4, 5; rules/declarations/impl.md — § 9.

// ownedNestedType adds the enclosing type's parameters and constraints to a
// type declared inside its implementation.
// Rules: rules/declarations/generics.md — § 5.
func ownedNestedType(typ, owner Type) Type {
	if len(owner.GenericParameters) == 0 || len(typ.OwnerArguments) != 0 {
		return typ
	}
	own := len(owner.GenericParameters) - ast.OwnerArgumentCount(owner.OwnerArguments)
	typ.OwnerArguments = ast.NestedOwnerArguments(owner.OwnerArguments, own)
	typ.GenericParameters = append(slices.Clone(owner.GenericParameters), typ.GenericParameters...)
	typ.GenericConstraints = append(slices.Clone(owner.GenericConstraints), typ.GenericConstraints...)
	return typ
}

// publishNestedType completes an analysed nested declaration with its owner's
// parameters.
// Rules: rules/declarations/generics.md — § 5.
func (a *Analyzer) publishNestedType(name string, owner Type) {
	if typ, ok := a.types[name]; ok {
		a.types[name] = ownedNestedType(typ, owner)
	}
}

// nestedTypeParameters lists the parameters a nested declaration writes itself.
// Rules: rules/declarations/generics.md — §§ 2, 5.
func nestedTypeParameters(member ast.ImplMember) []*ast.GenericParameter {
	switch member := member.(type) {
	case *ast.TypeDeclStatement:
		return member.GenericParameters
	case *ast.EnumDeclaration:
		return member.GenericParameters
	}
	return nil
}

// insideOwner reports that the current implementation belongs to the generic
// type that declares typ, so its parameters are in scope and the short name
// means the type of the same instance.
// Rules: rules/declarations/generics.md — §§ 5, 8.
func (a *Analyzer) insideOwner(typ Type) bool {
	total := ast.OwnerArgumentCount(typ.OwnerArguments)
	if total == 0 || a.currentImplTarget == "" {
		return false
	}
	owner := typ.Name[:strings.LastIndexByte(typ.Name, '.')]
	if a.currentImplTarget != owner && !strings.HasPrefix(a.currentImplTarget, owner+".") {
		return false
	}
	for _, name := range typ.GenericParameters[:min(total, len(typ.GenericParameters))] {
		if _, bound := a.genericTypes[name]; !bound {
			return false
		}
	}
	return true
}

// withOwnerArguments completes a reference that leaves out the enclosing
// type's arguments inside its own implementation: `Mark` in `impl Box[T]` is
// `Box[T].Mark`. References from outside are returned as written.
// Rules: rules/declarations/generics.md — § 5.
func (a *Analyzer) withOwnerArguments(ref *ast.TypeReference, typ Type, arguments []Type) (*ast.TypeReference, []Type) {
	total := ast.OwnerArgumentCount(typ.OwnerArguments)
	if total == 0 || len(ref.TypeArgs) != len(typ.GenericParameters)-total || !a.insideOwner(typ) {
		return ref, arguments
	}
	complete := *ref
	complete.OwnerArguments, complete.TypeArgs = typ.OwnerArguments, nil
	resolved := make([]Type, 0, len(typ.GenericParameters))
	for _, name := range typ.GenericParameters[:total] {
		complete.TypeArgs = append(complete.TypeArgs, &ast.TypeReference{Token: ref.Token, NameToken: ref.NameToken, Name: name})
		resolved = append(resolved, a.genericTypes[name])
	}
	complete.TypeArgs = append(complete.TypeArgs, ref.TypeArgs...)
	return &complete, append(resolved, arguments...)
}

// memberOwnerReference is the concrete type named before a member, when the
// source or the enclosing implementation fixes its arguments.
// Rules: rules/declarations/generics.md — §§ 3, 5, 9.
func (a *Analyzer) memberOwnerReference(member *ast.MemberExpression, name string) (*ast.TypeReference, bool) {
	owner, ok := member.OwnerTypeReference()
	if !ok {
		return nil, false
	}
	owner.Token, owner.Name = member.Token, name
	if len(owner.TypeArgs) != 0 {
		return owner, true
	}
	typ := a.types[name]
	return owner, a.insideOwner(typ) && len(typ.GenericParameters) == ast.OwnerArgumentCount(typ.OwnerArguments)
}

// ownerArgumentsWritten reports type arguments anywhere before the member.
// Rules: rules/declarations/generics.md — § 3.
func ownerArgumentsWritten(member *ast.MemberExpression) bool {
	owner, ok := member.OwnerTypeReference()
	return ok && len(owner.TypeArgs) != 0
}

// rejectMisplacedOwnerArguments reports a type of a generic owner named
// without its instance: `Box.Mark` and `Box.Mark[int]` instead of
// `Box[int].Mark`.
// Rules: rules/declarations/generics.md — §§ 3, 5.
func (a *Analyzer) rejectMisplacedOwnerArguments(ref *ast.TypeReference, typ Type) bool {
	total := ast.OwnerArgumentCount(typ.OwnerArguments)
	if total == ast.OwnerArgumentCount(ref.OwnerArguments) {
		return false
	}
	if total == 0 {
		a.addErrorAtToken(ref.Token, "%s is not generic", ref.Name[:strings.LastIndexByte(ref.Name, '.')])
		return true
	}
	named := ast.TypeArgumentText(typ.Name, typ.OwnerArguments, typ.GenericParameters)
	a.addErrorAtTokenWithMetadata(ref.Token, "",
		"Each instance of the enclosing type has its own "+typ.Name[strings.LastIndexByte(typ.Name, '.')+1:]+"; write "+named+" with the arguments of the instance.",
		"%s belongs to one instance of its enclosing type and must be named as %s", ref.Name, named)
	return true
}

// addNestedTypeResolvers offers every type declared in an impl for a second
// resolution, in the scope of its first.
// Rules: rules/declarations/impl.md — §§ 9, 10; rules/declarations/generics.md — § 5.
func (a *Analyzer) addNestedTypeResolvers(impl *ast.ImplStatement, add func(name string, resolve func())) {
	if impl == nil || !a.validImplStatements[impl] || a.shadowedUnitImpls[impl] {
		return
	}
	target, ok := a.types[impl.Target.Name]
	if !ok {
		return
	}
	for _, member := range impl.Members {
		declaration, ok := member.(*ast.TypeDeclStatement)
		if !ok || declaration.Name == nil || len(declaration.Variants) != 0 && !declaration.Union {
			continue
		}
		name := impl.Target.Name + "." + declaration.Name.Value
		add(name, func() {
			a.withImplScope(impl, func() {
				a.withGenericTypeParameters(a.implGenericParametersForTarget(impl, target), func() {
					implements := a.types[name].Implements
					a.analyzeNestedTypeDeclaration(name, declaration)
					a.publishNestedType(name, target)
					if typ, ok := a.types[name]; ok {
						typ.Implements = implements
						a.types[name] = typ
					}
				})
			})
		})
	}
}
