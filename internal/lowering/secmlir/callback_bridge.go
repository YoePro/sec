package secmlir

import (
	"fmt"

	"sec/internal/ir/semantic"
)

// callbackAdapterRevision is the version of the bridge's code shape.
const callbackAdapterRevision = 1

// emitCallbackAddress prints the address of a callback bridge.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — § 12;
// rules/platform/abi.md — § 23.
func (e *emitter) emitCallbackAddress(op semantic.Operation, values map[semantic.ValueID]semantic.Value) error {
	if e.schemaVersion < callABISchema {
		return &UnsupportedLoweringError{Feature: "C callbacks before schema 21", SchemaVersion: e.schemaVersion}
	}
	if err := e.emitResults(op); err != nil {
		return err
	}
	fmt.Fprintf(&e.out, "\"sec.abi.callback_address\"() <{bridge = @%s}> ", e.functions[op.Callee])
	return e.finishTypedOperation(op, values)
}

// emitCallbackBridgeRecord prints the contract of one bridge function: its C
// plan outside and the callable's Sec plan inside. A bridge around a foreign
// function has no Sec contract and no record.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md — § 12;
// rules/mlir/packages/sec-mlir-dialect_package25.md — § 20.
func (e *emitter) emitCallbackBridgeRecord(function *semantic.Function) error {
	if function.CallbackOf == "" {
		return nil
	}
	var target *semantic.Function
	for _, candidate := range e.module.Functions {
		if candidate.ID == function.CallbackOf {
			target = candidate
		}
	}
	if target == nil {
		return fmt.Errorf("callback bridge %s has no callable", function.ID)
	}
	foreign, foreignOK := e.module.CallABIOf(function.CallABI)
	native, nativeOK := e.module.CallABIOf(target.CallABI)
	if e.schemaVersion < callABISchema || target.Extern || !foreignOK || !nativeOK || !foreign.Resolved || !native.Resolved {
		return nil
	}
	plan := func(record semantic.CallABIRecord) string {
		return fmt.Sprintf("#sec.abi.call_plan<id = %d, fingerprint = %s>", record.ID, mlirString(record.Fingerprint))
	}
	fmt.Fprintf(&e.out, "  \"sec.abi.callback_bridge\"() <{sym_name = %s, callee = @%s, foreign_plan = %s, native_plan = %s, adapter_revision = %d : i32, attachment = \"none\"}> {sym_visibility = \"private\"} : () -> ()\n",
		mlirString("sec_callback_"+e.functions[function.ID]), e.functions[function.CallbackOf], plan(foreign), plan(native), callbackAdapterRevision)
	return nil
}
