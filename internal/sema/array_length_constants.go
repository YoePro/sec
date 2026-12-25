package sema

import (
	"maps"
	"math/big"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/layout"
)

// arrayLengthValue evaluates an array length: an integer constant expression
// whose names are immutable compile-time bindings of the scope or the module.
// The current value of a mutable or loop-dependent binding is no constant.
// Rules: rules/foundations/grammar.md — § 104;
// rules/collections/collections.md — § 5.1.
func (a *Analyzer) arrayLengthValue(expression ast.Expression) (*big.Int, bool) {
	a.bindLengthNames(expression)
	if a.constantConditionReferencesMutableBinding(expression) {
		return nil, false
	}
	bindings := maps.Clone(a.registerWidthConstants[a.currentModule])
	if bindings == nil {
		bindings = map[string]*big.Int{}
	}
	maps.Copy(bindings, a.constInts)
	_ = walk.Inspect(expression, func(node any) error {
		if member, ok := node.(*ast.MemberExpression); ok {
			if value, known := a.moduleConstantValue(member); known {
				path, _ := typePathFromExpression(member)
				bindings[path] = value
			}
		}
		return nil
	})
	return a.integerConstantValueUsing(expression, bindings)
}

// bindLengthNames records each name of a length expression as a use of its
// binding, so navigation and unused-binding analysis see it.
// Rules: rules/tooling/diagnostics.md — § 22.
func (a *Analyzer) bindLengthNames(expression ast.Expression) {
	_ = walk.Inspect(expression, func(node any) error {
		if member, ok := node.(*ast.MemberExpression); ok {
			if binding, declared := a.moduleConstant(member); declared {
				a.bindDefinition(member.Property.Token, binding.Name.Token)
			}
			return nil
		}
		if name, ok := node.(*ast.Identifier); ok && name != nil {
			if symbol, exists := a.symbols.lookup(name.Value); exists {
				a.bindDefinition(name.Token, symbol.Token)
			} else if binding, declared := a.moduleImmutableBindings[a.currentModule][name.Value]; declared {
				a.bindDefinition(name.Token, binding.Name.Token)
			}
		}
		return nil
	})
}

// namedArrayLength reads `T[Count]`, which the parser cannot tell from a
// generic type with one argument, as the fixed array it denotes when Count
// names a value and no type. The reference itself is left unchanged.
// Rules: rules/foundations/grammar.md — § 104;
// rules/foundations/names_scopes_visibility.md — § 17 Name lookup order.
func (a *Analyzer) namedArrayLength(ref *ast.TypeReference) (*ast.TypeReference, bool) {
	base := ref
	for base.ElementType != nil {
		base = base.ElementType
	}
	name, ok := a.valueTypeArgument(base)
	if !ok {
		return nil, false
	}
	element := *base
	element.TypeArgs = nil
	sized := &ast.TypeReference{Token: base.TypeArgumentOpen, ArrayLengthExpression: name}
	// Dimensions are written from the outermost inwards: those before the
	// named length enclose it and those after it lie inside.
	outer, inner := []*ast.TypeReference{}, []*ast.TypeReference{}
	for level := ref; level.ElementType != nil; level = level.ElementType {
		if level.Token.Line < base.TypeArgumentOpen.Line || level.Token.Line == base.TypeArgumentOpen.Line && level.Token.Column < base.TypeArgumentOpen.Column {
			outer = append(outer, level)
		} else {
			inner = append(inner, level)
		}
	}
	result := &element
	levels := append(append(outer, sized), inner...)
	for index := len(levels) - 1; index >= 0; index-- {
		level := *levels[index]
		level.ElementType = result
		result = &level
	}
	return result, true
}

// valueTypeArgument returns the single argument of ref as an expression when
// it can only name a value.
// Rules: rules/foundations/grammar.md — § 104.
func (a *Analyzer) valueTypeArgument(ref *ast.TypeReference) (ast.Expression, bool) {
	if ref.Name == "" || len(ref.TypeArgs) != 1 || ref.TypeArgs[0] == nil {
		return nil, false
	}
	argument := ref.TypeArgs[0]
	if argument.Name == "" || argument.ElementType != nil || argument.Ref || argument.UnitOnly || argument.Unit != "" || argument.FunctionReturnType != nil || len(argument.TypeArgs) != 0 || len(argument.ConstArgs) != 0 {
		return nil, false
	}
	if _, isType := a.types[argument.Name]; isType {
		return nil, false
	}
	if _, isParameter := a.genericTypes[argument.Name]; isParameter {
		return nil, false
	}
	if dot := strings.LastIndex(argument.Name, "."); dot > 0 {
		member := &ast.MemberExpression{Token: argument.NameToken,
			Object:   &ast.Identifier{Token: argument.Token, Value: argument.Name[:dot]},
			Property: &ast.Identifier{Token: argument.NameToken, Value: argument.Name[dot+1:]}}
		_, declared := a.moduleConstant(member)
		return member, declared
	}
	name := &ast.Identifier{Token: argument.Token, Value: argument.Name}
	if _, isValue := a.symbols.lookup(name.Value); isValue {
		return name, true
	}
	_, isModuleValue := a.moduleImmutableBindings[a.currentModule][name.Value]
	return name, isModuleValue
}

// constantPath splits an immutable binding written as a member path into its module
// and its name there: `module.Name`, `Type.Name` or `module.Type.Name`. A name
// that is internal to another module or private to another type is not found.
// Rules: rules/foundations/names_scopes_visibility.md — §§ 3, 12;
// rules/declarations/static.md — §§ 8, 24.
func (a *Analyzer) constantPath(expr *ast.MemberExpression) (module, name string, ok bool) {
	path, ok := typePathFromExpression(expr)
	if !ok {
		return "", "", false
	}
	root, _, _ := strings.Cut(path, ".")
	symbol, shadowed := a.symbols.lookup(root)
	if _, own := a.moduleImmutableBindings[a.currentModule][path]; own && !shadowed {
		module, name = a.currentModule, path
	} else {
		for dot := strings.LastIndex(path, "."); dot > 0 && name == ""; dot = strings.LastIndex(path[:dot], ".") {
			if _, declared := a.moduleImmutableBindings[path[:dot]][path[dot+1:]]; declared {
				module, name = path[:dot], path[dot+1:]
			}
		}
		if name == "" || shadowed && symbol.Module != module {
			return "", "", false
		}
	}
	dot := strings.LastIndex(name, ".")
	if dot > 0 && strings.HasPrefix(name[dot+1:], "__") && (module != a.currentModule || a.currentImplTarget != name[:dot]) {
		return "", "", false
	}
	if module != a.currentModule && (strings.HasPrefix(name, "_") || strings.HasPrefix(name[dot+1:], "_")) {
		return "", "", false
	}
	return module, name, true
}

// moduleConstant finds the immutable binding a member path names.
// Rules: rules/foundations/names_scopes_visibility.md — §§ 3, 12.
func (a *Analyzer) moduleConstant(expr *ast.MemberExpression) (*ast.LetStatement, bool) {
	module, name, ok := a.constantPath(expr)
	return a.moduleImmutableBindings[module][name], ok
}

// moduleConstantValue is the integer value of the constant a member path names.
// Rules: rules/foundations/names_scopes_visibility.md — §§ 3, 12;
// rules/collections/collections.md — § 5.1.
func (a *Analyzer) moduleConstantValue(expr *ast.MemberExpression) (*big.Int, bool) {
	module, name, ok := a.constantPath(expr)
	if !ok {
		return nil, false
	}
	value, known := a.registerWidthConstants[module][name]
	if !known {
		return nil, false
	}
	return new(big.Int).Set(value), true
}

// checkStorageExtent rejects a binding whose type holds a fixed array larger
// than any object of the selected target.
// Rules: rules/collections/collections.md — §§ 5.1-5.2;
// rules/memory/layout.md — § 7(4)-(5).
func (a *Analyzer) checkStorageExtent(stmt *ast.LetStatement, typ Type) bool {
	if !holdsFixedArray(typ, 0) {
		return true
	}
	fact, planned := a.ResolvedLayoutFactOf(typ)
	if !planned || fact.Layout.Completeness != layout.LayoutInvalid || !slices.ContainsFunc(fact.Layout.Missing, func(reason string) bool {
		return strings.Contains(reason, layout.ExtentExceedsTarget)
	}) {
		return true
	}
	token := stmt.Name.Token
	if stmt.Type != nil {
		token = stmt.Type.Token
	}
	a.addErrorAtToken(token, "%s is larger than any object of the target may be", typeDisplayName(typ))
	return false
}

// holdsFixedArray reports inline fixed-array storage in typ.
// Rules: rules/collections/collections.md — § 5.2.
func holdsFixedArray(typ Type, depth int) bool {
	if depth > maxTypeSummaryDepth {
		return false
	}
	return typ.Kind == ArrayType && arrayShapeOf(typ) == ArrayShapeFixed ||
		typ.Kind == StructType && slices.ContainsFunc(typ.Fields, func(field StructField) bool { return holdsFixedArray(field.Type, depth+1) })
}
