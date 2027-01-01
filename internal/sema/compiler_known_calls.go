package sema

import (
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
)

// inferValidatedCompilerKnownMemberCall resolves compiler-owned receiver and
// argument contracts before publishing a result.
// Rules: rules/compiler/compiler_known_members.md — "Lookup order";
// rules/collections/collections.md — §§6.7,13.10,13.12,14.5,14.8,15.5;
// rules/concurrency/threads.md — §43(1–4), observer wait prohibition;
// rules/concurrency/channels.md — §§18,30, consuming ticket-owned revocation;
// rules/corrections/applied/md109-core-string-materialization-correction-20261121.md — §§2.1–2.2,9.3.
func (a *Analyzer) inferValidatedCompilerKnownMemberCall(expr *ast.CallExpression) (Type, expressionValue, bool) {
	memberExpr, ok := expr.Callee.(*ast.MemberExpression)
	if !ok || memberExpr == nil || memberExpr.Property == nil {
		return Type{}, expressionValue{}, false
	}
	if _, unit := memberExpr.Object.(*ast.UnitReferenceExpression); unit {
		// `<U>.Name(...)` calls a unit function, never a compiler-known member.
		return Type{}, expressionValue{}, false
	}

	if typ, isCollection := a.collectionTypeReceiver(expr, memberExpr); isCollection {
		return a.inferCollectionWithCapacity(expr, memberExpr, typ)
	}
	owner := memberExpr.Object
	// Preserve the parser's indexed-value alternative, but do not evaluate a
	// canonical generic type owner as a value (generics.md §§9,18,20).
	if indexed, ok := owner.(*ast.IndexExpression); ok && len(memberExpr.OwnerGenericArguments) > 0 && a.expressionNamesType(indexed.Left) {
		owner = indexed.Left
	}
	if path, static := typePathFromExpression(owner); static {
		typ, exists := a.types[a.resolveTypeName(path)]
		if _, value := a.symbols.lookup("self"); path == "self" && value {
			// In an instance member, self is the receiver and not its type.
			exists = false
		}
		if exists {
			if a.rejectRetiredStringSlice(typ, memberExpr.Property.Value, memberExpr.Property.Token) {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
			}
			member, memberExists := compilerKnownMember(typ, memberExpr.Property.Value, true)
			if !memberExists || (member.Kind != CompilerKnownMethod && member.Kind != CompilerKnownAssociatedFunction) {
				return Type{}, expressionValue{}, false
			}
			a.compilerKnownMemberFacts[sourceTokenLocation(memberExpr.Property.Token)] = member
			a.bindCoreDeclaration(memberExpr.Property.Token, typ, member)
			if isCancellationContextType(typ) && a.expressionNamesType(memberExpr.Object) {
				return a.inferCancellationContextCall(expr, member)
			}
			switch member.Name {
			case "FromByteArray", "FromRuneArray", "Concat":
				return a.inferCompilerKnownStringConstructor(expr, member)
			case "FromBuffer", "WithCapacity", "Growable":
				return a.inferArenaConstructorCall(expr, member)
			case "Current":
				if member.ID == "CKM-BUILDINFO-CURRENT" {
					return a.inferBuildInfoCurrent(expr, member)
				}
			}
			return Type{}, expressionValue{}, false
		}
		if root := compilerKnownReceiverRoot(memberExpr.Object); root != nil {
			if _, isValue := a.symbols.lookup(root.Value); !isValue && !a.staticCompilerKnownPropertyReceiver(memberExpr.Object) {
				return Type{}, expressionValue{}, false
			}
		}
	}

	receiverType, _ := a.inferExpression(memberExpr.Object)
	if receiverType.Kind == InvalidType {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	lookupType := dereferenceType(receiverType)
	// Endpoint validation and conditional select preparation stay with the
	// channel producer; registry presentation must not add unconditional effects.
	// Rules: rules/concurrency/channels.md — §§16–17; rules/concurrency/select.md — §54.
	if isSenderType(lookupType) || isReceiverType(lookupType) {
		return Type{}, expressionValue{}, false
	}

	if a.rejectRetiredStringSlice(lookupType, memberExpr.Property.Value, memberExpr.Property.Token) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if a.rejectPortableThreadTerminationMember(lookupType, memberExpr.Property.Value, memberExpr.Property.Token) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if isThreadObserverType(lookupType) && memberExpr.Property.Value == "Wait" {
		a.reportThreadObserverWait(memberExpr.Property.Token)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if a.rejectThreadObserverMember(lookupType, memberExpr.Property.Value, memberExpr.Property.Token) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if lookupType.Kind == StringType && (memberExpr.Property.Value == "FromByteArray" || memberExpr.Property.Value == "FromRuneArray" || memberExpr.Property.Value == "Concat") {
		a.addErrorAtTokenWithMetadata(memberExpr.Property.Token, diagnostics.UnknownCallTarget,
			"Call string."+memberExpr.Property.Value+"(data) using the type name; the input is borrowed.",
			"string.%s is static and cannot be called through an instance", memberExpr.Property.Value)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if lookupType.Name == "map" && len(lookupType.TypeArgs) == 2 && memberExpr.Property.Value == "Set" {
		a.addErrorAtTokenWithMetadata(memberExpr.Property.Token, diagnostics.UnknownCallTarget,
			"Use indexed assignment: try "+memberExpr.Object.String()+"[key] = value (or <- for an explicit move). := is only for declarations and initialization.",
			"map has no Set method; use indexed assignment")
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	member, exists := compilerKnownMember(receiverType, memberExpr.Property.Value, false)
	// MD-150 § 3(2) / MD-153: the superseded or mistaken call form of a
	// float core or Arena headroom property names the property spelling;
	// other properties keep their own, more specific diagnostics.
	if exists && member.Kind == CompilerKnownProperty && (strings.HasPrefix(member.ID, "CKM-FLOAT-") || member.ID == arenaHasResetHeadroomID) && len(a.functions[lookupType.Name+"."+member.Name]) == 0 {
		a.compilerKnownMemberFacts[sourceTokenLocation(memberExpr.Property.Token)] = member
		a.rejectCompilerKnownPropertyCall(expr, memberExpr, lookupType, member)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if !exists || member.Kind != CompilerKnownMethod {
		return Type{}, expressionValue{}, false
	}
	// Interface requirements use ordinary overload/conformance validation.
	// Publish identity only after successful resolution in recordResolvedCall.
	// Rules: rules/declarations/interfaces.md — §§6,9.1.
	for _, requirement := range lookupType.InterfaceMethods {
		if requirement.CompilerKnownID == member.ID {
			return Type{}, expressionValue{}, false
		}
	}
	// A trusted core impl on a compiler-known primitive participates in the
	// same overload set as methods on declared nominal types. In particular,
	// byte.ToString(ByteStringFormat) must be considered before the universal
	// zero-argument/numeric-string fallback even though byte is not Named.
	//
	// Rules:
	//   - rules/compiler/compiler_known_members.md — "Lookup order"
	//   - rules/compiler/compiler_known_members.md — "User-defined ToString()"
	if len(a.functions[lookupType.Name+"."+member.Name]) > 0 && (lookupType.Named || member.Name == "ToString") {
		if member.Name != "ToString" {
			return Type{}, expressionValue{}, false
		}
		if _, replaced := a.exactUserToStringReplacement(lookupType); replaced {
			return Type{}, expressionValue{}, false
		}
		if len(expr.Arguments) > 0 {
			return Type{}, expressionValue{}, false
		}
	}
	a.compilerKnownMemberFacts[sourceTokenLocation(memberExpr.Property.Token)] = member
	a.bindCoreDeclaration(memberExpr.Property.Token, lookupType, member)
	if isProcessObserverType(lookupType) && member.Name == "Wait" {
		return a.inferProcessObserverWait(expr, memberExpr)
	}
	if isCancellationContextType(lookupType) {
		return a.inferCancellationContextCall(expr, member)
	}
	if member.MutatesReceiver() && !a.receiverGrantsMutation(memberExpr.Object, receiverType) {
		a.addErrorAtTokenWithMetadata(memberExpr.Property.Token, diagnostics.BorrowMutableAuthority,
			"Declare the collection with let mut, or pass it as ref mut.",
			"%s requires a mutable collection; %s is not mutable", member.Name, memberExpr.Object.String())
		a.explainAuthority(diagnostics.BorrowMutableAuthority, memberExpr.Property.Token, memberExpr.Object)
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if member.MutatesReceiver() {
		place, placed := a.resolvePlace(memberExpr.Object)
		if a.rejectContractBypass(receiverType, place, placed, member, memberExpr.Property.Token) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
	}
	if member.StructuralMutation && a.structurallyMutatesIteratedCollection(memberExpr.Object, member.Name, memberExpr.Property.Token) {
		return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
	}
	if member.StructuralMutation && (member.Name == "Clear" || strings.HasPrefix(member.Name, "Remove")) {
		// The elements it drops are destroyed here (collections.md § 6).
		for _, element := range lookupType.TypeArgs {
			a.noteDestroyed(element, memberExpr.Property.Token)
		}
		if lookupType.Element != nil {
			a.noteDestroyed(*lookupType.Element, memberExpr.Property.Token)
		}
	}
	if lookupType.Kind == StringViewType {
		return a.inferStringViewCall(expr, member)
	}
	if lookupType.Kind == RawPtrType || lookupType.Name == "Arena" {
		return Type{}, expressionValue{}, false
	}
	if floatCoreReceiver(lookupType) && strings.HasPrefix(member.ID, "CKM-FLOAT-") {
		return a.inferFloatCoreCall(expr, lookupType, member)
	}
	// MD-049 §§ 12(6)–12(7): a fixed-scale named receiver calls the
	// carrier's method; Normalize/Rescale/RoundTo keep the carrier result and
	// the T-producing members return T under a recorded check plan.
	decimalReceiver := lookupType
	if carrier, fixed := fixedScaleDecimalCarrier(lookupType); fixed {
		decimalReceiver = carrier
	}
	if decimalCoreReceiver(decimalReceiver) && strings.HasPrefix(member.ID, "CKM-DECIMAL") {
		if result, value, handled := a.inferDecimalCoreCall(expr, decimalReceiver, lookupType, member); handled {
			return result, value, true
		}
	}
	switch member.Name {
	case "Revoke":
		if lookupType.Name == "MessageTicket" {
			return a.inferTicketRevokeCall(expr, memberExpr, receiverType)
		}
		return Type{}, expressionValue{}, false
	case "Ok", "Err":
		return a.inferConsumingResultProjection(expr, memberExpr, receiverType, lookupType, member)
	case "Borrow", "BorrowMut", "Replace":
		if lookupType.Name == "ThreadLocal" {
			return a.inferThreadLocalCall(expr, lookupType, member)
		}
		return Type{}, expressionValue{}, false
	case "ToString":
		// The concrete type is unknown here, and with it a user ToString's effects
		// (MD-122), so no @noPanic or @noAlloc proof may rely on this call.
		if kind := dereferenceType(lookupType).Kind; (kind == GenericType || kind == InterfaceType) && !a.summaryPass && a.callGraphPathReachable {
			a.callGraph.addEffect(a.currentCallable, EffectSite{Kind: EffectMayPanicUnknownCallee, Source: expr.Token})
			a.callGraph.addArenaEffect(a.currentCallable, ArenaEffectSite{Kind: ArenaEffectUnknownCallee, Source: expr.Token, UnknownAllocation: true, OpenDispatch: true})
			if kind == GenericType {
				a.recordGenericToString(lookupType, expr.Token)
			}
		}
		if lookupType.Kind == GenericType {
			// The specialization may select a user ToString, which borrows
			// its receiver like any instance method.
			a.recordReceiverReferencePlan(Function{Name: "ToString", ImplTarget: lookupType.Name}, memberExpr.Object)
		}
		maxArguments := 0
		if isNumericType(lookupType) {
			maxArguments = 1
		}
		if !a.checkCompilerKnownCallArity(expr, typeDisplayName(lookupType)+".ToString", 0, maxArguments) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if len(expr.Arguments) == 1 {
			formatType, _ := a.inferExpressionWithExpected(expr.Arguments[0], a.types["string"])
			if formatType.Kind != StringType {
				a.addErrorAtToken(expressionToken(expr.Arguments[0]), "ToString format must be string, got %s", typeDisplayName(formatType))
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
			}
		}
		if kind := dereferenceType(lookupType).Kind; kind != GenericType && kind != InterfaceType && toStringMaterializes(member.ID, lookupType) {
			a.recordStringMaterializer(expr, true)
		}
		return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
	case "ToByteArray", "ToCharArray", "ToRuneArray", "Clear", "Reverse", "Sort", "RequestCancel", "Observe", "Start":
		if !a.checkCompilerKnownCallArity(expr, typeDisplayName(lookupType)+"."+member.Name, 0, 0) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
	case "Append", "Fill":
		if !a.checkCompilerKnownCallArity(expr, typeDisplayName(lookupType)+"."+member.Name, 1, 1) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		elementType, hasElement := compilerKnownCollectionElement(lookupType)
		if !hasElement {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if segment, isRange := expr.Arguments[0].(*ast.RangeExpression); isRange {
			// rules/collections/collections.md § 6.7: Append on an owning
			// dynamic array accepts a range segment and appends its values
			// in order, all or nothing.
			if member.ID != "CKM-DYNAMIC-ARRAY-APPEND" {
				a.addErrorAtTokenWithMetadata(segment.Token, diagnostics.ArrayRangeSegmentInvalid,
					"Only Append on an owning dynamic array T[] accepts a range; append the values one at a time.",
					"%s.%s does not accept a range", typeDisplayName(lookupType), member.Name)
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
			}
			entry, ok := a.resolveRangeSegment(segment, elementType)
			if !ok {
				return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
			}
			a.resolvedRangeAppends[expr] = entry
			return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
		}
		// MD-135 § 6.7A(6): list.Append commits a `<-` source on acceptance
		// exactly like T[].Append (both return Result[void, CollectionError]).
		if member.ID == "CKM-DYNAMIC-ARRAY-APPEND" || member.ID == "CKM-LIST-APPEND" {
			return a.inferTransactionalAppend(expr, elementType, member)
		}
		valueType, _ := a.inferExpressionWithExpected(expr.Arguments[0], elementType)
		if a.rejectImplicitBorrow(elementType, valueType, expr.Arguments[0]) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.canInitialize(elementType, valueType, expr.Arguments[0]) {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "%s value must be %s, got %s", member.Name, typeDisplayName(elementType), typeDisplayName(valueType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if member.Name == "Fill" && a.rejectNonCopyableFillElement(elementType, memberExpr.Property.Token, "Fill") {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
	case "Reserve":
		if !a.checkCompilerKnownCallArity(expr, typeDisplayName(lookupType)+".Reserve", 1, 1) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.compilerKnownUintArgument(expr.Arguments[0], "Reserve additional") {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
	case "RemoveAt":
		if !a.checkCompilerKnownCallArity(expr, typeDisplayName(lookupType)+".RemoveAt", 1, 1) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.compilerKnownCountArgument(expr.Arguments[0], "RemoveAt") {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
	case "Insert":
		if !a.checkCompilerKnownCallArity(expr, "list.Insert", 2, 2) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.compilerKnownCountArgument(expr.Arguments[0], "Insert") {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		elementType, ok := compilerKnownCollectionElement(lookupType)
		if !ok {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		// MD-135 § 6.7A(6): only Ok(true) accepts the inserted value.
		return a.inferTransactionalInsertion(expr, 1, elementType, member, true)
	case "Remove", "Contains", "IndexOf", "Add":
		if !a.checkCompilerKnownCallArity(expr, typeDisplayName(lookupType)+"."+member.Name, 1, 1) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		argumentType, ok := compilerKnownCollectionElement(lookupType)
		if lookupType.Name == "map" && len(lookupType.TypeArgs) == 2 {
			argumentType, ok = lookupType.TypeArgs[0], true
		}
		if !ok {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if member.ID == "CKM-SET-ADD" {
			// MD-135 § 6.7A(6): only Ok(true) accepts the added value; a
			// duplicate (Ok(false)) keeps it owned and never replaces or
			// destroys the stored element.
			return a.inferTransactionalInsertion(expr, 0, argumentType, member, true)
		}
		valueType, _ := a.inferExpressionWithExpected(expr.Arguments[0], argumentType)
		if !a.canInitialize(argumentType, valueType, expr.Arguments[0]) {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "%s argument must be %s, got %s", member.Name, typeDisplayName(argumentType), typeDisplayName(valueType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if !a.checkListSearch(expr, lookupType, member) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
	case "ContainsKey":
		if !a.checkCompilerKnownCallArity(expr, "map.ContainsKey", 1, 1) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		if len(lookupType.TypeArgs) != 2 {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		keyType := lookupType.TypeArgs[0]
		valueType, _ := a.inferExpressionWithExpected(expr.Arguments[0], keyType)
		if !a.canInitialize(keyType, valueType, expr.Arguments[0]) {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "ContainsKey argument must be %s, got %s", typeDisplayName(keyType), typeDisplayName(valueType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
	case "SortBy":
		if !a.checkCompilerKnownCallArity(expr, "list.SortBy", 1, 1) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		compareType, _ := a.inferExpression(expr.Arguments[0])
		if compareType.Kind != FunctionType {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "SortBy requires a comparison function, got %s", typeDisplayName(compareType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
	case "Union", "Intersection", "Difference", "SymmetricDifference":
		if !a.checkCompilerKnownCallArity(expr, "set."+member.Name, 1, 1) {
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		otherType, _ := a.inferExpressionWithExpected(expr.Arguments[0], lookupType)
		if !sameConcreteType(lookupType, otherType) {
			a.addErrorAtToken(expressionToken(expr.Arguments[0]), "%s argument must be %s, got %s", member.Name, typeDisplayName(lookupType), typeDisplayName(otherType))
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		elementType, ok := compilerKnownCollectionElement(lookupType)
		classification := CopyClassificationOf(elementType)
		if !ok || classification != CopyTrivial {
			a.addErrorAtToken(memberExpr.Property.Token, "%s requires a copyable set element type", member.Name)
			return Type{Kind: InvalidType}, expressionValue{Display: expr.String()}, true
		}
		return a.refinedCompilerKnownType(member.Result), expressionValue{Display: expr.String()}, true
	default:
		return Type{}, expressionValue{}, false
	}
}

// rejectCompilerKnownPropertyWrite rejects assignment to a compiler-known
// property such as Len, Ptr, SizeOf, Capacity or decimal Scale: these are
// read-only facts of the value (get-only in their canonical declarations),
// never storage. An ordinary struct field of the same name keeps its own
// rules.
//
// Rules:
//   - rules/compiler/compiler_known_members.md — "Legacy lowercase member spellings", `Len`, `Ptr`
//   - rules/library/core-library.md — § 10.1 (MD-082)
func (a *Analyzer) rejectCompilerKnownPropertyWrite(objectType Type, member *ast.MemberExpression) bool {
	receiver := dereferenceType(objectType)
	if receiver.Kind == InvalidType || member.Property == nil {
		return false
	}
	if _, field := lookupStructField(receiver, member.Property.Value); field {
		return false
	}
	// Observer metadata never grants mutation authority, even while the
	// selected target's Platform declaration is still unavailable.
	// Rules: rules/concurrency/threads.md §40(4–5).
	if isThreadObserverType(receiver) {
		switch member.Property.Value {
		case "ID", "Name", "Status", "Platform":
			a.addErrorAtTokenWithMetadata(member.Property.Token, diagnostics.ThreadObserverInvalidOperation,
				"Read the observer metadata without assigning to it; ThreadObserver[T] cannot change thread identity, name, lifecycle status or platform metadata.",
				"ThreadObserver property %s is read-only", member.Property.Value)
			return true
		}
	}
	known, ok := compilerKnownMember(receiver, member.Property.Value, false)
	if !ok || known.Kind != CompilerKnownProperty {
		return false
	}
	a.addErrorAtToken(member.Property.Token, "compiler-known property %s of %s is read-only", known.Name, typeDisplayName(receiver))
	return true
}

// toStringMaterializes reports that a compiler-known ToString materializes
// runtime text through the allocation context. string.ToString is identity
// (§ 54); bool, type names and the member names of an enum are static text
// (§§ 55, 59(6), 61A). Scalars, char and rune sequences, and the number of an
// encoding an open bit enum does not name materialize text from the runtime
// value (§§ 56-62). An unresolved receiver may do so.
// Rules: rules/compiler/compiler_known_members.md — §§ 52.1, 53-62, 88.
func toStringMaterializes(id string, receiver Type) bool {
	switch id {
	case "CKM-TOSTRING-STRING", "CKM-TOSTRING-BOOL":
		return false
	case "CKM-TOSTRING-BYTE-SEQUENCE":
		return false
	case "CKM-TOSTRING-VALUE":
		value := dereferenceType(receiver)
		return value.Kind == GenericType || value.Kind == InterfaceType || enumIsOpen(value)
	}
	return strings.HasPrefix(id, "CKM-TOSTRING")
}

// receiverGrantsMutation reports whether an operation may change the value
// expr names: a mutable Place, a mutable reference or a fresh temporary.
// Rules: rules/memory/borrowing.md — §§ 5.4(3), 7.
func (a *Analyzer) receiverGrantsMutation(expr ast.Expression, typ Type) bool {
	if typ.Kind == ReferenceType {
		return typ.ReferenceMutable
	}
	if place, ok := a.resolvePlace(expr); ok {
		return place.Mutable
	}
	return true
}
