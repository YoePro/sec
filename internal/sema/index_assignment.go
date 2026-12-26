package sema

import "sec/internal/ast"

// analyzeIndexAssignmentStatement validates replacement through any resolved
// linear collection element Place, including compiler-known list[T].
//
// Rules:
//   - rules/collections/collections.md — §8.4 "Replacement"
//   - rules/memory/borrowing.md — §§12,14.3–14.4 (projected overlap, not whole-owner read)
func (a *Analyzer) analyzeIndexAssignmentStatement(stmt *ast.AssignmentStatement, index *ast.IndexExpression, allowFallible bool) {
	targetType, _ := a.inferIndexExpression(index)
	if targetType.Kind == InvalidType {
		return
	}
	a.setResolvedIndexUse(index, ArrayIndexWrite)
	if !a.recordMapUpsert(stmt, index, allowFallible) {
		return
	}
	if a.rejectShapedMetadataWrite(index) {
		return
	}
	if packType, _ := a.inferPlaceBase(index.Left); variadicPackValue(packType) {
		// rules/declarations/functions.md section 31: neither the pack nor
		// an element reached through it is mutable source-level storage.
		a.addErrorAtToken(expressionToken(index.Left), "cannot mutate variadic parameter pack")
		return
	}
	if !a.indexAssignmentTargetIsMutable(index.Left) {
		// `Returned(ref mut x).Values[i]` has its reference's own authority.
		root, reference, viaValue := a.referenceValueRoot(index.Left)
		switch {
		case !viaValue || reference.Element == nil || reference.Element.Kind == SliceType:
			a.addErrorAtToken(expressionToken(index.Left), "cannot assign through immutable index target")
			return
		case !reference.ReferenceMutable:
			a.reportSharedReferenceWrite(expressionToken(index.Left), root, reference)
			return
		}
	}
	if place, ok := a.resolvePlace(index); ok && a.checkAssignedMutation(stmt, targetType, func() bool { return a.checkBorrowedMutationPlace(place, expressionToken(index)) }) {
		return
	}
	exprType, _ := a.inferExpressionWithExpected(stmt.Value, assignedOperandType(stmt, targetType))
	if exprType.Kind == InvalidType {
		return
	}
	assignmentType := exprType
	if stmt.Operator != "=" {
		var valid bool
		if !a.checkCompoundOperandFamily(stmt.Operator, targetType, exprType, stmt.Value) {
			return
		}
		assignmentType, valid = a.inferCompoundAssignmentType(stmt.Operator, targetType, exprType, stmt.Value)
		if !valid {
			return
		}
		a.recordResolvedCompoundAssignment(stmt, targetType, exprType)
	}
	// A constrained element checks the stored value against its contracts
	// (contracts.md § 12; MD-131): try selects ContractError, otherwise an
	// update panics on violation.
	if hasContracts(targetType) {
		if allowFallible {
			a.markContractedTryTarget(stmt)
		} else if stmt.Operator != "=" {
			a.recordCompoundContractEffect(expressionToken(index.Left), index.String(), targetType)
		}
	}
	if a.checkStorageDomainStore(stmt.Target, targetType, stmt.Value, exprType) {
		return
	}
	if a.checkAssignmentEscapesLocalReference(stmt.Target, stmt.Value) {
		return
	}
	if !a.validateMoveAssignmentTarget(stmt) {
		return
	}
	if a.checkInitializerType(targetType, assignmentType, stmt.Value) {
		if !a.validateAssignmentOwnership(stmt) {
			return
		}
		a.applyAssignmentOwnership(stmt)
		if stmt.Operator == "=" {
			a.storeInAggregate(index, stmt.Value)
		}
	}
}
