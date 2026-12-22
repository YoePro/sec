package sema

import "sec/internal/ast"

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
	}
	return nil, nil
}

// inferNamedFunctionValue types a function name used as a value.
// Rules: rules/declarations/functions.md — Function values.
func (a *Analyzer) inferNamedFunctionValue(expr ast.Expression) (Type, bool) {
	name, functions := a.namedFunctionValues(expr)
	switch len(functions) {
	case 0:
		return Type{}, false
	case 1:
		a.bindDefinition(name.Token, functions[0].Token)
		if a.rejectUnsafeFunctionValue(name, functions[0]) {
			return Type{Kind: InvalidType}, true
		}
		a.recordNamedCallableIdentity(expr, functions[0])
		return functionTypeFromFunction(functions[0]), true
	}
	a.addErrorAtToken(name.Token, "ambiguous function value %s; explicit function type required", name.Value)
	return Type{Kind: InvalidType}, true
}
