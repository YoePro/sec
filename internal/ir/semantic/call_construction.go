package semantic

import (
	"sec/internal/ast"
	"sec/internal/sema"
	"strings"
)

// buildCall consumes the selected Sema target and rejects unavailable method
// dispatch before attempting any direct-call lowering.
// Rules: rules/compiler/semantic_ir.md — resolved call facts;
// rules/declarations/interfaces.md — §6; compiler_pipeline.md — lowering prerequisites.
func (fb *functionBuilder) buildCall(call *ast.CallExpression) (builtValue, error) {
	// Expression arms use the same Sema-owned testing operation and invocation
	// boundary as statements (testing.md §§ 12–14, 21, 33.2–33.3).
	if operation, ok := fb.owner.analyzer.ResolvedTestingOperationOf(call); ok {
		if operation.Kind == sema.TestingOperationRun {
			return fb.buildTestingRun(call, operation)
		}
		return builtValue{}, fb.buildTestingOperation(call, operation)
	}
	if boundary, ok := fb.dynamicArrayMemberBoundary(call); ok {
		return builtValue{}, boundary
	}
	if value, handled, err := fb.buildArenaCall(call); handled {
		return value, err
	}
	if plan, materialized := fb.owner.analyzer.ResolvedRuneArrayMaterializationOf(call); materialized {
		if member, ok := call.Callee.(*ast.MemberExpression); ok {
			return fb.buildRuneArrayMaterialization(call, member, plan)
		}
	}
	if plan, materialized := fb.owner.analyzer.ResolvedStringArrayMaterializationOf(call); materialized {
		if member, ok := call.Callee.(*ast.MemberExpression); ok {
			return fb.buildStringArrayMaterialization(call, member, plan)
		}
	}
	if boundary, ok := fb.coreArrayMaterializationBoundary(call); ok {
		return builtValue{}, boundary
	}
	if plan, rounded := fb.owner.analyzer.RoundedConversionOf(call); rounded {
		// MD-047: units.md § 30.
		return fb.buildRoundedConversion(call, call.Arguments[0], plan)
	}
	if fb.owner.analyzer.IsTypePackForward(call) {
		return fb.buildPackForward(call)
	}
	if snapshot, current := fb.owner.analyzer.BuildInfoCurrentOf(call); current {
		return fb.buildBuildInfoCurrent(call, snapshot)
	}
	if value, handled, err := fb.buildAtomicObjectCall(call); handled {
		return value, err
	}
	if value, handled, err := fb.buildAtomicConstructor(call); handled {
		return value, err
	}
	// MD-049: a proven constant conversion into a named decimal type is a
	// const.decimal on the target's grid.
	if pair, constant := fb.owner.analyzer.ResolvedDecimalConstantConversionOf(call); constant {
		if target, typed := fb.owner.analyzer.ResolvedTypeOf(call); typed {
			typeID, err := fb.owner.internType(target)
			if err != nil {
				return builtValue{}, err
			}
			decimal, err := fb.decimalFromSemaConstant(sema.DefaultConstant{Decimal: &pair, Lexeme: call.String()}, typeID)
			if err != nil {
				return builtValue{}, err
			}
			return fb.result(Operation{Kind: OpConstDecimal, Decimal: &decimal, Location: location(call.Token)}, typeID), nil
		}
	}
	if fb.owner.analyzer.IsStringSubrangeCall(call) && fb.owner.maxPackage >= stringValuePackage {
		return fb.buildStringSubrange(call)
	}
	if fb.owner.analyzer.IsStringLengthCall(call) && fb.owner.maxPackage >= stringValuePackage && len(call.Arguments) == 1 {
		return fb.buildStringValueLength(borrowedArgument(call.Arguments[0]), call.Token, false)
	}
	if fb.owner.analyzer.IsDynamicArrayLengthCall(call) && fb.owner.lowersDynamicArrays() && len(call.Arguments) == 1 {
		return fb.buildDynamicArrayLength(call.Arguments[0], call.Token)
	}
	if fb.owner.analyzer.IsFixedArrayLengthCall(call) && len(call.Arguments) == 1 {
		result, _ := fb.owner.analyzer.ResolvedTypeOf(call)
		count, err := fb.owner.internType(result)
		if err != nil {
			return builtValue{}, err
		}
		return fb.buildFixedArrayLength(borrowedArgument(call.Arguments[0]), call.Token, count)
	}
	if plan, fill := fb.owner.analyzer.ResolvedStringFillOf(call); fill {
		return fb.buildStringFill(call, plan)
	}
	if plan, fill := fb.owner.analyzer.ResolvedDynamicArrayFillOf(call); fill {
		return fb.buildDynamicArrayFill(call, plan)
	}
	if plan, allocating := fb.owner.analyzer.ResolvedAllocationPlanOf(call); allocating && fb.owner.lowersDynamicArrays() {
		if member, ok := call.Callee.(*ast.MemberExpression); ok && member.Property != nil {
			if plan.Operation == sema.AllocationListReserve || plan.Operation == sema.AllocationListWithCapacity {
				return fb.buildListReservation(call, member, plan)
			}
			return fb.buildDynamicArrayAppend(call, member, plan)
		}
	}
	if member, fill := fb.sliceFillCall(call); fill {
		return fb.buildSliceFill(call, member)
	}
	if fb.owner.analyzer.IsFixedArrayFillCall(call) {
		return fb.buildFixedArrayFill(call)
	}
	if search, found := fb.owner.analyzer.ResolvedCollectionSearchOf(call); found && fb.owner.lowersDynamicArrays() {
		if member, ok := call.Callee.(*ast.MemberExpression); ok && fb.receiverIsDynamicArray(member.Object) {
			return fb.buildListSearch(call, member, search)
		}
	}
	if member, id, known := fb.dynamicArrayMutatorCall(call); known {
		if strings.HasSuffix(id, "-REMOVEAT") {
			return fb.buildDynamicArrayRemoveAt(call, member)
		}
		return fb.buildDynamicArrayClear(call, member)
	}
	if member, identity := fb.stringToStringIdentityCall(call); identity {
		return fb.buildStringToStringIdentity(call, member)
	}
	if operation, selected := fb.owner.analyzer.ResolvedStringOperationOf(call); selected && fb.owner.maxPackage >= stringValuePackage {
		if member, ok := call.Callee.(*ast.MemberExpression); ok && fb.receiverIsStringValue(member.Object) {
			return fb.buildStringOperationCall(call, operation)
		}
	}
	if callback, ok := fb.owner.analyzer.ForeignCallbackOf(call); ok {
		return fb.buildForeignCallback(call, callback)
	}
	if function, ok := fb.owner.analyzer.ForeignPointerCallOf(call); ok {
		return fb.buildCPointerCall(call, function)
	}
	resolved, ok := fb.owner.analyzer.ResolvedCallTarget(call)
	callable, throughValue := fb.functionValueCall(call)
	if throughValue {
		resolved.Function, ok = sema.CallableSignatureOf(callable), true
	}
	if !ok {
		own, value, handled, err := fb.genericToString(call)
		if handled || err != nil {
			return value, err
		}
		if own != nil {
			resolved, ok = *own, true
		}
	}
	if !ok {
		// Public lookup is implemented, but checked materialization needs
		// P23 and its P18/P19 allocation/string-storage prerequisites.
		// Rules: rules/corrections/applied/md109-core-string-materialization-correction-20261121.md
		// — §§5.2,9.3,10.3; rules/mlir/packages/sec-mlir-dialect_package23.md — §§35–37.
		if member, ok := call.Callee.(*ast.MemberExpression); ok && member.Property != nil {
			site := member.Property.Token
			if known, ok := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column); ok && (known.ID == "CKM-RESULT-OK" || known.ID == "CKM-RESULT-ERR") {
				return fb.buildResultProjection(call, member, known.ID == "CKM-RESULT-OK")
			}
			if known, ok := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column); ok && (known.ID == "CKM-STRING-FROMRUNEARRAY" || known.ID == formatterFromByteArray || known.ID == formatterConcat) && len(call.Arguments) == 1 {
				// The borrowed runes encode exactly like a rune sequence's
				// ToString, and the bytes are validated and copied
				// (compiler_known_members.md § 73; core-library.md § 5.2).
				formatter := known.ID
				if formatter == "CKM-STRING-FROMRUNEARRAY" {
					formatter = "CKM-TOSTRING-RUNE-SEQUENCE"
				}
				if value, handled, err := fb.buildScalarToStringOf(call, borrowedArgument(call.Arguments[0]), site, formatter); handled {
					return value, err
				}
			}
			if known, ok := fb.owner.analyzer.CompilerKnownMemberAt(site.File, site.Line, site.Column); ok && strings.HasPrefix(known.ID, "CKM-TOSTRING") {
				if value, handled, err := fb.buildScalarToString(call, member, known.ID); handled {
					return value, err
				}
				return builtValue{}, fb.unsupported("ToString() needs P23 allocation/string lowering and per-specialization selection of a user ToString", site)
			}
		}
		if callee, named := call.Callee.(*ast.Identifier); named && callee.Value == "_stringFromUtf8" && len(call.Arguments) == 1 {
			// The core capability behind string.FromByteArray (MD-091); Sema
			// admits the name only in privileged core source.
			value, _, err := fb.buildScalarToStringOf(call, borrowedArgument(call.Arguments[0]), callee.Token, formatterFromByteArray)
			return value, err
		}
		if callee, named := call.Callee.(*ast.Identifier); named && callee.Value == "_stringConcat" && len(call.Arguments) == 1 {
			// The core capability behind string.Concat (core-library.md § 5.2A).
			value, _, err := fb.buildScalarToStringOf(call, borrowedArgument(call.Arguments[0]), callee.Token, formatterConcat)
			return value, err
		}
		if operation, register := fb.owner.analyzer.ResolvedRegisterOperationOf(call); register {
			return fb.buildHardwareRegisterOperation(call, operation)
		}
		if result, typed := fb.owner.analyzer.TypeOf(call); typed && result.Kind == sema.RegisterType {
			// MD-110 conversions are built before buildCall; reaching here
			// means Sema recorded no conversion for the operand.
			return builtValue{}, fb.unsupported("integer-to-register conversion "+result.Name+"(...) without a resolved MD-110 conversion", call.Token)
		}
		return builtValue{}, fb.unsupported("unresolved function call", call.Token)
	}
	receiverMutable := resolved.Function.ReceiverMutable
	throughView := resolved.Kind == sema.ResolvedInterfaceMethodCall
	var view builtValue
	var viewAction ArgumentAction
	var slot FunctionID
	if throughView {
		// The slot's declaration is the callee; lowering finds the
		// implementation in the view's table (interfaces.md § 7.2).
		var err error
		if slot, resolved.Function, view, viewAction, err = fb.interfaceCallTarget(call, resolved.Function); err != nil {
			return builtValue{}, err
		}
	} else if throughValue {
		// The callable type's declaration is the callee; lowering calls the
		// code address in the value (lambda-functions.md § 38).
		var err error
		if slot, view, err = fb.functionValueCallee(call, callable); err != nil {
			return builtValue{}, err
		}
		viewAction = ArgumentCopyTrivial
	} else if err := fb.constraintCall(call, &resolved); err != nil {
		return builtValue{}, err
	}
	// An unexpanded homogeneous pack is neither one scalar parameter nor C
	// varargs. Until its representation exists, stop before a call with a
	// mismatched physical arity can enter executable IR. Heterogeneous packs
	// use the separate canonical specialization producer below.
	// Rules: rules/declarations/functions.md §§28–29;
	// rules/compiler/semantic_ir.md §27A; rules/platform/ffi.md §26.
	if !resolved.Function.Extern && resolved.Function.GenericTypePack == "" && fb.owner.maxPackage < sliceLoweringPackage {
		for _, parameter := range resolved.Function.Parameters {
			if parameter.Variadic {
				return builtValue{}, fb.unsupported("homogeneous native variadic pack call", call.Token)
			}
		}
	}
	callee := functionID(resolved.Function, fb.owner.module.Types)
	parameters := resolved.Function.Parameters
	concrete := resolved.Function
	if resolved.Function.Initializer {
		id, function, err := fb.demandInitializer(resolved.Function, call.Token)
		if err != nil {
			return builtValue{}, err
		}
		// The function builds the instance itself: it has no receiver.
		callee, parameters, concrete = id, function.Parameters, function
		resolved.Function = function
		resolved.Function.Static, resolved.Function.GenericSubstitution = true, nil
	}
	if resolved.Function.Initializer {
		// Demanded above.
	} else if throughView || throughValue {
		callee = slot
	} else if !isGenericInstance(resolved.Function) {
		if err := fb.owner.declareImportedCallee(resolved.Function, call.Token); err != nil {
			return builtValue{}, err
		}
	}
	if !resolved.Function.Initializer && isGenericInstance(resolved.Function) && resolved.Kind != sema.ResolvedInterfaceMethodCall {
		spec, err := fb.owner.demandSpecialization(call, resolved.Function)
		if err != nil {
			return builtValue{}, err
		}
		callee, parameters, concrete = spec.id, spec.function.Parameters, spec.function
	}
	instanceMethod := !resolved.Function.Static && resolved.Function.ImplTarget != "" && resolved.Kind != sema.ResolvedInterfaceMethodCall
	if instanceMethod && !fb.owner.instanceMethodLowerable(resolved.Function) {
		return builtValue{}, fb.unsupported("instance method call", call.Token)
	}
	if resolved.Kind == sema.ResolvedStaticMethodCall {
		if resolved.Function.Static && !staticMethodLowerable(resolved.Function) {
			return builtValue{}, fb.unsupported("static method of a generic implementation", call.Token)
		}
	}
	args := make([]ValueID, 0, len(call.Arguments)+1)
	actions := make([]ArgumentAction, 0, len(call.Arguments)+1)
	if throughView || throughValue {
		args, actions = append(args, view.id), append(actions, viewAction)
	} else if instance, hardware := fb.hardwareReceiverArgument(call); instanceMethod && hardware {
		// MD-077 § 12(2): a member called on a hardware instance runs its
		// hardware variant with the lent instance authority.
		variant, err := fb.owner.demandHardwareVariant(resolved.Function, call.Token)
		if err != nil {
			return builtValue{}, err
		}
		callee = variant
		args = append(args, instance.id)
		actions = append(actions, ArgumentHardwareInstance)
	} else if instanceMethod {
		receiver, action, err := fb.constraintReceiver(call, resolved.Function, receiverMutable)
		if err != nil {
			return builtValue{}, err
		}
		args = append(args, receiver.id)
		actions = append(actions, action)
	}
	// Argument moves cancel their source cleanup only when the call commits,
	// after every argument was prepared (destruction.md § 9.2(3)).
	pendingCancels := len(fb.pendingArgumentCancels)
	// Fresh owned arguments stay prepared until the call takes them (P17-16).
	preparedDepth := len(fb.prepared)
	defer fb.takePrepared(preparedDepth)
	var argumentValues []ValueID
	var argumentActions []ArgumentAction
	var pack *packArguments
	var err error
	if count := len(parameters); count != 0 && resolved.Function.GenericTypePack == "" && !resolved.Function.Extern && fb.owner.homogeneousPack(parameters[count-1]) {
		argumentValues, argumentActions, pack, err = fb.buildPackCallArguments(call, resolved.Arguments, parameters)
	} else {
		argumentValues, argumentActions, err = fb.buildCallArguments(call, resolved.Arguments, parameters)
	}
	if err != nil {
		return builtValue{}, err
	}
	if argumentValues, err = fb.promoteVarArgs(call, resolved.Function, argumentValues); err != nil {
		return builtValue{}, err
	}
	args = append(args, argumentValues...)
	actions = append(actions, argumentActions...)
	ret, err := fb.owner.internSignatureType(resolved.Function.ReturnType)
	if err != nil {
		return builtValue{}, err
	}
	preserved := preservedArenas(resolved.Function, len(args)-len(argumentValues), len(args))
	if err := fb.settleCallReferences(callBoundary{arguments: args, preserved: preserved, returned: ret, callee: &resolved.Function, first: len(args) - len(argumentValues)}, call.Token); err != nil {
		return builtValue{}, err
	}
	kind := OpDirectCall
	if resolved.Kind == sema.ResolvedForeignCall {
		kind = OpForeignCall
	}
	for _, cancel := range fb.pendingArgumentCancels[pendingCancels:] {
		fb.emit(cancel)
	}
	fb.pendingArgumentCancels = fb.pendingArgumentCancels[:pendingCancels]
	op := Operation{Kind: kind, Callee: callee, Operands: args, ArgumentActions: actions, PreservedArenas: preserved, Location: location(call.Token)}
	if err := fb.forwardAllocationContext(&op, concrete, call.Token); err != nil {
		return builtValue{}, err
	}
	if call.HasUnsafePrefix() {
		marker := location(call.Unsafe)
		op.UnsafeAuthorization = &marker
	}
	if resolved.Function.ReturnType.Kind == sema.VoidType {
		fb.emit(op)
		return builtValue{typ: ret}, fb.endPack(pack, call.Token)
	}
	if resolved.Function.ReturnType.Kind == sema.ReferenceType || resolved.Function.ReturnType.Kind == sema.StringViewType && fb.owner.maxPackage >= sliceLoweringPackage {
		// The returned reference carries the caller-side facts Sema
		// instantiated from the callee's returned-origin summary
		// (package15.md §§ 61-62).
		facts, ok := fb.owner.analyzer.ResolvedCallReferenceOf(call)
		if !ok || !facts.Checkable() {
			return builtValue{}, fb.unsupported("call returning a reference without an instantiated origin", call.Token)
		}
		return fb.referenceCallResult(op, ret, resolved.Function.ReturnType, facts), fb.endPack(pack, call.Token)
	}
	value := fb.result(op, ret)
	if err := fb.endPack(pack, call.Token); err != nil {
		return builtValue{}, err
	}
	if facts, known := fb.owner.analyzer.ResolvedCallOkReferenceOf(call); known && facts.Checkable() {
		// The success value refers to storage the caller lent.
		fb.recordOkReference(value.id, referenceMetadataOf(facts))
	}
	return value, nil
}

// borrowedArgument is the borrowed operand itself when the argument spells an
// explicit shared `ref`: a consumer that only reads the value for the call
// needs no reference.
// Rules: rules/types/types.md — § 9.5(11);
// rules/compiler/compiler_known_members.md — § 73.
func borrowedArgument(argument ast.Expression) ast.Expression {
	if reference, ok := argument.(*ast.RefExpression); ok && !reference.Mutable {
		if _, view := reference.Value.(*ast.SliceExpression); view {
			// `ref value[a..b]` is itself the borrow that makes the slice.
			return argument
		}
		return reference.Value
	}
	return argument
}
