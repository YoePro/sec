package semantic

import (
	"fmt"
	"slices"
	"strings"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/sema"
)

// Function values: a named function or a lambda, used as a value; captures are
// in function_captures.go. Its type is the callable type, never a
// pair of addresses; lowering chooses the representation. A lambda body is a
// function of its own. A call through a value is an ordinary direct call of
// the callable type's declaration, whose first operand is the value, so its
// arguments, borrows, ownership and call ABI follow the same rules as any
// other call. An adapter gives every target the inputs of that declaration.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§ 7–12, 25, 38, 44
//   - rules/compiler/semantic_ir.md — §§ 62, 74

// TypeCallable is a function value of one callable type.
// Rules: rules/declarations/lambda-functions.md — §§ 7, 11.
const TypeCallable TypeKind = "callable"

const (
	// OpCallableFunction makes the value of a function without environment.
	OpCallableFunction OpKind = "callable.function"
	// OpCallableStrengthen gives a value a type that asks more of its caller.
	OpCallableStrengthen OpKind = "callable.strengthen"
)

const (
	callableSlotPrefix    = "callable-slot:"
	callableAdapterPrefix = "callable-adapter:"
)

// callableAdapter is a function whose address a value holds, with the callable
// declaration it is reached through.
type callableAdapter struct {
	target, slot FunctionID
}

// dispatched reports a declaration whose calls reach their target through the
// first operand, which the target receives as one address.
// Rules: rules/declarations/interfaces.md — § 7.2(6);
// rules/declarations/lambda-functions.md — § 38.
func dispatched(fn *Function) bool { return fn.InterfaceSlot != nil || fn.CallableSlot != 0 }

// internCallable interns a function type by its canonical identity.
// Rules: rules/declarations/lambda-functions.md — § 11; rules/compiler/semantic_ir.md — § 20.
func (b *builder) internCallable(t sema.Type) (TypeID, error) {
	if t.Named || t.Declared {
		return b.internNamedScalar(t)
	}
	if t.FunctionReturnType == nil {
		return 0, fmt.Errorf("function type %s has no result type", t.Name)
	}
	identity := canonicalSemaType(t)
	return b.module.Types.Intern(Type{Kind: TypeCallable, Name: "fn", Identity: identity}), nil
}

// callableCarrier removes the names around a callable type.
// Rules: rules/types/types.md — Named types.
func callableCarrier(t sema.Type) sema.Type {
	t.Named, t.Declared, t.NamedBase = false, false, nil
	return t
}

// callableSlot is the declaration every call through one callable type names:
// the value, then the parameters and result of the type. Its target may be any
// function, so it promises nothing and carries the allocation context.
// Rules: rules/declarations/lambda-functions.md — §§ 7, 11;
// rules/memory/allocation.md — § 6(4a); rules/compiler/semantic_ir.md — § 62(2).
func (b *builder) callableSlot(source sema.Type, site lexer.Token) (*Function, error) {
	source = callableCarrier(b.concreteType(source))
	callable, err := b.internCallable(source)
	if err != nil {
		return nil, err
	}
	if _, err := b.environmentType(); err != nil {
		return nil, err
	}
	typ, _ := b.module.Types.Lookup(callable)
	id := FunctionID(callableSlotPrefix + typ.Identity)
	for _, function := range b.module.Functions {
		if function.ID == id {
			return function, nil
		}
	}
	signature := sema.CallableSignatureOf(source)
	returned, err := b.internSignatureType(signature.ReturnType)
	if err != nil {
		return nil, locateUnsupportedType(err, site)
	}
	at := location(site)
	fn := &Function{ID: id, Name: typ.Identity, ReturnType: returned, MayAllocate: string(sema.AllocationUnknown), CallableSlot: callable, RequiresAllocationContext: true, Location: at}
	add := func(name string, typ TypeID, ownership OwnershipClass) *Parameter {
		value := Value{ID: ValueID(len(fn.Parameters) + 1), Type: typ, Ownership: ownership, Location: at}
		fn.Parameters = append(fn.Parameters, Parameter{Name: name, Value: value, Location: at})
		return &fn.Parameters[len(fn.Parameters)-1]
	}
	add("$context", b.module.Types.InternAllocationContext(), OwnershipCompilerTemporary).HiddenAllocationContext = true
	add("$callee", callable, OwnershipImmediate)
	borrowed := -1
	for _, parameter := range signature.Parameters {
		id, ownership, err := b.parameterType(parameter)
		if err != nil {
			return nil, locateUnsupportedType(err, site)
		}
		declared := add(parameter.Name, id, ownership)
		declared.Consuming = parameter.Consuming
		if ownership == OwnershipSharedReference || ownership == OwnershipMutableReference {
			declared.Reference = packReference(packIdentity+uint32(declared.Value.ID), sema.ReferenceProvenanceParameter, "caller-owned-borrow")
			if borrowed < 0 {
				borrowed = len(fn.Parameters) - 1
			}
		}
	}
	if typeHasKind(b.module.Types, returned, TypeReference, TypeSharedSlice, TypeMutableSlice, TypeStringView) {
		if borrowed < 0 {
			return nil, &UnsupportedFeatureError{Feature: "call through " + typ.Identity + ", whose result refers to none of its arguments", Package: b.maxPackage, Location: at}
		}
		fn.ReturnOrigins = []ReturnOrigin{{Kind: ReturnOriginParameter, Parameter: borrowed}}
	}
	b.module.Functions = append(b.module.Functions, fn)
	return fn, nil
}

// environmentType is the address an adapter receives its environment as.
// Rules: rules/declarations/lambda-functions.md — § 38; rules/memory/layout.md — § 23A.
func (b *builder) environmentType() (TypeID, error) {
	return b.internType(sema.Type{Kind: sema.RawPtrType, Name: "RawPtr", TypeArgs: []sema.Type{{Name: "byte", Kind: sema.UintType}}})
}

// buildFunctionValue builds a function name or a lambda in value position. It
// reports false for every other expression.
// Rules: rules/declarations/lambda-functions.md — §§ 2, 12, 27;
// rules/declarations/functions.md — § 25.
func (fb *functionBuilder) buildFunctionValue(expr ast.Expression, expected TypeID) (builtValue, bool, error) {
	if fb.owner.maxPackage < arenaLoweringPackage {
		return builtValue{}, false, nil
	}
	lambda, literal := expr.(*ast.LambdaExpression)
	function, named := fb.owner.analyzer.NamedFunctionValueOf(expr)
	if !literal && !named {
		return builtValue{}, false, nil
	}
	token := expressionToken(expr)
	if literal {
		token = lambda.Token
	}
	typ, ok := fb.owner.analyzer.ResolvedTypeOf(expr)
	if !ok || typ.Kind != sema.FunctionType {
		return builtValue{}, true, fb.unsupported("function value without its resolved type", token)
	}
	var target FunctionID
	var captures []capturedParameter
	var err error
	switch {
	case literal:
		if captures, err = fb.closureCaptures(lambda, typ); err == nil {
			target, err = fb.owner.lambdaFunction(fb, lambda, captures)
		}
	case isGenericInstance(function):
		// The value is the concrete specialization (generics.md § 28).
		var spec *specialization
		if spec, err = fb.owner.demandSpecialization(&ast.CallExpression{Token: token}, function); err == nil {
			target = spec.id
		}
	default:
		target, err = functionID(function, fb.owner.module.Types), fb.owner.declareImportedCallee(function, token)
	}
	if err != nil {
		return builtValue{}, true, err
	}
	slot, err := fb.owner.callableSlot(typ, token)
	if err != nil {
		return builtValue{}, true, err
	}
	adapter := callableAdapter{target: target, slot: slot.ID}
	if !slices.Contains(fb.owner.callableAdapters, adapter) {
		fb.owner.callableAdapters = append(fb.owner.callableAdapters, adapter)
	}
	loc := location(token)
	op := Operation{Kind: OpCallableFunction, Callee: callableAdapterPrefix + target, Location: loc}
	for _, capture := range captures {
		op.Kind = OpCallableClosure
		op.Operands = append(op.Operands, capture.value.id)
		op.CaptureModes = append(op.CaptureModes, capture.mode)
	}
	if len(captures) != 0 && fb.staysInFrame(lambda) {
		if fb.owner.frameClosures == nil {
			fb.owner.frameClosures = map[FunctionID]bool{}
		}
		fb.owner.frameClosures[op.Callee] = true
	}
	value := fb.result(op, slot.CallableSlot)
	if expected != 0 && expected != value.typ && integerCarrierOf(fb.owner.module.Types, expected) != expected {
		carrier := integerCarrierOf(fb.owner.module.Types, expected)
		value = fb.strengthenCallable(value, carrier, loc)
		if value.typ == carrier {
			value = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, expected)
		}
	}
	return value, true, nil
}

// lambdaID identifies a lambda body within the function that contains it.
// Rules: rules/declarations/lambda-functions.md — § 44;
// rules/compiler/semantic_ir.md — § 74(1).
func (b *builder) lambdaID(lambda sema.Function) FunctionID {
	return b.building + "::" + FunctionID(lambda.Name)
}

// lambdaSurroundings is what a lambda body takes from where it is written: its
// captures, and the unsafe contexts it lies in.
// Rules: rules/declarations/lambda-functions.md — §§ 13-20; rules/memory/unsafe.md — § 3.2(1).
type lambdaSurroundings struct {
	captures []capturedParameter
	unsafe   []Location
}

// lambdaFunction builds the body of a lambda as a private function.
// Rules: rules/declarations/lambda-functions.md — §§ 4–5, 35, 44;
// rules/control-flow/defer.md — §§ 3, 16.
func (b *builder) lambdaFunction(parent *functionBuilder, lambda *ast.LambdaExpression, captures []capturedParameter) (FunctionID, error) {
	function, ok := b.analyzer.ResolvedLambdaFunctionOf(lambda)
	if !ok {
		return "", parent.unsupported("lambda without a resolved signature", lambda.Token)
	}
	function.Module = b.module.Identity
	function.ReturnType = b.concreteType(function.ReturnType)
	for index := range function.Parameters {
		function.Parameters[index].Type = b.concreteType(function.Parameters[index].Type)
	}
	id := b.lambdaID(function)
	for _, built := range b.module.Functions {
		if built.ID == id {
			return id, nil
		}
	}
	declaration := &ast.FunctionDeclaration{
		Token: lambda.Token, Name: &ast.Identifier{Token: lambda.Token, Value: function.Name}, Attributes: lambda.Attributes,
		Parameters: lambda.Parameters, ReturnType: lambda.ReturnType, Body: lambda.Body, Static: true,
	}
	if b.lambdaBodies == nil {
		b.lambdaBodies = map[FunctionID]lambdaSurroundings{}
	}
	surroundings := lambdaSurroundings{captures: captures, unsafe: parent.unsafeScopes}
	if authorizedAt, ok := parent.rawAccessAuthorization(nil); ok && len(surroundings.unsafe) == 0 {
		surroundings.unsafe = []Location{authorizedAt}
	}
	b.lambdaBodies[id] = surroundings
	return id, b.buildConcreteFunction(declaration, function, parent.specialization)
}

// functionValueCall returns the callable type of a call through a value.
// Rules: rules/declarations/lambda-functions.md — § 8; rules/compiler/semantic_ir.md — § 62(1).
func (fb *functionBuilder) functionValueCall(call *ast.CallExpression) (sema.Type, bool) {
	if fb.owner.maxPackage < arenaLoweringPackage {
		return sema.Type{}, false
	}
	typ, ok := fb.owner.analyzer.FunctionValueCallOf(call)
	if !ok {
		return sema.Type{}, false
	}
	return callableCarrier(fb.owner.concreteType(typ)), true
}

// functionValueCallee builds the value a call goes through, before its
// arguments, and names the declaration of its type.
// Rules: rules/declarations/lambda-functions.md — §§ 8, 38;
// rules/compiler/semantic_ir.md — § 62(1)–(2).
func (fb *functionBuilder) functionValueCallee(call *ast.CallExpression, callable sema.Type) (FunctionID, builtValue, error) {
	slot, err := fb.owner.callableSlot(callable, call.Token)
	if err != nil {
		return "", builtValue{}, err
	}
	value, err := fb.readCallee(call.Callee)
	if err != nil {
		return "", builtValue{}, err
	}
	if integerCarrierOf(fb.owner.module.Types, value.typ) == slot.CallableSlot && value.typ != slot.CallableSlot {
		value = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: location(call.Token)}, slot.CallableSlot)
	}
	if value.typ != slot.CallableSlot {
		return "", builtValue{}, fb.unsupported("call through a function value of another type", call.Token)
	}
	return slot.ID, value, nil
}

// strengthenCallable gives a function value the expected callable type when
// that type only asks more of its caller; Sema accepted the conversion.
// Rules: rules/declarations/lambda-functions.md — § 10.
func (fb *functionBuilder) strengthenCallable(value builtValue, expected TypeID, loc Location) builtValue {
	types := fb.owner.module.Types
	if expected == 0 || value.typ == expected || !strengthensCallable(types, value.typ, expected) {
		return value
	}
	return fb.result(Operation{Kind: OpCallableStrengthen, Operands: []ValueID{value.id}, Location: loc}, expected)
}

// holdsFunctionValue reports an expression whose value is a function value. Its
// descriptor owns nothing, so a read Sema accepted for a value that may not be
// copied is a call or a move, and both take the descriptor as it lies.
// Rules: rules/declarations/lambda-functions.md — §§ 27, 38, 48.3.
func (fb *functionBuilder) holdsFunctionValue(expr ast.Expression) bool {
	typ, ok := fb.owner.analyzer.ResolvedTypeOf(expr)
	return ok && typ.Kind == sema.FunctionType
}

// readCallee reads the function value a call goes through. A callee reached
// through `ref` or `ref mut` is called where it lies: its referent is read for
// the call and stays with its owner.
// Rules: rules/declarations/lambda-functions.md — §§ 8, 26, 48.3; rules/memory/references.md — § 3.
func (fb *functionBuilder) readCallee(callee ast.Expression) (builtValue, error) {
	typ, ok := fb.owner.analyzer.ResolvedTypeOf(callee)
	if !ok || typ.Kind != sema.ReferenceType {
		return fb.buildExpr(callee, 0)
	}
	return fb.lowerValueDereference(&ast.PrefixExpression{Token: expressionToken(callee), Operator: "*", Right: callee})
}

// nameCallable gives a function value another name over the same signature, or
// one that asks more of its caller; Sema accepted the conversion and the move
// of a value that may not be copied.
// Rules: rules/declarations/lambda-functions.md — §§ 10, 48.2; rules/compiler/semantic_ir.md — § 59(2)–(3).
func (fb *functionBuilder) nameCallable(value builtValue, target TypeID, token lexer.Token) (builtValue, error) {
	types, loc := fb.owner.module.Types, location(token)
	rename := func(to TypeID) {
		if value.typ != to {
			value = fb.result(Operation{Kind: OpNamedConvert, Operands: []ValueID{value.id}, Location: loc}, to)
		}
	}
	rename(integerCarrierOf(types, value.typ))
	value = fb.strengthenCallable(value, integerCarrierOf(types, target), loc)
	if value.typ != integerCarrierOf(types, target) {
		return builtValue{}, fb.unsupported("conversion between function values of different signatures", token)
	}
	rename(target)
	return value, nil
}

// strengthensCallable reports whether two callable types differ only in that
// the second needs more authority to call.
// Rules: rules/declarations/lambda-functions.md — §§ 10–11.
func strengthensCallable(types *TypeTable, from, to TypeID) bool {
	source, _ := types.Lookup(from)
	target, _ := types.Lookup(to)
	if source.Kind != TypeCallable || target.Kind != TypeCallable {
		return false
	}
	authority := func(identity string) (int, string) {
		if rest, ok := strings.CutPrefix(identity, "mut "); ok {
			return 1, rest
		}
		if rest, ok := strings.CutPrefix(identity, "-> "); ok {
			return 2, rest
		}
		return 0, identity
	}
	needs, signature := authority(source.Identity)
	allows, wanted := authority(target.Identity)
	return signature == wanted && needs < allows
}

// passAbsentContext passes a call through a value the statement that no
// context exists.
// Rules: rules/memory/allocation.md — § 6(4a);
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56–58.
func (fb *functionBuilder) passAbsentContext(op *Operation, token lexer.Token) {
	loc := location(token)
	value := fb.newValue(fb.owner.module.Types.InternAllocationContext(), OwnershipCompilerTemporary, loc)
	facts := &AllocationContextFacts{Value: value.ID, Origin: ContextAbsent, OriginPlan: "absent:no-target-allocates"}
	fb.emit(Operation{Kind: OpAllocationContextAbsent, Results: []Value{value}, AllocationContext: facts, Location: loc})
	op.Operands = append([]ValueID{value.ID}, op.Operands...)
	op.ArgumentActions = append([]ArgumentAction{ArgumentAllocationContext}, op.ArgumentActions...)
	for index := range op.PreservedArenas {
		op.PreservedArenas[index]++
	}
	op.AllocationContext = facts
}

// buildCallableAdapters builds the function every value's code address names.
// Rules: rules/declarations/lambda-functions.md — § 38.
func (b *builder) buildCallableAdapters() error {
	functions := map[FunctionID]*Function{}
	for _, fn := range b.module.Functions {
		functions[fn.ID] = fn
	}
	for _, adapter := range b.callableAdapters {
		target, id := functions[adapter.target], callableAdapterPrefix+adapter.target
		if target == nil {
			return fmt.Errorf("function value of %s has no function", adapter.target)
		}
		if functions[id] != nil {
			continue
		}
		fn := &Function{ID: id, Name: target.Name, ReturnType: target.ReturnType, CallableAdapterOf: target.ID, RequiresAllocationContext: true,
			MayAllocate: target.MayAllocate, NoPanic: target.NoPanic, NoPanicSource: target.NoPanicSource, Location: target.Location}
		functions[id] = fn
		b.module.Functions = append(b.module.Functions, fn)
		environment, err := b.environmentType()
		if err != nil {
			return err
		}
		b.forwardCall(fn, target, environment)
	}
	return nil
}

// forwardCall gives a compiler-made function around target its parameters and
// body: the allocation context, the environment address when there is one, the
// target's own parameters, one call and its result.
// Rules: rules/declarations/interfaces.md — § 7.2(6);
// rules/declarations/lambda-functions.md — § 38;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 56–58.
func (b *builder) forwardCall(fn, target *Function, environment TypeID) {
	at := fn.Location
	fb := &functionBuilder{owner: b, fn: fn, bindings: map[sema.BindingID]binding{}, nextStorage: 1, nextMatch: 1, nextLoop: 1}
	context := fb.newValue(b.module.Types.InternAllocationContext(), OwnershipCompilerTemporary, at)
	fn.Parameters = append(fn.Parameters, Parameter{Name: "$context", Value: context, HiddenAllocationContext: true, Location: at})
	if environment != 0 {
		fn.Parameters = append(fn.Parameters, Parameter{Name: "$environment", Value: fb.newValue(environment, OwnershipRawPointer, at), Location: at})
	}
	call := Operation{Kind: OpDirectCall, Callee: target.ID, Location: at}
	if target.Extern {
		call.Kind = OpForeignCall
	}
	entry := fb.newBlock()
	fn.Entry, fb.current = entry.ID, entry
	moved := len(fn.Parameters)
	for index, parameter := range target.Parameters {
		if first := len(target.Parameters) - target.Captures; index >= first {
			capture := fb.readCapture(fn.Parameters[1].Value.ID, index-first, parameter, target.CapturedState[index-first])
			call.Operands = append(call.Operands, capture.ID)
			call.ArgumentActions = append(call.ArgumentActions, parameterAction(b.module, parameter))
			continue
		}
		if parameter.HiddenAllocationContext {
			moved--
			call.Operands = append(call.Operands, context.ID)
			call.ArgumentActions = append(call.ArgumentActions, ArgumentAllocationContext)
			call.AllocationContext = &AllocationContextFacts{Value: context.ID, Origin: ContextPropagated}
			continue
		}
		parameter.Value = fb.newValue(parameter.Value.Type, parameter.Value.Ownership, at)
		if parameter.Reference != nil {
			reference := *parameter.Reference
			parameter.Reference = &reference
		}
		fn.Parameters = append(fn.Parameters, parameter)
		call.Operands = append(call.Operands, parameter.Value.ID)
		call.ArgumentActions = append(call.ArgumentActions, parameterAction(b.module, parameter))
	}
	for _, origin := range target.ReturnOrigins {
		if origin.Kind == ReturnOriginReceiver {
			origin.Kind, origin.Parameter = ReturnOriginParameter, 0
		}
		if origin.Kind == ReturnOriginParameter {
			origin.Parameter += moved
		}
		fn.ReturnOrigins = append(fn.ReturnOrigins, origin)
	}
	exit := Operation{Kind: OpReturn, Location: at}
	if typeHasKind(b.module.Types, target.ReturnType, TypeVoid) {
		fb.emit(call)
	} else {
		ownership := OwnershipImmediate
		if typ, _ := b.module.Types.Lookup(target.ReturnType); typ.Kind == TypeReference || boundedView(typ.Kind) {
			ownership = OwnershipSharedReference
			if typ.Mutable || typ.Kind == TypeMutableSlice {
				ownership = OwnershipMutableReference
			}
			call.Reference = packReference(packIdentity+uint32(len(fn.Parameters))+1, sema.ReferenceProvenanceParameter, "caller-owned-borrow")
		}
		result := fb.newValue(target.ReturnType, ownership, at)
		call.Results, exit.Operands = []Value{result}, []ValueID{result.ID}
		fb.emit(call)
	}
	fb.emit(exit)
}

// callableSlotOf finds the declaration of a callable type.
// Rules: rules/declarations/lambda-functions.md — § 11.
func callableSlotOf(module *Module, id TypeID, functions map[FunctionID]*Function) *Function {
	typ, ok := module.Types.Lookup(id)
	if !ok || typ.Kind != TypeCallable {
		return nil
	}
	if slot := functions[FunctionID(callableSlotPrefix+typ.Identity)]; slot != nil && slot.CallableSlot == id {
		return slot
	}
	return nil
}

// verifyCallableFunctions checks the two compiler-made functions of function
// values: the declaration of a callable type, and the adapter around a target.
// Rules: rules/declarations/lambda-functions.md — §§ 11, 38.
func verifyCallableFunctions(module *Module, fn *Function, functions map[FunctionID]*Function) error {
	if fn.CallableSlot != 0 {
		if callableSlotOf(module, fn.CallableSlot, functions) != fn || fn.Extern || fn.Imported || len(fn.Blocks) != 0 || !fn.RequiresAllocationContext || fn.NoAlloc || fn.NoPanic ||
			len(fn.Parameters) < 2 || fn.Parameters[1].Value.Type != fn.CallableSlot {
			return fmt.Errorf("a callable declaration has no body and receives the context and a value of its type")
		}
	}
	if fn.CallableAdapterOf == "" {
		return nil
	}
	target := functions[fn.CallableAdapterOf]
	if target == nil || dispatched(target) || target.CallableAdapterOf != "" || target.CVariadic || fn.ID != callableAdapterPrefix+target.ID || !fn.RequiresAllocationContext {
		return fmt.Errorf("a callable adapter stands for one function")
	}
	reads := capturesOf(fn)
	if len(fn.Blocks) != 1 || len(fn.Blocks[0].Operations) != len(reads)+2 || fn.Blocks[0].Operations[len(reads)].Callee != target.ID || fn.Blocks[0].Operations[len(reads)+1].Kind != OpReturn {
		return fmt.Errorf("a callable adapter only reads the captures, calls its function and returns")
	}
	passed := fn.Blocks[0].Operations[len(reads)].Operands
	own := hiddenParameterCount(target)
	if len(reads) != target.Captures || len(passed) != len(target.Parameters) || len(fn.Parameters) != len(passed)-own-len(reads)+2 || !typeHasKind(module.Types, fn.Parameters[1].Value.Type, TypeRawPointer) {
		return fmt.Errorf("a callable adapter takes the context, the environment and its function's parameters")
	}
	for index, read := range reads {
		if read.CaptureIndex != index || len(read.Operands) != 1 || read.Operands[0] != fn.Parameters[1].Value.ID || len(read.Results) != 1 || passed[len(passed)-len(reads)+index] != read.Results[0].ID {
			return fmt.Errorf("a callable adapter passes the captures of its environment last and in order")
		}
	}
	for index, operand := range passed[own : len(passed)-len(reads)] {
		if operand != fn.Parameters[index+2].Value.ID {
			return fmt.Errorf("a callable adapter passes its parameters in order")
		}
	}
	return nil
}

// verifyCallableValue checks an operation that makes or strengthens a function
// value: the adapter has the signature of the type, and a strengthened type
// differs in authority alone.
// Rules: rules/declarations/lambda-functions.md — §§ 10–12.
func verifyCallableValue(module *Module, op Operation, values map[ValueID]Value, functions map[FunctionID]*Function) error {
	if len(op.Results) != 1 {
		return fmt.Errorf("%s yields one function value", op.Kind)
	}
	if op.Kind == OpCallableStrengthen {
		if len(op.Operands) != 1 || !strengthensCallable(module.Types, values[op.Operands[0]].Type, op.Results[0].Type) {
			return fmt.Errorf("%s only asks more of the caller", op.Kind)
		}
		return nil
	}
	adapter, slot := functions[op.Callee], callableSlotOf(module, op.Results[0].Type, functions)
	if adapter == nil || adapter.CallableAdapterOf == "" || slot == nil {
		return fmt.Errorf("%s names no adapter of its type", op.Kind)
	}
	if op.Kind == OpCallableClosure {
		if err := verifyClosure(module, adapter, op, values); err != nil {
			return err
		}
	} else if len(op.Operands) != 0 || len(capturesOf(adapter)) != 0 {
		return fmt.Errorf("%s of a function that reads captures", op.Kind)
	}
	if len(adapter.Parameters) != len(slot.Parameters) || adapter.ReturnType != slot.ReturnType {
		return fmt.Errorf("%s does not have the signature of %s", adapter.CallableAdapterOf, slot.Name)
	}
	for index := 2; index < len(slot.Parameters); index++ {
		if adapter.Parameters[index].Value.Type != slot.Parameters[index].Value.Type || adapter.Parameters[index].Consuming != slot.Parameters[index].Consuming {
			return fmt.Errorf("%s does not have parameter %d of %s", adapter.CallableAdapterOf, index-1, slot.Name)
		}
	}
	return nil
}
