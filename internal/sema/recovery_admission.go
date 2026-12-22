package sema

import (
	"reflect"

	"sec/internal/ast"
	astwalk "sec/internal/ast/walk"
)

// recoveryAdmissionKey separates a construct's executable/header inputs from
// its complete syntax, including independently analyzable statement bodies.
// Rules: rules/compiler/parser_recovery.md §§15,76.2–76.4.
type recoveryAdmissionKey struct {
	node   any
	bodies bool
}

// recoveryInvalid checks syntax before any semantic side effects. An invalid
// child poisons the entire operation, not just the argument encountered last.
// Header checks stop at bodies; complete expression checks include lambda,
// block and handler bodies so malformed callable creation cannot consume captures.
// Every AST Invalid flag and recovery placeholder is covered structurally; token
// and semantic metadata are never traversed. Memoization is request-local and
// avoids quadratic rescans of long expressions. The source AST is never changed.
// Rules: rules/compiler/parser_recovery.md §§14–15,76.2–76.4.
func (a *Analyzer) recoveryInvalid(root any, bodies bool) bool {
	if a.recoveryAdmission == nil {
		a.recoveryAdmission = map[recoveryAdmissionKey]bool{}
	}
	var visit func(reflect.Value) bool
	visit = func(value reflect.Value) bool {
		if !value.IsValid() {
			return false
		}
		if value.Kind() == reflect.Interface {
			if value.IsNil() {
				return false
			}
			return visit(value.Elem())
		}
		if value.Kind() == reflect.Pointer {
			if value.IsNil() {
				return false
			}
			if value.Type().Elem().PkgPath() != reflect.TypeOf(ast.Program{}).PkgPath() {
				return false
			}
			a.checkAnalysisCancellation()
			node := value.Interface()
			// An expression is one atomic semantic input even when it owns
			// a body (lambda, spawn or block expression). Only statement
			// bodies form independent recovery traversal boundaries.
			if _, expression := node.(ast.Expression); expression && !bodies {
				return a.recoveryInvalid(node, true)
			}
			if _, block := node.(*ast.BlockStatement); block && !bodies {
				return false
			}
			key := recoveryAdmissionKey{node, bodies}
			if invalid, known := a.recoveryAdmission[key]; known {
				return invalid
			}
			// Source ASTs are DAGs; tolerate a cycle in a programmatic tree.
			a.recoveryAdmission[key] = false
			invalid := false
			switch node := node.(type) {
			case *ast.InvalidExpression, *ast.InvalidPattern, *ast.InvalidStatement,
				*ast.InvalidDeclaration, *ast.InvalidMember, *ast.RecoveryInfo:
				invalid = true
			case *ast.Parameter:
				invalid = node.Name == nil || node.Name.Value == "" || node.Type == nil
			case *ast.FunctionDeclaration:
				invalid = node.Name == nil || node.Name.Value == ""
			case *ast.LetStatement:
				invalid = node.Name == nil || node.Name.Value == ""
			}
			invalid = invalid || visit(value.Elem())
			a.recoveryAdmission[key] = invalid
			return invalid
		}
		switch value.Kind() {
		case reflect.Struct:
			if value.Type().PkgPath() != reflect.TypeOf(ast.Program{}).PkgPath() {
				return false
			}
			for i := 0; i < value.NumField(); i++ {
				field := value.Field(i)
				if value.Type().Field(i).Name == "Invalid" && field.Kind() == reflect.Bool && field.Bool() {
					return true
				}
				if visit(field) {
					return true
				}
			}
		case reflect.Slice:
			for i := 0; i < value.Len(); i++ {
				if visit(value.Index(i)) {
					return true
				}
			}
		}
		return false
	}
	return visit(reflect.ValueOf(root))
}

// recoveredExpression records only ErrorType. In particular it must not run
// inference's usual call, ownership, unsafe, allocation or provenance recorders,
// nor stringify a partially missing tree just to obtain a display label.
// Rules: rules/compiler/parser_recovery.md §§15,76.2(2),76.4.
func (a *Analyzer) recoveredExpression(expr ast.Expression) (Type, expressionValue) {
	typ := Type{Kind: InvalidType}
	if a.expressionTypes == nil {
		a.expressionTypes = map[ast.Expression]Type{}
	}
	if expr != nil {
		a.expressionTypes[expr] = typ
	}
	return typ, expressionValue{}
}

// rejectRecoveredStatement quarantines an incomplete executable operation
// before transfer, cleanup, mutation or flow publication. Bodies have their own
// statement boundaries. Declaration/member recovery stays with its specialized
// registrar so stable valid siblings retain their symbols. A named binding
// keeps only a poisoned symbol, suppressing dependent undefined-name errors.
// Rules: rules/compiler/parser_recovery.md §§15,76.2–76.4.
func (a *Analyzer) rejectRecoveredStatement(statement ast.Statement) bool {
	switch statement.(type) {
	case *ast.InvalidStatement, *ast.InvalidDeclaration,
		*ast.FunctionDeclaration, *ast.TypeDeclStatement, *ast.UnitDeclStatement,
		*ast.EnumDeclaration, *ast.InterfaceDeclaration, *ast.ImplStatement,
		*ast.StructStatement, *ast.LetGroupStatement:
		return false
	}
	if !a.recoveryInvalid(statement, false) {
		return false
	}
	a.recordRecoveredExpressionTypes(statement)
	if binding, ok := statement.(*ast.LetStatement); ok && binding.Name != nil {
		if a.defineOrReuseStaticSymbol(binding.Name.Value, Type{Kind: InvalidType}, binding.Mutable, binding.Name.Token) {
			a.assigned[binding.Name.Value] = true
		}
	}
	return true
}

// recordRecoveredExpressionTypes preserves editor ErrorType facts on the
// original syntax pointers without inferring any child of a quarantined input.
// Valid places and declarations inside it keep effect-free editor previews.
// Rules: rules/compiler/parser_recovery.md §§15,76.2(1)–(2),76.4.
func (a *Analyzer) recordRecoveredExpressionTypes(root any) {
	_ = astwalk.Inspect(root, func(node any) error {
		if expression, ok := node.(ast.Expression); ok && a.recoveryInvalid(expression, true) {
			a.recoveredExpression(expression)
		}
		a.recordRecoveryPreview(node)
		return nil
	})
}
