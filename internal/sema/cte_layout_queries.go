package sema

import (
	"sec/internal/ast"
)

// sizeOfSubject is the type whose size a `T.SizeOf` or `value.SizeOf` read
// asks for, with the concrete arguments of the running specialization. It
// reports false for a member that is not such a query and for a value whose
// SizeOf observes a payload instead of a type layout.
// Rules: rules/compiler/compile_time_evaluation.md — § 16;
// rules/compiler/compiler_known_members.md — §§ 45-46.
func (a *Analyzer) sizeOfSubject(expr ast.Expression, substitution map[string]Type) (Type, bool) {
	member, ok := expr.(*ast.MemberExpression)
	if !ok || member.Property == nil || member.Property.Value != "SizeOf" {
		return Type{}, false
	}
	var subject Type
	switch a.compilerKnownMemberFacts[sourceTokenLocation(member.Property.Token)].ID {
	case "CKM-SIZEOF-TYPE":
		subject, ok = a.SizeOfTypeSubject(member)
	case "CKM-SIZEOF-VALUE":
		if _, named := member.Object.(*ast.Identifier); !named {
			return Type{}, false
		}
		if subject, ok = a.ResolvedTypeOf(member.Object); ok {
			subject = substituteGenericType(subject, substitution)
			if _, dynamic := ResolveDynamicArrayPlan(subject); dynamic {
				return Type{}, false
			}
			switch subject.Kind {
			case StringType, StringViewType, SliceType, ReferenceType:
				return Type{}, false
			}
		}
	default:
		return Type{}, false
	}
	return substituteGenericType(subject, substitution), ok
}

// sizeOfConstant folds one type layout query for the active plan. Without a
// complete layout, or while the type still depends on a generic parameter,
// it is no constant.
// Rules: rules/compiler/compile_time_evaluation.md — § 16(5);
// rules/compiler/compiler_known_members.md — § 45(3).
func (a *Analyzer) sizeOfConstant(expr ast.Expression, substitution map[string]Type) (value DefaultConstant, known, query bool) {
	subject, query := a.sizeOfSubject(expr, substitution)
	if !query || typeMentionsGenericParameter(subject) {
		return DefaultConstant{}, false, query
	}
	size, sized := a.ResolvedTypeSizeOf(subject)
	if !sized {
		return DefaultConstant{}, false, true
	}
	return DefaultConstant{Kind: IntType, Lexeme: size.String(), Integer: size}, true, true
}

// layoutQuery executes a `SizeOf` read in the running specialization.
// Rules: rules/compiler/compile_time_evaluation.md — § 16.
func (x *cteExecutor) layoutQuery(expr ast.Expression) (DefaultConstant, compileTimeOutcome, bool) {
	value, known, query := x.a.sizeOfConstant(expr, x.specialization())
	if !query {
		return DefaultConstant{}, compileTimeNotConstant, false
	}
	if known {
		return value, compileTimeEvaluated, true
	}
	subject, _ := x.a.sizeOfSubject(expr, x.specialization())
	if typeMentionsGenericParameter(subject) {
		x.fail(cteTemplateDependent, expressionToken(expr), "%s depends on a type argument", expr.String())
	} else {
		x.fail(cteNotEvaluable, expressionToken(expr), "%s has no complete layout for the active target", typeDisplayName(subject))
	}
	return DefaultConstant{}, compileTimeNotConstant, true
}

// specialization is the running callable's type arguments; an evaluation that
// runs no callable has none.
// Rules: rules/compiler/monomorphization.md — § 5.3.
func (x *cteExecutor) specialization() map[string]Type {
	if len(x.frames) == 0 {
		return x.substitution
	}
	return x.frame().substitution
}

// calleeSubstitution maps the callee's generic parameters to concrete types,
// resolving arguments the running specialization itself supplies.
// Rules: rules/compiler/monomorphization.md — § 5.3.
func (x *cteExecutor) calleeSubstitution(function Function) map[string]Type {
	return composeSubstitution(function.GenericSubstitution, x.specialization())
}

// composeSubstitution applies outer to every argument of inner.
// Rules: rules/compiler/monomorphization.md — § 5.3.
func composeSubstitution(inner, outer map[string]Type) map[string]Type {
	if len(inner) == 0 || len(outer) == 0 {
		return inner
	}
	composed := make(map[string]Type, len(inner))
	for name, argument := range inner {
		composed[name] = substituteGenericType(argument, outer)
	}
	return composed
}

// ownerSubstitution maps the parameters of a generic owner to the arguments of
// one instance.
// Rules: rules/declarations/static.md — § 14.
func (a *Analyzer) ownerSubstitution(owner Type) map[string]Type {
	substitution := map[string]Type{}
	for index, parameter := range a.GenericTypeParameters(owner.Name) {
		if index < len(owner.TypeArgs) {
			substitution[parameter] = owner.TypeArgs[index]
		}
	}
	return substitution
}

// staticSubstitution is the specialization a static named here belongs to:
// the instance written at the use, or the running one.
// Rules: rules/declarations/static.md — § 14.
func (x *cteExecutor) staticSubstitution(identifier *ast.Identifier) map[string]Type {
	running := x.specialization()
	owner, generic := x.a.staticMemberOwners[identifier]
	if !generic || len(owner.TypeArgs) == 0 {
		return running
	}
	return composeSubstitution(x.a.ownerSubstitution(owner), running)
}

// SpecializeStatic is the storage of one concrete instance of a static that
// belongs to a generic type or function: its type, and its initial value when
// that depends on the type arguments.
// Rules: rules/declarations/static.md — §§ 14-15;
// rules/compiler/compile_time_evaluation.md — §§ 9, 16.
func (a *Analyzer) SpecializeStatic(static ResolvedStatic, substitution map[string]Type) ResolvedStatic {
	static.Type = SubstituteGenericType(static.Type, substitution)
	if len(substitution) == 0 || static.Initializer.established() {
		return static
	}
	if value, known := a.specializedStaticValue(static, substitution); known {
		if initializer, ok := staticInitializerOf(static.Type, value); ok {
			static.Initializer = initializer
		}
	}
	return static
}

// specializedStaticValue executes the initializer of a static in one concrete
// specialization of its owner; static.Type is already concrete.
// Rules: rules/declarations/static.md — §§ 14-15;
// rules/compiler/compile_time_evaluation.md — §§ 9, 16.
func (a *Analyzer) specializedStaticValue(static ResolvedStatic, substitution map[string]Type) (DefaultConstant, bool) {
	if static.Declaration == nil || static.Declaration.Name == nil || static.Declaration.Value == nil {
		return DefaultConstant{}, false
	}
	previousModule := a.currentModule
	a.currentModule = static.Module
	defer func() { a.currentModule = previousModule }()
	executor := newCTEExecutor(a, a.iteratorLoweringProgram)
	executor.substitution = substitution
	result := executor.evaluateStatic(static.Name, sourceTokenLocation(static.Declaration.Name.Token), static.Declaration.Value)
	if result.Failure != nil {
		return DefaultConstant{}, false
	}
	return executor.inDomain(result.Value, static.Type, static.Declaration.Name.Token, "static initial value out of range")
}

// established reports an initializer that holds a value.
// Rules: rules/declarations/static.md — § 15.
func (initializer ResolvedStaticInitializer) established() bool {
	return initializer.Aggregate || initializer.Integer != nil || initializer.Bool != nil || initializer.Scalar != nil || initializer.Variant != nil
}
