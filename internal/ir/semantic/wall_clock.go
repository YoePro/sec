package semantic

import (
	"fmt"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/sema"
)

// OpClockReadUTC reads the target's UTC wall clock once: the int32 days since
// 1970-01-01 and the uint64 nanoseconds since that UTC midnight. It has no
// operands, no failure and no constant value; two reads are never merged.
// Rules: rules/types/temporal.md — § 3;
// rules/compiler/compiler_known_members.md — § 17.
const OpClockReadUTC OpKind = "clock.read-utc"

// WallClockCapabilityError reports reachable code that reads the wall clock on
// a plan whose UTCWallClock capability is not supported and enabled.
// Rules: rules/platform/platform_model.md — § 14.1.
type WallClockCapabilityError struct {
	State    layout.CapabilityState
	Location Location
}

// DiagnosticID is the registered capability diagnostic.
// Rules: rules/tooling/diagnostics.md — § 24.
func (*WallClockCapabilityError) DiagnosticID() string {
	return diagnostics.WallClockCapability
}

// Help names what the program can do on such a target.
// Rules: rules/platform/platform_model.md — § 14.1; rules/types/temporal.md — § 3.
func (*WallClockCapabilityError) Help() string {
	return "datetime.Now, date.Today and time.Now need a target with a UTC wall clock. Select a hosted target, or do not reach them on this one; date, time, datetime and duration values work without a clock."
}

// Error states the capability and where the clock is read.
// Rules: rules/platform/platform_model.md — § 14.1.
func (e *WallClockCapabilityError) Error() string {
	activation := string(e.State.Activation)
	if activation == "" {
		activation = "unresolved"
	}
	return fmt.Sprintf("the selected target does not provide UTCWallClock (availability %s, activation %s), which the current time read at %s:%d:%d requires",
		e.State.Availability, activation, e.Location.File, e.Location.Line, e.Location.Column)
}

// buildWallClockRead builds the core-only _now value: one clock.read-utc whose
// two results become the core datetime. Function bodies are built on demand,
// so only reachable code requires the capability.
// Rules: rules/types/temporal.md — §§ 2, 3; rules/platform/platform_model.md — § 14.1.
func (fb *functionBuilder) buildWallClockRead(expr *ast.Identifier, known sema.CompilerKnownValue) (builtValue, error) {
	loc := location(expr.Token)
	if state := fb.owner.analyzer.UTCWallClock(); state.Requirement() != layout.RequirementValid {
		return builtValue{}, &WallClockCapabilityError{State: state, Location: loc}
	}
	typ := known.Result
	if !sema.IsCoreTemporalType(typ) || len(typ.Fields) != 2 || typ.Fields[0].Name != "_epochDays" || typ.Fields[1].Name != "_nanosecondsSinceMidnight" {
		return builtValue{}, fb.unsupported("the current time without the core datetime struct", expr.Token)
	}
	typeID, err := fb.owner.internType(typ)
	if err != nil {
		return builtValue{}, err
	}
	results := make([]Value, 0, 2)
	operands := make([]ValueID, 0, 2)
	for _, field := range typ.Fields {
		fieldType, err := fb.owner.internType(field.Type)
		if err != nil {
			return builtValue{}, err
		}
		result := fb.newValue(fieldType, OwnershipImmediate, loc)
		results, operands = append(results, result), append(operands, result.ID)
	}
	fb.emit(Operation{Kind: OpClockReadUTC, Results: results, Location: loc})
	return fb.result(Operation{Kind: OpStructConstruct, Location: loc, Operands: operands,
		StructOrigins: []StructFieldOrigin{StructOriginExplicit, StructOriginExplicit},
		StructActions: []StructFieldAction{StructActionCopyTrivial, StructActionCopyTrivial}}, typeID), nil
}

// verifyClockReadUTC checks the operation's fixed shape.
// Rules: rules/types/temporal.md — §§ 2, 3.
func verifyClockReadUTC(module *Module, op Operation) error {
	if len(op.Operands) != 0 || len(op.Results) != 2 {
		return fmt.Errorf("clock.read-utc has no operands and two results")
	}
	for index, want := range []struct {
		signed bool
		width  uint16
	}{{true, 32}, {false, 64}} {
		typ, ok := module.Types.Lookup(op.Results[index].Type)
		if !ok || !isBuiltinIntegerType(module.Types, op.Results[index].Type) || typ.Signed != want.signed || uint16(typ.BitWidth) != want.width {
			return fmt.Errorf("clock.read-utc must produce the int32 epoch day and the uint64 nanoseconds since midnight")
		}
	}
	return nil
}
