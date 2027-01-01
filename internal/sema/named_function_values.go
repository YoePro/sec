package sema

import (
	"fmt"

	"sec/internal/ast"
)

// namedFunctionValues returns the accessible declarations a function name in
// value position can mean, with the name itself: `Name` in its own module, or
// `module.Name` of an imported one. A binding of the same name hides them.
// Rules: rules/declarations/functions.md — Function values;
// rules/foundations/names_scopes_visibility.md — §§ 3, 12.3, 19.
func (a *Analyzer) namedFunctionValues(expr ast.Expression) (*ast.Identifier, []Function) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		if _, bound := a.symbols.lookup(expr.Value); bound {
			return expr, nil
		}
		functions := a.functions[expr.Value]
		if len(functions) == 0 && a.currentModule != "" {
			functions = a.functions[a.currentModule+"."+expr.Value]
		}
		return expr, a.accessibleFunctions(functions)
	case *ast.MemberExpression:
		module, ok := expr.Object.(*ast.Identifier)
		if !ok || expr.Property == nil {
			return nil, nil
		}
		if _, bound := a.symbols.lookup(module.Value); bound {
			return nil, nil
		}
		if _, typ := a.types[module.Value]; typ {
			return nil, nil // a member of a type is a method, not a function value
		}
		return expr.Property, a.accessibleFunctions(a.functions[module.Value+"."+expr.Property.Value])
	case *ast.IndexExpression:
		return a.specializedFunctionValues(expr)
	}
	return nil, nil
}

// inferNamedFunctionValue types a function name used as a value.
// Rules: rules/declarations/functions.md — § 25 Function values;
// rules/declarations/generics.md — § 28.
func (a *Analyzer) inferNamedFunctionValue(expr ast.Expression) (Type, bool) {
	name, functions := a.namedFunctionValues(expr)
	switch len(functions) {
	case 0:
		if specialized, ok := expr.(*ast.IndexExpression); ok && a.rejectFunctionSpecialization(specialized) {
			return Type{Kind: InvalidType}, true
		}
		return Type{}, false
	case 1:
		a.bindDefinition(name.Token, functions[0].Token)
		if (len(functions[0].GenericParameters) > 0 || functions[0].GenericTypePack != "") && len(functions[0].GenericSubstitution) == 0 {
			a.addErrorAtTokenWithMetadata(name.Token, "",
				fmt.Sprintf("Write %s[...] with a type for every parameter, or call it.", name.Value),
				"generic function %s is not one value: its type parameters have no arguments here", name.Value)
			return Type{Kind: InvalidType}, true
		}
		if a.rejectUnsafeFunctionValue(name, functions[0]) {
			return Type{Kind: InvalidType}, true
		}
		a.selectFunctionValue(expr, name, functions[0])
		return functionTypeFromFunction(functions[0]), true
	}
	a.addErrorAtToken(name.Token, "ambiguous function value %s; explicit function type required", name.Value)
	return Type{Kind: InvalidType}, true
}

// overloadedFunctionValue selects the overload a name means where a callable
// type is expected. A name of one function needs no context, and a named
// callable type selects by its signature.
// Rules: rules/declarations/functions.md — §§ 19, 25; rules/declarations/lambda-functions.md — §§ 10, 48.2.
func (a *Analyzer) overloadedFunctionValue(expr ast.Expression, expected Type) (Type, bool) {
	if expected.Kind != FunctionType {
		return Type{}, false
	}
	if _, functions := a.namedFunctionValues(expr); len(functions) < 2 {
		return Type{}, false
	}
	expected.Named, expected.Declared, expected.NamedBase, expected.ExplicitlyNonCopyable = false, false, nil, false
	return a.resolveFunctionValueInitializer(expected, expr)
}

// selectFunctionValue records the function one expression names as a value. A
// specialization is a demand like a call of it, and is kept by expression
// because one that still depends on the enclosing template's parameters has no
// concrete identity yet.
// Rules: rules/declarations/generics.md — § 28;
// rules/compiler/monomorphization.md — §§ 6.1–6.4, 16.6;
// rules/analysis/closure_analysis.md — "Named functions".
func (a *Analyzer) selectFunctionValue(expr ast.Expression, name *ast.Identifier, function Function) {
	if len(function.GenericSubstitution) > 0 && !a.summaryPass {
		a.functionValueInstances[expr] = function
	}
	if !a.summaryPass {
		a.namedFunctionTargets[expr] = function
		a.expressionTypes[expr] = functionTypeFromFunction(function)
	}
	a.recordGenericInstantiation(function, name.Token)
	a.recordNamedCallableIdentity(expr, function)
}

// functionTypeArguments returns the type arguments of `Name[types]`.
// Rules: rules/declarations/generics.md — § 28.
func functionTypeArguments(expr *ast.IndexExpression) ([]*ast.TypeReference, bool) {
	if len(expr.TypeArguments) > 0 {
		return expr.TypeArguments, true
	}
	argument, ok := typeReferenceFromIndex(expr.Index)
	return []*ast.TypeReference{argument}, ok
}

// specializedFunctionValues returns the concrete specializations that
// `Name[types]` can mean as a value. Every generic parameter needs its
// argument, because a value has no call arguments to infer from.
// Rules: rules/declarations/generics.md — §§ 14, 28;
// rules/declarations/functions.md — § 25;
// rules/compiler/monomorphization.md — §§ 6.1–6.4, 16.6.
func (a *Analyzer) specializedFunctionValues(expr *ast.IndexExpression) (*ast.Identifier, []Function) {
	if _, nested := expr.Left.(*ast.IndexExpression); nested {
		return nil, nil
	}
	name, templates := a.namedFunctionValues(expr.Left)
	if len(templates) == 0 {
		return name, nil
	}
	arguments, ok := functionTypeArguments(expr)
	if !ok {
		return name, nil
	}
	var types []Type
	var instances []Function
	for _, template := range templates {
		if template.GenericTypePack != "" || len(template.GenericParameters) != len(arguments) {
			continue
		}
		if types == nil {
			for _, argument := range arguments {
				typ, resolved := a.resolveType(argument)
				if !resolved || typ.Kind == InvalidType {
					return name, nil
				}
				types = append(types, typ)
			}
		}
		substitution := genericInferenceBindings(template)
		for index, parameter := range template.GenericParameters {
			substitution[parameter] = types[index]
		}
		if instance := a.instantiateGenericFunction(template, substitution); instance.GenericConstraintFailure == nil {
			instances = append(instances, instance)
		}
	}
	return name, instances
}

// rejectFunctionSpecialization explains why `Name[types]` names no concrete
// function. It reports false when Name is no function at all.
// Rules: rules/declarations/generics.md — §§ 14, 28;
// rules/declarations/functions.md — § 25.
func (a *Analyzer) rejectFunctionSpecialization(expr *ast.IndexExpression) bool {
	if _, nested := expr.Left.(*ast.IndexExpression); nested {
		return false
	}
	name, templates := a.namedFunctionValues(expr.Left)
	if len(templates) == 0 {
		return false
	}
	arguments, ok := functionTypeArguments(expr)
	if !ok {
		a.addErrorAtToken(expressionToken(expr.Index), "function %s takes type arguments in brackets, and %s is not a type", name.Value, expr.Index.String())
		return true
	}
	generic := -1
	for _, template := range templates {
		if template.GenericTypePack != "" {
			a.addErrorAtToken(name.Token, "function %s has a type pack and cannot be used as a function value", name.Value)
			return true
		}
		if len(template.GenericParameters) == 0 {
			continue
		}
		generic = len(template.GenericParameters)
		if generic != len(arguments) {
			continue
		}
		substitution := genericInferenceBindings(template)
		for index, parameter := range template.GenericParameters {
			typ, resolved := a.resolveType(arguments[index])
			if !resolved || typ.Kind == InvalidType {
				return true
			}
			substitution[parameter] = typ
		}
		if failure := a.genericFunctionConstraintFailure(template, substitution); failure != nil {
			a.addErrorAtToken(name.Token, "type %s does not satisfy constraint %s for %s", typeDisplayName(failure.Argument), typeDisplayName(failure.Interface), failure.Parameter)
			return true
		}
	}
	if generic < 0 {
		a.addErrorAtToken(expr.Token, "function %s is not generic and takes no type arguments", name.Value)
	} else {
		plural := "s"
		if generic == 1 {
			plural = ""
		}
		a.addErrorAtToken(name.Token, "function value %s needs %d type argument%s, got %d", name.Value, generic, plural, len(arguments))
	}
	return true
}
