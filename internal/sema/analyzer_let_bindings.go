package sema

import (
	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// analyzeLetStatement resolves binding types, initializer compatibility,
// default synthesis, ownership and immutable scalar evidence.
// Rules: rules/types/types.md — Variable declarations; rules/types/default_values.md — Mutable declarations;
// rules/types/units.md — Exact fixed conversions; rules/memory/ownership.md — Ownership transfer.
// rules/memory/destruction.md — §6.1(1) (success-only destruction responsibility).
func (a *Analyzer) analyzeLetStatement(stmt *ast.LetStatement) {
	if a.rejectRecoveredStatement(stmt) {
		return
	}
	if _, lambda := stmt.Value.(*ast.LambdaExpression); lambda && stmt.Name != nil {
		// lambda-functions.md § 33: the binding does not exist while its
		// lambda is created, so a self-reference gets a focused diagnostic.
		if a.lambdaInitializerNames == nil {
			a.lambdaInitializerNames = map[string]bool{}
		}
		name := stmt.Name.Value
		if !a.lambdaInitializerNames[name] {
			a.lambdaInitializerNames[name] = true
			defer delete(a.lambdaInitializerNames, name)
		}
	}
	errorsBefore := len(a.errors)
	defer a.recordStringBindingLength(stmt, errorsBefore)
	defer a.recordLifetimeBinding(stmt, errorsBefore)
	if stmt != nil && stmt.Static && a.inFunctionBody {
		if reference, ok := stmt.Value.(*ast.RefExpression); ok && reference != nil {
			a.dropStaticHolderBorrow(reference)
		}
		a.validateStaticInitializerExpression(stmt.Name.Value, stmt.Value, stmt.Name.Token, nil)
	}
	var declaredType Type
	var ok bool
	inlineContract := a.rejectStorageSiteContract(stmt.Contract, "variable", stmt.Name.Value)

	if stmt.Type != nil && stmt.Type.UnitOnly && stmt.Value != nil {
		declaredType, ok = a.resolveUnitOnlyType(stmt.Type)
	} else if stmt.Type != nil {
		declaredType, ok = a.resolveType(stmt.Type)
	} else if stmt.Value != nil {
		declaredType, _ = a.inferExpression(stmt.Value)
		if declaredType.Kind == ReferenceType && !declaredType.ReferenceMutable && declaredType.Element != nil {
			// `let view := ref owner` of an owning T[] holds a slice over every
			// element, like the written type ref T[] (collections.md § 7.3).
			referent := referenceReferent(*declaredType.Element)
			declaredType.Element = &referent
		}
		ok = declaredType.Kind != InvalidType
		// rules/types/types.md "Unsuffixed literal inference": an untyped
		// integer literal without context becomes int (or its suffix family),
		// whose target-selected range it must fit.
		if ok && (declaredType.Kind == IntType || declaredType.Kind == UintType) && isUntypedNumericExpression(stmt.Value) {
			canonical := declaredType
			if known, exists := a.types[declaredType.Name]; exists && !declaredType.Named {
				canonical = known
			}
			a.checkIntegerExpressionRange(canonical, stmt.Value)
		}
	}
	if ok && stmt.Contract != nil && !inlineContract {
		a.checkContractLiteralBounds(declaredType, stmt.Contract)
		declaredType = a.applyContracts(declaredType, stmt.Contract)
	}
	if ok && declaredType.Kind == VoidType {
		token := stmt.Name.Token
		if stmt.Type != nil {
			token = stmt.Type.Token
		}
		a.addErrorAtToken(token, "variable %s cannot have type void; void is only valid as a function result or in an explicitly permitted type argument", stmt.Name.Value)
		ok = false
	}
	if ok && !a.checkStorageExtent(stmt, declaredType) {
		ok = false
	}
	if ok && !a.validateThreadLocalKeyStorage(stmt, declaredType) {
		ok = false
	}
	if ok && stmt.Value == nil && stmt.Mutable && stmt.Address == nil && !a.synthesizeMutableDefault(stmt, declaredType) {
		ok = false
	}

	defined := false
	if ok {
		if isBareSliceType(declaredType) {
			token := stmt.Name.Token
			if stmt.Type != nil {
				token = stmt.Type.Token
			} else if stmt.Value != nil {
				token = expressionToken(stmt.Value)
			}
			a.addErrorAtToken(token, "bare slice type %s must be used behind ref", typeDisplayName(declaredType))
			ok = false
		}
	}
	if !ok && stmt.Name != nil {
		// Keep a poisoned binding after an invalid initializer. Later references
		// then retain the root diagnostic instead of becoming unrelated
		// "undefined variable" errors.
		defined = a.defineOrReuseStaticSymbol(stmt.Name.Value, Type{Kind: InvalidType}, stmt.Mutable, stmt.Name.Token)
		if defined {
			a.assigned[stmt.Name.Value] = true
		}
	}
	if ok {
		defined = a.defineOrReuseStaticSymbol(stmt.Name.Value, declaredType, stmt.Mutable, stmt.Name.Token)
		if defined && stmt.Value == nil && isEmptyStateUnion(declaredType) {
			a.recordEmptyUnionDeclaration(stmt.Name.Token)
		}
		if defined {
			if stmt.Static {
				symbol := a.symbols.get(stmt.Name.Value)
				symbol.Storage = StorageOriginStatic
				symbol.Local = false
				a.symbols.set(stmt.Name.Value, symbol)
			}
			a.assigned[stmt.Name.Value] = stmt.Value != nil
			if stmt.Address != nil {
				a.analyzeAddressedLetStatement(stmt, declaredType)
			}
			a.recordStaticBinding(stmt, a.symbols.get(stmt.Name.Value))
		}
	}

	if ok && stmt.Value == nil && !stmt.Mutable && stmt.Address == nil {
		a.reportImmutableRequiresInitializer(stmt.Name, stmt.Type)
		return
	}

	if !ok || stmt.Value == nil || stmt.Type == nil {
		// A poisoned binding retains the original diagnostic, but an invalid
		// initializer must not commit ownership transfers from its sources.
		// Rules: rules/memory/copy_move.md — §§10,12.1(2–3).
		if ok && defined && stmt.Value != nil {
			referenceOrigin, hasReferenceOrigin := a.localReferenceOriginForTransfer(stmt.Value)
			if !a.validateLetOwnership(stmt) {
				return
			}
			if typeCarriesReferenceOrigin(declaredType) {
				a.updateReferenceSymbolOrigin(stmt.Name.Value, declaredType)
			}
			a.applyLetOwnership(stmt)
			a.bindBorrowHoldersFromExpression(stmt.Value, stmt.Name.Value)
			a.markLocalRefContainerFromValue(stmt.Name.Value, stmt.Value)
			if hasReferenceOrigin {
				a.localRefContainers[stmt.Name.Value] = referenceOrigin
			}
			a.recordBoundCallableIdentity(stmt.Name.Value, stmt.Value)
			a.recordResultConstruction(stmt)
			a.setConstInt(stmt.Name.Value, stmt.Value)
			a.recordFloatingBindingConstant(stmt.Name.Value, stmt.Value)
			a.recordDecimalBindingConstant(stmt.Name.Value, stmt.Value)
			a.recordQuantityBindingConstant(stmt.Name.Value, stmt.Value)
			a.recordIntegerBindingInterval(stmt.Name.Value, stmt.Value)
			a.recordAtomicOrderBinding(stmt.Name.Value, stmt.Value)
			a.recordRawPointerNullBinding(stmt.Name.Value, stmt.Value)
			a.recordArenaHeadroomBinding(stmt.Name.Value, stmt.Value)
			a.recordRawPointerOriginBinding(stmt.Name.Value, stmt.Value)
			a.recordOwnedCleanupInitialization(stmt, errorsBefore)
		}
		if ok && defined && stmt.Value == nil && stmt.Mutable {
			// An owned union declared empty keeps a registration template for
			// its assignments (default_values.md § 33(5)).
			a.recordOwnedCleanupInitialization(stmt, errorsBefore)
		}
		return
	}

	// Reanalysis may receive the same mutated AST; rebuild compact facts
	// from the current declared type rather than retaining old plan identities.
	if stmt.SynthesizedDefault && needsCompactArenaDefault(DefaultValueOf(declaredType)) {
		if _, exists := a.compactArenaDefaults[stmt.Value]; !exists {
			stmt.Value = a.defaultExpression(DefaultValueOf(declaredType), declaredType, stmt.Name.Token)
		}
	}
	if stmt.SynthesizedDefault && a.lostSynthesizedType(stmt.Value, declaredType) {
		stmt.Value = a.defaultExpression(DefaultValueOf(declaredType), declaredType, stmt.Name.Token)
		a.recordSynthesizedDefaultTypes(stmt.Value, declaredType)
	}
	var exprType Type
	if typ, compact := a.recordCompactArenaDefault(stmt.Value); compact {
		exprType = typ
	}
	if stmt.SynthesizedDefault && declaredType.Kind == ArrayType && arrayShapeOf(declaredType) == ArrayShapeFixed && !a.materializedArenaArrayDefault(stmt.Value, declaredType) {
		// SEC-MLIR Package 14 sections 24-26: the compact DefaultResolution is
		// authoritative. The bounded legacy ArrayLiteral may be empty for large N
		// and must never be reinterpreted as a user-written zero-length literal.
		exprType = declaredType
		a.expressionTypes[stmt.Value] = declaredType
	}
	if exprType.Kind == "" && declaredType.Kind == FunctionType {
		if fnType, resolved := a.resolveFunctionValueInitializer(declaredType, stmt.Value); resolved {
			exprType = fnType
		}
	}
	if exprType.Kind == "" && declaredType.Kind == ResultType {
		if resultType, resolved := a.resolveResultValueInitializer(declaredType, stmt.Value); resolved {
			exprType = resultType
		}
	}
	if exprType.Kind == "" {
		exprType, _ = a.inferExpressionWithExpected(stmt.Value, declaredType)
	}
	if exprType.Kind == InvalidType {
		return
	}

	if defined && typeCarriesReferenceOrigin(declaredType) && typeCarriesReferenceOrigin(exprType) {
		declaredType = referenceTypeWithOrigin(declaredType, exprType)
		a.updateReferenceSymbolOrigin(stmt.Name.Value, declaredType)
	}

	if a.checkCompileTimeContractExpression(declaredType, stmt.Value) {
		return
	}

	if a.checkInitializerType(declaredType, exprType, stmt.Value) && defined {
		referenceOrigin, hasReferenceOrigin := a.localReferenceOriginForTransfer(stmt.Value)
		if !a.validateLetOwnership(stmt) {
			return
		}
		a.applyLetOwnership(stmt)
		a.bindBorrowHoldersFromExpression(stmt.Value, stmt.Name.Value)
		a.markLocalRefContainerFromValue(stmt.Name.Value, stmt.Value)
		if hasReferenceOrigin {
			a.localRefContainers[stmt.Name.Value] = referenceOrigin
		}
		a.recordBoundCallableIdentity(stmt.Name.Value, stmt.Value)
		a.recordResultConstruction(stmt)
		a.setConstInt(stmt.Name.Value, stmt.Value)
		a.recordFloatingBindingConstant(stmt.Name.Value, stmt.Value)
		a.recordDecimalBindingConstant(stmt.Name.Value, stmt.Value)
		a.recordQuantityBindingConstant(stmt.Name.Value, stmt.Value)
		a.recordIntegerBindingInterval(stmt.Name.Value, stmt.Value)
		a.recordAtomicOrderBinding(stmt.Name.Value, stmt.Value)
		a.recordRawPointerNullBinding(stmt.Name.Value, stmt.Value)
		a.recordArenaHeadroomBinding(stmt.Name.Value, stmt.Value)
		a.recordRawPointerOriginBinding(stmt.Name.Value, stmt.Value)
		a.recordOwnedCleanupInitialization(stmt, errorsBefore)
	}
}

// materializedArenaArrayDefault reports a synthesized fixed-array default
// whose elements contain a builtin Arena and are all materialized: one
// compact element default cannot give each element its own fresh domain, so
// the per-element literal is analyzed like a written one and every Arena {}
// gets its own default-creation plan. A larger array keeps the compact
// default, which Semantic IR rejects as a named boundary.
// Rules: rules/memory/arena.md — § 131(4), (15); rules/types/default_values.md — § 65B(3).
func (a *Analyzer) materializedArenaArrayDefault(value ast.Expression, declared Type) bool {
	literal, ok := value.(*ast.ArrayLiteral)
	length, fixed := exactFixedArrayLength(declared)
	if !ok || !fixed || !DefaultResolutionHasArena(DefaultValueOf(declared)) {
		return false
	}
	return length.IsInt64() && int64(len(literal.Elements)) == length.Int64()
}

// lostSynthesizedType reports a materialized default of a generic instance
// whose recorded types belong to an earlier analysis of the same tree. Its
// syntax names only the template, so the default has to be built again.
// Rules: rules/types/default_values.md — §§ 18, 20;
// rules/declarations/generics.md — §§ 18, 25.
func (a *Analyzer) lostSynthesizedType(value ast.Expression, declared Type) bool {
	if len(declared.TypeArgs) == 0 && declared.Kind != ArrayType && declared.Kind != StructType {
		return false
	}
	switch value := value.(type) {
	case *ast.StructLiteral:
		_, recorded := a.synthesizedStructTypes[value]
		return !recorded
	case *ast.ArrayLiteral:
		_, recorded := a.expressionTypes[value]
		return !recorded
	}
	return false
}

// synthesizeMutableDefault gives a mutable declaration without an initializer
// its type's default value. It reports a type that has none, except a union,
// which starts empty.
// Rules: rules/types/default_values.md — "Diagnostics", § 33.
func (a *Analyzer) synthesizeMutableDefault(stmt *ast.LetStatement, declaredType Type) bool {
	stmt.Value = a.defaultExpression(DefaultValueOf(declaredType), declaredType, stmt.Name.Token)
	stmt.SynthesizedDefault = stmt.Value != nil
	if a.cteProbe && stmt.SynthesizedDefault {
		a.probeDefaults = append(a.probeDefaults, stmt)
	}
	a.recordSynthesizedDefaultTypes(stmt.Value, declaredType)
	if stmt.Value != nil || declaredType.Kind == UnionType {
		return true
	}
	start := len(a.errors)
	// rules/types/default_values.md, "Diagnostics": an ambiguous
	// nearest-to-zero tie keeps types.ambiguous-implicit-default.
	if id, help, reason, ambiguous := noDefaultDiagnostic(declaredType); ambiguous {
		a.addErrorAtTokenWithMetadata(stmt.Name.Token, id, "provide an explicit initializer or "+help, "mutable variable %s requires an initializer because %s", stmt.Name.Value, reason)
	} else {
		a.addErrorAtTokenWithMetadata(stmt.Name.Token, diagnostics.NoDefaultValue, "provide an explicit initializer", "mutable variable %s of type %s requires an initializer because the type has no default value", stmt.Name.Value, typeDisplayName(declaredType))
	}
	a.relateMissingDefault(start, declaredType, lexer.Token{})
	return false
}
