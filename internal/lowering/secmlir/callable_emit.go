package secmlir

import (
	"fmt"
	"strings"

	"sec/internal/ir/semantic"
)

// callableSchema is the first Sec MLIR schema with function values (dialect
// v25).
const callableSchema = 25

// usesCallables reports whether any type of the module is a callable type.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 1.
func usesCallables(module *semantic.Module) bool {
	if module == nil {
		return false
	}
	for id := semantic.TypeID(1); ; id++ {
		typ, ok := module.Types.Lookup(id)
		if !ok {
			return false
		}
		if typ.Kind == semantic.TypeCallable {
			return true
		}
	}
}

// emitCallableSlotAttribute marks the declaration a call through a function
// value names with its callable type.
// Rules: sec_mlir_dialect_v25.md — § 3; rules/declarations/lambda-functions.md — § 11.
func (e *emitter) emitCallableSlotAttribute(function *semantic.Function) {
	if typ, ok := e.module.Types.Lookup(function.CallableSlot); ok && function.CallableSlot != 0 {
		fmt.Fprintf(&e.out, ", sec.callable_slot = %s", mlirString(typ.Identity))
	}
}

// captureOffsets spells where the environment holds each capture.
// Rules: sec_mlir_dialect_v25.md — § 6; rules/memory/layout.md — § 23A.
func captureOffsets(op semantic.Operation) string {
	text := make([]string, len(op.CaptureOffsets))
	for index, offset := range op.CaptureOffsets {
		text[index] = fmt.Sprint(offset)
	}
	return "array<i64: " + strings.Join(text, ", ") + ">"
}

// captureFrame spells where the environment lies when it is not the value
// itself.
// Rules: sec_mlir_dialect_v25.md — § 6; rules/memory/layout.md — § 23A(4).
func captureFrame(op semantic.Operation) string {
	if op.CaptureFrame == nil {
		return ""
	}
	return fmt.Sprintf(", frame = array<i64: %d, %d>", op.CaptureFrame.Size, op.CaptureFrame.Align)
}

// emitCallableValue writes the operation that makes a function value, reads a
// capture, or gives a value a type that asks more of its caller.
// Rules: sec_mlir_dialect_v25.md — §§ 4–6; rules/declarations/lambda-functions.md — §§ 10, 12-20.
func (e *emitter) emitCallableValue(function semantic.FunctionID, op semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if e.schemaVersion < callableSchema {
		return &UnsupportedLoweringError{Feature: fmt.Sprintf("function values before schema %d", callableSchema), Function: function, SchemaVersion: e.schemaVersion}
	}
	if err := e.emitResults(op); err != nil {
		return err
	}
	switch op.Kind {
	case semantic.OpCallableClosure:
		if len(op.CaptureOffsets) != len(op.Operands) {
			return &UnsupportedLoweringError{Feature: "a closure without a resolved environment layout", Function: function, SchemaVersion: e.schemaVersion}
		}
		operands, modes := make([]string, len(op.Operands)), make([]string, len(op.Operands))
		for index, operand := range op.Operands {
			operands[index], modes[index] = valueName(operand), mlirString(op.CaptureModes[index])
		}
		fmt.Fprintf(&e.out, "\"sec.callable.closure\"(%s) <{target = @%s, modes = [%s], offsets = %s%s}> ",
			strings.Join(operands, ", "), e.functions[op.Callee], strings.Join(modes, ", "), captureOffsets(op), captureFrame(op))
		return e.finishTypedOperation(op, values)
	case semantic.OpCallableCapture:
		if len(op.CaptureOffsets) != 1 {
			return &UnsupportedLoweringError{Feature: "a closure without a resolved environment layout", Function: function, SchemaVersion: e.schemaVersion}
		}
		inPlace := ""
		if op.CaptureInPlace {
			inPlace = ", in_place"
		}
		fmt.Fprintf(&e.out, "\"sec.callable.capture\"(%s) <{index = %d : i32, offset = %d : i64%s%s}> ", valueName(op.Operands[0]), op.CaptureIndex, op.CaptureOffsets[0], captureFrame(op), inPlace)
		if op.Reference != nil {
			fmt.Fprintf(&e.out, "{%s} ", referenceDictionary(op.Reference))
		}
		return e.finishTypedOperation(op, values)
	case semantic.OpCallableFunction:
		fmt.Fprintf(&e.out, "\"sec.callable.function\"() <{target = @%s}> ", e.functions[op.Callee])
		return e.finishTypedOperation(op, values)
	}
	fmt.Fprintf(&e.out, "\"sec.callable.strengthen\"(%s) ", valueName(op.Operands[0]))
	return e.finishTypedOperation(op, values)
}
