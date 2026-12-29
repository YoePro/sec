package semantic

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/sema"
)

// TypeCSignature is the pointee of a C function pointer: c::fn(...) R is a raw
// pointer to it. TypeArgs are the result type and the parameter types; Length
// is "variadic" for a signature with a bare final `...`. No value has it.
// Rules: rules/platform/ffi.md — § 24; rules/platform/abi.md — § 22.
const TypeCSignature TypeKind = "c-signature"

// cVariadicSignature is TypeCSignature's Length for a variadic signature.
const cVariadicSignature = "variadic"

// OpCallbackAddress yields the address of a callback bridge as a C function
// pointer; it is never null.
// Rules: rules/platform/ffi.md — § 25; rules/platform/abi.md — § 23.
const OpCallbackAddress OpKind = "abi.callback-address"

// internCFunctionPointer interns c::fn(...) R.
// Rules: rules/platform/ffi.md — § 24; rules/compiler/semantic_ir.md — § 20.
func (b *builder) internCFunctionPointer(t sema.Type) (TypeID, error) {
	if t.Named || t.Declared {
		return b.internNamedScalar(t)
	}
	if t.FunctionReturnType == nil {
		return 0, fmt.Errorf("C function pointer %s has no result type", t.Name)
	}
	signature := Type{Kind: TypeCSignature, Name: "c::fn", Identity: canonicalSemaType(t)}
	for _, part := range append([]sema.Type{*t.FunctionReturnType}, t.FunctionParameterTypes...) {
		id, err := b.internSignatureType(part)
		if err != nil {
			return 0, err
		}
		signature.TypeArgs = append(signature.TypeArgs, id)
	}
	if t.FunctionCVariadic {
		signature.Length = cVariadicSignature
	}
	return b.module.Types.Intern(Type{Kind: TypeRawPointer, Element: b.module.Types.Intern(signature)}), nil
}

// cSignatureOf returns the C signature a C function-pointer type points to.
// Rules: rules/platform/ffi.md — § 24.
func cSignatureOf(types *TypeTable, id TypeID) (Type, bool) {
	element, ok := rawPointerElement(types, id)
	if !ok {
		return Type{}, false
	}
	signature, ok := types.Lookup(element)
	return signature, ok && signature.Kind == TypeCSignature
}

// verifyCSignatureType checks the shape of a C signature type.
// Rules: rules/platform/ffi.md — §§ 24, 26.
func verifyCSignatureType(types *TypeTable, id TypeID, typ Type) error {
	if typ.Kind != TypeCSignature {
		return nil
	}
	if len(typ.TypeArgs) == 0 || typ.Identity == "" || typ.Length != "" && typ.Length != cVariadicSignature {
		return fmt.Errorf("C signature !%d is incomplete", id)
	}
	for index, part := range typ.TypeArgs {
		lookup, ok := types.Lookup(part)
		if !ok || lookup.Kind == TypePlace || lookup.Kind == TypeNever || index > 0 && lookup.Kind == TypeVoid {
			return fmt.Errorf("C signature !%d has invalid type !%d at position %d", id, part, index)
		}
	}
	return nil
}

// cPointerCallee declares the callee of every call through one C
// function-pointer type: a C declaration without a symbol, whose first
// parameter is the pointer and whose others are the C signature. It lets such
// a call use the same argument, ownership and ABI rules as a call by name.
// Rules: rules/platform/abi.md — §§ 22, 30; rules/platform/ffi.md — §§ 24, 26;
// rules/mlir/packages/sec-mlir-dialect_package25.md — § 19.
func (b *builder) cPointerCallee(typ sema.Type, site Location) (*Function, error) {
	pointer, err := b.internType(typ)
	if err != nil {
		return nil, err
	}
	// A named pointer type calls through its address like its base.
	pointer = integerCarrierOf(b.module.Types, pointer)
	id := FunctionID("c-pointer-callee:" + canonicalSemaType(sema.CFunctionPointerType(typ)))
	for _, function := range b.module.Functions {
		if function.ID == id {
			return function, nil
		}
	}
	result, err := b.internSignatureType(*typ.FunctionReturnType)
	if err != nil {
		return nil, err
	}
	function := &Function{ID: id, Name: sema.TypeDisplayName(sema.CFunctionPointerType(typ)), ReturnType: result, Extern: true, ABI: "C", CPointerCallee: true,
		CVariadic: typ.FunctionCVariadic, Unsafe: typ.FunctionCVariadic, Location: site}
	value := func(id TypeID, ownership OwnershipClass) Value {
		return Value{ID: ValueID(len(function.Parameters) + 1), Type: id, Ownership: ownership, Location: site}
	}
	function.Parameters = append(function.Parameters, Parameter{Name: "$callee", Value: value(pointer, OwnershipRawPointer), Location: site})
	for index, parameter := range typ.FunctionParameterTypes {
		if parameter.Kind == sema.ReferenceType {
			return nil, &UnsupportedFeatureError{Feature: "reference argument of a call through a C function pointer (physical references are P26)", Package: b.maxPackage, Location: site}
		}
		id, ownership, err := b.parameterType(sema.FunctionParameter{Type: parameter})
		if err != nil {
			return nil, err
		}
		function.Parameters = append(function.Parameters, Parameter{Name: fmt.Sprintf("argument%d", index+1), Value: value(id, ownership), Location: site})
	}
	b.module.Functions = append(b.module.Functions, function)
	return function, nil
}

// buildCPointerCall lowers a call through a C function pointer. The pointer
// is evaluated first, then the arguments in source order.
// Rules: rules/platform/ffi.md — §§ 24, 26, 27; rules/foundations/operators.md — evaluation order.
func (fb *functionBuilder) buildCPointerCall(call *ast.CallExpression, function sema.Function) (builtValue, error) {
	calleeType, ok := fb.owner.analyzer.TypeOf(call.Callee)
	if !ok || calleeType.Kind != sema.ForeignFunctionType {
		return builtValue{}, fb.unsupported("call through a C function pointer without its resolved type", call.Token)
	}
	callee, err := fb.owner.cPointerCallee(calleeType, location(call.Token))
	if err != nil {
		return builtValue{}, err
	}
	calleeID, err := fb.owner.internType(calleeType)
	if err != nil {
		return builtValue{}, err
	}
	pointer, err := fb.buildExpr(call.Callee, calleeID)
	if err != nil {
		return builtValue{}, err
	}
	pointer = fb.pointerCarrier(pointer, call.Token)
	arguments, actions, err := fb.buildCallArguments(call, nil, function.Parameters)
	if err != nil {
		return builtValue{}, err
	}
	if err := fb.settleCallReferences(callBoundary{arguments: arguments, returned: callee.ReturnType}, call.Token); err != nil {
		return builtValue{}, err
	}
	if arguments, err = fb.promoteVarArgs(call, function, arguments); err != nil {
		return builtValue{}, err
	}
	op := Operation{Kind: OpForeignCall, Callee: callee.ID, Operands: append([]ValueID{pointer.id}, arguments...),
		ArgumentActions: append([]ArgumentAction{ArgumentCopyTrivial}, actions...), Location: location(call.Token)}
	if call.HasUnsafePrefix() {
		marker := location(call.Unsafe)
		op.UnsafeAuthorization = &marker
	}
	if function.ReturnType.Kind == sema.VoidType {
		fb.emit(op)
		return builtValue{typ: callee.ReturnType}, nil
	}
	return fb.result(op, callee.ReturnType), nil
}

// buildForeignCallback lowers c::callback(callable) to the address of the
// callable's bridge.
// Rules: rules/platform/ffi.md — § 25; rules/platform/abi.md — § 23.
func (fb *functionBuilder) buildForeignCallback(call *ast.CallExpression, callback sema.ResolvedForeignCallback) (builtValue, error) {
	callable, target := callback.Function, FunctionID("")
	if callback.Lambda != nil {
		// Sema admits only a lambda without captures (ffi.md § 25).
		function, ok := fb.owner.analyzer.ResolvedLambdaFunctionOf(callback.Lambda)
		if !ok {
			return builtValue{}, fb.unsupported("lambda without a resolved signature", call.Token)
		}
		callable = function
	}
	if !callback.Function.Static && callback.Function.ImplTarget != "" {
		return builtValue{}, fb.unsupported("c::callback of a method", call.Token)
	}
	if fb.owner.takesAllocationContext(callable) {
		return builtValue{}, fb.unsupported("c::callback of a function requiring an allocation context (a C caller provides none; package25 § 21)", call.Token)
	}
	if callback.Lambda != nil {
		var err error
		if target, err = fb.owner.lambdaFunction(fb, callback.Lambda, nil); err != nil {
			return builtValue{}, err
		}
	} else if isGenericInstance(callable) {
		// The bridge adapts the concrete specialization (monomorphization.md § 16.6).
		spec, err := fb.owner.demandSpecialization(call, callable)
		if err != nil {
			return builtValue{}, err
		}
		callable, target = spec.function, spec.id
	} else {
		target = functionID(callable, fb.owner.module.Types)
		if err := fb.owner.declareImportedCallee(callable, call.Token); err != nil {
			return builtValue{}, err
		}
	}
	bridge, err := fb.owner.callbackBridge(callable, target)
	if err != nil {
		return builtValue{}, err
	}
	typeID, err := fb.owner.internType(callback.Type)
	if err != nil {
		return builtValue{}, err
	}
	carrier := integerCarrierOf(fb.owner.module.Types, typeID)
	address := fb.result(Operation{Kind: OpCallbackAddress, Callee: bridge, Location: location(call.Token)}, carrier)
	if carrier != typeID {
		address = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{address.id}, Location: location(call.Token)}, typeID)
	}
	return address, nil
}

// callbackBridge builds the private C function of one adapted callable. Its
// C contract receives the arguments, and its only operation calls the
// callable under the callable's own contract; no value changes its type.
// Rules: rules/platform/abi.md — § 23; rules/platform/ffi.md — §§ 25, 41;
// rules/mlir/packages/sec-mlir-dialect_package25.md — §§ 20, 21.
func (b *builder) callbackBridge(callable sema.Function, target FunctionID) (FunctionID, error) {
	id := FunctionID("c-callback:" + string(target))
	for _, function := range b.module.Functions {
		if function.ID == id {
			return id, nil
		}
	}
	result, err := b.internSignatureType(callable.ReturnType)
	if err != nil {
		return "", err
	}
	at := location(callable.Token)
	bridge := &Function{ID: id, Name: "c::callback(" + callable.Name + ")", ReturnType: result, ABI: "C", CallbackOf: target, MayAllocate: b.allocationKnowledgeOf(callable.Token), Location: at}
	b.module.Functions = append(b.module.Functions, bridge)
	fb := &functionBuilder{owner: b, fn: bridge, bindings: map[sema.BindingID]binding{}, nextStorage: 1, nextMatch: 1, nextLoop: 1}
	call := Operation{Kind: OpDirectCall, Callee: target, Location: at}
	if callable.Extern {
		call.Kind = OpForeignCall
	}
	for _, parameter := range callable.Parameters {
		typeID, ownership, err := b.parameterType(parameter)
		if err != nil {
			return "", err
		}
		value := fb.newValue(typeID, ownership, location(parameter.Token))
		bridge.Parameters = append(bridge.Parameters, Parameter{Name: parameter.Name, Value: value, Location: location(parameter.Token)})
		call.Operands = append(call.Operands, value.ID)
		call.ArgumentActions = append(call.ArgumentActions, ArgumentCopyTrivial)
	}
	entry := fb.newBlock()
	bridge.Entry, fb.current = entry.ID, entry
	exit := Operation{Kind: OpReturn, Location: at}
	if callable.ReturnType.Kind == sema.VoidType {
		fb.emit(call)
	} else {
		exit.Operands = []ValueID{fb.result(call, result).id}
	}
	fb.emit(exit)
	return id, nil
}

// verifyCFunctionPointerFunctions checks the two compiler-made functions of C
// function pointers: the callee of a call through a pointer, and the bridge of
// a callback.
// Rules: rules/platform/abi.md — §§ 22, 23; rules/platform/ffi.md — §§ 24, 25.
func verifyCFunctionPointerFunctions(module *Module, fn *Function, functions map[FunctionID]*Function) error {
	if fn.CPointerCallee {
		if !fn.Extern || fn.ABI != "C" || fn.LinkName != "" || len(fn.Parameters) == 0 {
			return fmt.Errorf("the callee of a C function pointer is a C declaration without a symbol")
		}
		signature, ok := cSignatureOf(module.Types, fn.Parameters[0].Value.Type)
		if !ok || len(signature.TypeArgs) != len(fn.Parameters) || signature.TypeArgs[0] != fn.ReturnType || (signature.Length == cVariadicSignature) != fn.CVariadic {
			return fmt.Errorf("the callee of a C function pointer does not have the pointer's signature")
		}
		for index, parameter := range fn.Parameters[1:] {
			if parameter.Value.Type != signature.TypeArgs[index+1] {
				return fmt.Errorf("the callee of a C function pointer does not have the pointer's signature")
			}
		}
	}
	if fn.CallbackOf == "" {
		return nil
	}
	target := functions[fn.CallbackOf]
	if fn.Extern || fn.Imported || fn.ABI != "C" || target == nil || target.CallbackOf != "" || target.RequiresAllocationContext || target.CVariadic {
		return fmt.Errorf("a callback bridge is a private C function around one Sec callable")
	}
	if len(fn.Blocks) != 1 || len(fn.Blocks[0].Operations) != 2 || fn.Blocks[0].Operations[0].Callee != fn.CallbackOf || fn.Blocks[0].Operations[1].Kind != OpReturn || len(fn.Blocks[0].Operations[0].Operands) != len(fn.Parameters) {
		return fmt.Errorf("a callback bridge only calls its callable and returns")
	}
	for index, operand := range fn.Blocks[0].Operations[0].Operands {
		if operand != fn.Parameters[index].Value.ID {
			return fmt.Errorf("a callback bridge passes its parameters in order")
		}
	}
	return nil
}

// verifyCallbackAddress checks that a callback address has the C signature of
// the bridge it names.
// Rules: rules/platform/ffi.md — § 25; rules/platform/abi.md — § 23.
func verifyCallbackAddress(module *Module, op Operation, functions map[FunctionID]*Function) error {
	bridge := functions[op.Callee]
	if bridge == nil || bridge.CallbackOf == "" || len(op.Operands) != 0 || len(op.Results) != 1 {
		return fmt.Errorf("%s names no callback bridge", op.Kind)
	}
	signature, ok := cSignatureOf(module.Types, op.Results[0].Type)
	if !ok || signature.Length != "" || len(signature.TypeArgs) != len(bridge.Parameters)+1 || signature.TypeArgs[0] != bridge.ReturnType {
		return fmt.Errorf("%s does not have the signature of %s", op.Kind, bridge.ID)
	}
	for index, parameter := range bridge.Parameters {
		if parameter.Value.Type != signature.TypeArgs[index+1] {
			return fmt.Errorf("%s does not have the signature of %s", op.Kind, bridge.ID)
		}
	}
	return nil
}

// formatCSignature prints a C signature by its type ids.
// Rules: rules/compiler/semantic_ir.md — § 108.
func formatCSignature(typ Type) string {
	parts := make([]string, 0, len(typ.TypeArgs))
	for _, id := range typ.TypeArgs[1:] {
		parts = append(parts, fmt.Sprintf("!%d", id))
	}
	if typ.Length != "" {
		parts = append(parts, "...")
	}
	return fmt.Sprintf("c-signature(%s) -> !%d", strings.Join(parts, ", "), typ.TypeArgs[0])
}
