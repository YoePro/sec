package sema

import "sec/internal/ast"

// bindBorrowHoldersFromExpression transfers the expression's retained borrows
// to the receiving binding, including every continuing recovery origin. It
// preserves Arena backing loans and does not infer a new lifetime or provider.
// Rules: rules/memory/borrowing.md §§8.1–8.2; rules/memory/lifetime_analysis.md §11;
// rules/memory/arena.md §§10,38,44; rules/errors/errorhandling.md §§21–22.
func (a *Analyzer) bindBorrowHoldersFromExpression(expr ast.Expression, holder string) {
	if a.bindStringViewBorrow(holder, expr) {
		return
	}
	if holder == "" || expr == nil {
		return
	}
	switch expr := expr.(type) {
	case *ast.RefExpression:
		a.registerBorrow(holder, expr)
	case *ast.TryExpression:
		if origin, ok := a.expressionReferenceOrigins[expr]; ok {
			a.registerBorrowFromReturnedOrigin(holder, origin, expr.Token)
		}
	case *ast.LambdaExpression:
		a.registerLambdaBorrowCaptures(holder, expr)
	case *ast.Identifier:
		a.transferBorrowHolderFromExpression(expr, holder)
	case *ast.BlockExpression:
		// grammar.md § 67A(6): the binding takes over the borrows the
		// block's result carries.
		a.transferBorrowHolder((&blockExpressionFrame{open: expr.Open}).holder(), holder)
	case *ast.StructLiteral:
		for _, field := range expr.Fields {
			if field != nil {
				a.bindBorrowHoldersFromExpression(field.Value, holder)
			}
		}
	case *ast.ArrayLiteral:
		for _, element := range expr.Elements {
			a.bindBorrowHoldersFromExpression(element, holder)
		}
	case *ast.OkExpression:
		if expr.Value != nil {
			a.bindBorrowHoldersFromExpression(expr.Value, holder)
		}
	case *ast.ErrExpression:
		if expr.Value != nil {
			a.bindBorrowHoldersFromExpression(expr.Value, holder)
		}
	case *ast.SpreadExpression:
		a.bindBorrowHoldersFromExpression(expr.Value, holder)
	case *ast.BitExtractionExpression:
		a.bindBorrowHoldersFromExpression(expr.Value, holder)
	case *ast.ConversionExpression:
		a.bindBorrowHoldersFromExpression(expr.Value, holder)
	case *ast.CallExpression:
		if member, ok := expr.Callee.(*ast.MemberExpression); ok && member.Property != nil && member.Property.Value == "FromBuffer" &&
			a.expressionNamesType(member.Object) && len(expr.Arguments) == 1 {
			// rules/memory/arena.md; correction29.md: borrowed backing is
			// held exclusively by the Arena owner until Release/destruction.
			if place, placeOK := a.resolvePlace(expr.Arguments[0]); placeOK {
				for _, alternative := range placeOriginAlternatives(place) {
					a.borrows[alternative.Root] = append(a.borrows[alternative.Root], borrowRecord{
						Root: alternative.Root, Place: alternative, Holder: holder, Kind: mutableBorrow, Token: expr.Token,
					})
				}
				return
			}
		}
		if origin, ok := a.expressionReferenceOrigins[expr]; ok {
			a.registerBorrowFromReturnedOrigin(holder, origin, expr.Token)
		}
	case *ast.MemberExpression:
		if origin, ok := a.expressionReferenceOrigins[expr]; ok {
			a.registerBorrowFromReturnedOrigin(holder, origin, expr.Token)
		}
	}
}
