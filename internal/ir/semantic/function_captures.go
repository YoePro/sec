package semantic

import (
	"fmt"
	"slices"

	"sec/internal/ast"
	"sec/internal/sema"
)

// Closures. A lambda body receives its captures as the last parameters of its
// function. callable.closure takes the captured values with their modes, and
// the adapter of the body reads them back with callable.capture, so neither
// operation says how the environment is stored. The native environment is the
// second word of the function value itself: copying the value copies the
// environment, and nothing is allocated or destroyed. An environment that does
// not fit, or that calls of the closure change, lies in the frame that makes
// the closure when nothing can reach it afterwards (CaptureFrame); the second
// word is then its address. Every other closure stops at a named boundary.
//
// Rules:
//   - rules/declarations/lambda-functions.md — §§ 13-28, 38
//   - rules/analysis/closure_analysis.md — § 15
//   - rules/compiler/semantic_ir.md — § 74
//   - rules/memory/layout.md — § 23A

const (
	// OpCallableClosure makes the value of a lambda with captures.
	OpCallableClosure OpKind = "callable.closure"
	// OpCallableCapture reads one capture of the closure being called.
	OpCallableCapture OpKind = "callable.capture"
)

// CaptureFrame is the size and alignment of an environment that lies in the
// frame of the function that makes the closure.
// Rules: rules/memory/layout.md — § 23A(4).
type CaptureFrame struct {
	Size, Align int64
}

// captureValues evaluates the captures of a lambda in source order where it is
// created: a copy, a move, or a borrow of the captured place.
// Rules: rules/declarations/lambda-functions.md — §§ 15-20, 23.
func (fb *functionBuilder) captureValues(lambda *ast.LambdaExpression) ([]capturedParameter, error) {
	records, _ := fb.owner.analyzer.ResolvedLambdaCapturesOf(lambda)
	if len(records) != len(lambda.Captures) {
		return nil, fb.unsupported("lambda with unresolved captures", lambda.Token)
	}
	var captures []capturedParameter
	for index, capture := range lambda.Captures {
		record := records[index]
		move := record.Transfer == sema.CaptureTransferMove
		if capture.Name == nil || !move && record.Transfer != sema.CaptureTransferCopy && record.Transfer != sema.CaptureTransferBorrow {
			return nil, fb.unsupported("capture without a resolved transfer", capture.Token)
		}
		fact, ok := fb.owner.analyzer.ResolvedBindingOf(capture.Name)
		if !ok {
			return nil, fb.unsupported("capture without a resolved binding", capture.Name.Token)
		}
		bind, ok := fb.bindings[fact.ID]
		if ok && bind.capture != 0 && record.Transfer == sema.CaptureTransferCopy && fb.owner.triviallyDestructible(record.CapturedType) {
			// The body of a defer reads the binding of its own scope.
			value, err := fb.readCapturedBinding(capture.Name, fact, bind)
			if err != nil {
				return nil, err
			}
			captures = append(captures, capturedParameter{binding: fact.ID, name: capture.Name.Value, value: value, action: ArgumentCopyTrivial, typ: record.CapturedType, token: capture.Name.Token, mode: string(record.Mode)})
			continue
		}
		if !ok || bind.capture != 0 || bind.referent != 0 {
			return nil, fb.unsupported("capture of a captured or reference binding", capture.Name.Token)
		}
		if record.Transfer == sema.CaptureTransferBorrow {
			parameter, err := fb.borrowCapture(capture.Name, fact.ID, bind)
			if err != nil {
				return nil, err
			}
			parameter.mode = string(record.Mode)
			captures = append(captures, parameter)
			continue
		}
		value, action, err := fb.ownedCapture(capture.Name, fact.ID, bind, move, record)
		if err != nil {
			return nil, err
		}
		captures = append(captures, capturedParameter{binding: fact.ID, name: capture.Name.Value, value: value, action: action, typ: record.CapturedType, token: capture.Name.Token, mode: string(record.Mode)})
	}
	return captures, nil
}

// closureCaptures evaluates the captures of a function value and stops at the
// ones its environment cannot hold yet.
// Rules: rules/declarations/lambda-functions.md — §§ 18, 25-28;
// rules/analysis/closure_analysis.md — §§ 10-11.
func (fb *functionBuilder) closureCaptures(lambda *ast.LambdaExpression, typ sema.Type) ([]capturedParameter, error) {
	captures, err := fb.captureValues(lambda)
	if err != nil {
		return nil, err
	}
	for index := range captures {
		capture := &captures[index]
		switch {
		case capture.reference != nil:
		case typeHasKind(fb.owner.module.Types, capture.value.typ, TypeReference, TypeSharedSlice, TypeMutableSlice, TypeStringView):
			facts, known := fb.valueReference(capture.value.id)
			if !known || facts.Validity != ReferenceProven || fb.owner.analyzer.LambdaRebindsCapture(lambda, capture.name) {
				return nil, fb.unsupported("closure that captures a reference whose validity is checked when it runs", capture.token)
			}
			// The environment holds the descriptor, whose layout follows from
			// the source type.
			if _, err := fb.owner.internType(fb.owner.concreteType(capture.typ)); err != nil {
				return nil, locateUnsupportedType(err, capture.token)
			}
			capture.view = true
		case capture.action != ArgumentCopyTrivial:
			return nil, fb.unsupported("closure that owns a value with cleanup", capture.token)
		case fb.owner.analyzer.LambdaChangesCapture(lambda, capture.name):
			if !fb.staysInFrame(lambda) {
				return nil, fb.unsupported("closure that changes a value it owns and may be copied or leave the frame that makes it", capture.token)
			}
			capture.state = true
		}
	}
	if returned, err := fb.owner.internSignatureType(fb.owner.concreteType(*typ.FunctionReturnType)); err == nil && len(captures) != 0 &&
		typeHasKind(fb.owner.module.Types, returned, TypeReference, TypeSharedSlice, TypeMutableSlice, TypeStringView) {
		return nil, fb.unsupported("closure that returns a reference", lambda.Token)
	}
	return captures, nil
}

// staysInFrame reports a lambda of this body whose environment nothing can
// reach after the scope that made it.
// Rules: rules/declarations/lambda-functions.md — §§ 24-25.
func (fb *functionBuilder) staysInFrame(lambda *ast.LambdaExpression) bool {
	if fb.frameEnvironments == nil {
		fb.frameEnvironments = fb.owner.analyzer.FrameEnvironments(fb.body)
	}
	return fb.frameEnvironments[lambda]
}

// declareCaptures gives a lambda body its captures as the last parameters of
// its function.
// Rules: rules/declarations/lambda-functions.md — §§ 18-20, 34.
func (fb *functionBuilder) declareCaptures(captures []capturedParameter) {
	for _, capture := range captures {
		if capture.state {
			// The body reads and changes the value where the environment holds it.
			value := fb.newValue(fb.owner.module.Types.Intern(Type{Kind: TypeReference, Element: capture.value.typ, Mutable: true}), OwnershipMutableReference, location(capture.token))
			facts := packReference(packIdentity+uint32(value.ID), sema.ReferenceProvenanceParameter, "caller-owned-borrow")
			fb.fn.Parameters = append(fb.fn.Parameters, Parameter{Name: capture.name, Value: value, Location: location(capture.token), Reference: facts})
			fb.recordReference(value.ID, facts)
			continue
		}
		ownership := captureOwnership(capture.action)
		if capture.view {
			ownership = viewOwnership(fb.owner.module.Types, capture.value.typ)
		}
		value := fb.newValue(capture.value.typ, ownership, location(capture.token))
		if capture.view {
			capture.reference = packReference(packIdentity+uint32(value.ID), sema.ReferenceProvenanceParameter, "caller-owned-borrow")
		}
		fb.fn.Parameters = append(fb.fn.Parameters, Parameter{Name: capture.name, Value: value, Location: location(capture.token), Reference: capture.reference})
		if capture.reference != nil {
			fb.recordReference(value.ID, capture.reference)
		}
		fb.bindings[capture.binding] = binding{value: value.ID, typ: capture.value.typ}
	}
	fb.fn.Captures = len(captures)
	for _, capture := range captures {
		fb.fn.CapturedState = append(fb.fn.CapturedState, capture.state)
	}
}

// bindCapturedState binds every changed capture to its place in the
// environment, at the entry of the body.
// Rules: rules/declarations/lambda-functions.md — §§ 18, 27; rules/compiler/semantic_ir.md — § 74(5).
func (fb *functionBuilder) bindCapturedState(captures []capturedParameter) {
	first := len(fb.fn.Parameters) - len(captures)
	for index, capture := range captures {
		if !capture.state {
			continue
		}
		parameter := fb.fn.Parameters[first+index]
		placeType := fb.owner.module.Types.Intern(Type{Kind: TypePlace, Element: capture.value.typ, Mutable: true})
		place := fb.placeResult(Operation{Kind: OpReferenceDerefPlace, Operands: []ValueID{parameter.Value.ID}, Reference: parameter.Reference, Location: parameter.Location}, placeType)
		fb.bindings[capture.binding] = binding{typ: capture.value.typ, capture: place.id, mutable: true}
	}
}

// viewOwnership is how a holder of a reference, slice or view holds it.
// Rules: rules/analysis/closure_analysis.md — §§ 10-11; rules/memory/references.md — § 3.
func viewOwnership(types *TypeTable, id TypeID) OwnershipClass {
	if typ, _ := types.Lookup(id); typ.Mutable || typ.Kind == TypeMutableSlice {
		return OwnershipMutableReference
	}
	return OwnershipSharedReference
}

// captureOwnership is how a body holds a capture passed with an action.
// Rules: rules/declarations/lambda-functions.md — §§ 16-20.
func captureOwnership(action ArgumentAction) OwnershipClass {
	switch action {
	case ArgumentMove:
		return OwnershipOwned
	case ArgumentSharedReference:
		return OwnershipSharedReference
	case ArgumentMutableReference:
		return OwnershipMutableReference
	}
	return OwnershipImmediate
}

// readCapture reads capture index of the closure an adapter is called with.
// Rules: rules/declarations/lambda-functions.md — §§ 23, 38.
func (fb *functionBuilder) readCapture(environment ValueID, index int, parameter Parameter, inPlace bool) Value {
	value := fb.newValue(parameter.Value.Type, parameter.Value.Ownership, fb.fn.Location)
	op := Operation{Kind: OpCallableCapture, CaptureIndex: index, CaptureInPlace: inPlace, Operands: []ValueID{environment}, Location: fb.fn.Location}
	if parameter.Reference != nil {
		op.Reference = packReference(packIdentity+uint32(value.ID), sema.ReferenceProvenanceParameter, "caller-owned-borrow")
	}
	op.Results = []Value{value}
	fb.emit(op)
	return value
}

// captureLayout is the size and alignment of one capture in an environment.
// Rules: rules/memory/layout.md — §§ 8, 23A(3).
func (b *builder) captureLayout(read Operation) (size, align int64, ok bool) {
	if read.CaptureInPlace {
		reference, _ := b.module.Types.Lookup(read.Results[0].Type)
		source, known := b.sourceTypeOf(reference.Element)
		if !known {
			return 0, 0, false
		}
		fact, known := b.analyzer.ResolvedLayoutFactOf(source)
		if !known || !fact.Layout.Complete() || !fact.Layout.SizeBytes.IsInt64() {
			return 0, 0, false
		}
		return fact.Layout.SizeBytes.Int64(), fact.Layout.AlignBytes.Int64(), true
	}
	record, known := b.module.LayoutRecordOf(read.Layout)
	if !known || record.Proof != LayoutProofResolved || !record.SizeBytes.IsInt64() {
		return 0, 0, false
	}
	return record.SizeBytes.Int64(), record.AlignBytes.Int64(), true
}

// placeCaptures puts the captures of every closure in its environment, in
// source order and at their own alignment: in the value's own word when they
// fit and stay unchanged, otherwise in the frame that makes the closure.
// Without a resolved layout plan the operations keep no offsets and cannot be
// emitted.
// Rules: rules/memory/layout.md — §§ 8, 23A.
func (b *builder) placeCaptures() error {
	if b.module.LayoutPlan == nil {
		return nil
	}
	type environment struct {
		offsets []int
		frame   *CaptureFrame
	}
	placed := map[FunctionID]environment{}
	word := int64(b.module.LayoutPlan.PointerWidthBits / 8)
	for _, fn := range b.module.Functions {
		reads := capturesOf(fn)
		if fn.CallableAdapterOf == "" || len(reads) == 0 {
			continue
		}
		var made environment
		end, widest, changed := int64(0), int64(1), false
		for _, read := range reads {
			size, align, ok := b.captureLayout(read)
			if !ok {
				break
			}
			offset := (end + align - 1) / align * align
			end, widest, changed = offset+size, max(widest, align), changed || read.CaptureInPlace
			made.offsets = append(made.offsets, int(offset))
		}
		if len(made.offsets) != len(reads) {
			continue
		}
		if changed || end > word || widest > word {
			made.frame = &CaptureFrame{Size: end, Align: widest}
		}
		for index := range reads {
			reads[index].CaptureOffsets, reads[index].CaptureFrame = made.offsets[index:index+1:index+1], made.frame
		}
		placed[fn.ID] = made
	}
	for _, fn := range b.module.Functions {
		if err := eachOperation(fn.Blocks, func(op *Operation) error {
			if op.Kind != OpCallableClosure {
				return nil
			}
			made := placed[op.Callee]
			if made.frame != nil && !b.frameClosures[op.Callee] {
				return &UnsupportedFeatureError{Feature: "closure that may leave the frame that makes it, whose captures need more than one machine word", Package: b.maxPackage, Location: op.Location}
			}
			op.CaptureOffsets, op.CaptureFrame = slices.Clone(made.offsets), made.frame
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// capturesOf lists the reads of an adapter, which come first in its block.
// Rules: rules/declarations/lambda-functions.md — § 38.
func capturesOf(adapter *Function) []Operation {
	if len(adapter.Blocks) == 0 {
		return nil
	}
	operations := adapter.Blocks[0].Operations
	count := 0
	for count < len(operations) && operations[count].Kind == OpCallableCapture {
		count++
	}
	return operations[:count]
}

// verifyClosure checks that a closure takes exactly the captures its body
// reads, each with a mode its type allows.
// Rules: rules/declarations/lambda-functions.md — §§ 15-20;
// rules/compiler/semantic_ir.md — § 74(1)-(2).
func verifyClosure(module *Module, adapter *Function, op Operation, values map[ValueID]Value) error {
	reads := capturesOf(adapter)
	if len(reads) == 0 || len(op.Operands) != len(reads) || len(op.CaptureModes) != len(reads) {
		return fmt.Errorf("%s takes %d captures and its body reads %d", op.Kind, len(op.Operands), len(reads))
	}
	for index, read := range reads {
		value := values[op.Operands[index]]
		if read.CaptureInPlace {
			reference, _ := module.Types.Lookup(read.Results[0].Type)
			if reference.Kind != TypeReference || !reference.Mutable || reference.Element != value.Type || op.CaptureModes[index] != string(sema.CaptureCopy) && op.CaptureModes[index] != string(sema.CaptureMove) {
				return fmt.Errorf("capture %d of %s is not changed through its own type", index, op.Kind)
			}
			if len(op.CaptureOffsets) != 0 && op.CaptureFrame == nil {
				return fmt.Errorf("capture %d of %s changes, but the environment is the value itself", index, op.Kind)
			}
			continue
		}
		if len(read.Results) != 1 || value.Type != read.Results[0].Type {
			return fmt.Errorf("capture %d of %s has another type than its body reads", index, op.Kind)
		}
		want := OwnershipImmediate
		switch sema.CaptureMode(op.CaptureModes[index]) {
		case sema.CaptureCopy, sema.CaptureMove:
			if typeHasKind(module.Types, value.Type, TypeReference, TypeSharedSlice, TypeMutableSlice, TypeStringView) {
				want = viewOwnership(module.Types, value.Type)
			}
			if want == OwnershipMutableReference && op.CaptureModes[index] == string(sema.CaptureCopy) {
				return fmt.Errorf("capture %d of %s copies exclusive access", index, op.Kind)
			}
		case sema.CaptureSharedBorrow:
			want = OwnershipSharedReference
		case sema.CaptureMutableBorrow:
			want = OwnershipMutableReference
		default:
			return fmt.Errorf("capture %d of %s has no capture mode", index, op.Kind)
		}
		if read.Results[0].Ownership != want || (value.Ownership == OwnershipSharedReference || value.Ownership == OwnershipMutableReference) != (want != OwnershipImmediate) {
			return fmt.Errorf("capture %d of %s is not a %s", index, op.Kind, op.CaptureModes[index])
		}
	}
	for _, read := range reads {
		if (read.CaptureFrame == nil) != (op.CaptureFrame == nil) || read.CaptureFrame != nil && *read.CaptureFrame != *op.CaptureFrame {
			return fmt.Errorf("%s and its body disagree about where the environment lies", op.Kind)
		}
	}
	if len(op.CaptureOffsets) != 0 && len(op.CaptureOffsets) != len(reads) {
		return fmt.Errorf("%s places %d of %d captures", op.Kind, len(op.CaptureOffsets), len(reads))
	}
	return nil
}
