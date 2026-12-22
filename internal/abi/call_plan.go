package abi

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
)

// HiddenRole names a compiler-generated ABI parameter. It is never a source
// parameter and never exists in a foreign interface, except return storage.
// Rules: rules/platform/abi.md — §§12,29; package25 §§25–26.
type HiddenRole string

const (
	ReturnStorageRole     HiddenRole = "return-storage"
	AllocationContextRole HiddenRole = "allocation-context"
	EnvironmentRole       HiddenRole = "environment"
)

// CallRequest is one concrete, already legal callable. Values are in source
// order; hidden lists the native compiler inputs the callable needs.
// Rules: rules/platform/abi.md — §30; package25 §§8,34–35.
type CallRequest struct {
	Callable      string
	Instantiation string
	Convention    ConventionFamily
	// Return is nil for a callable without a result.
	Return     *ValueRequest
	Hidden     []HiddenRole
	Parameters []ValueRequest
	// Variadic marks a foreign variadic callable; VarArgs are the promoted
	// extra arguments of one call site.
	Variadic bool
	VarArgs  []ValueRequest
}

// PlannedValue is the transport of one semantic value of the callable.
// Rules: package25 §§34,50; rules/platform/abi.md — §29.
type PlannedValue struct {
	TypeIdentity string
	// Representation is the structural layout identity the value was
	// classified from; it is nominal-free and part of the signature.
	Representation string
	Info           ABIArgInfo
	Assignment     Assignment
}

// HiddenParameter is one compiler-generated ABI input in physical order.
// Rules: rules/platform/abi.md — §29; package25 §26.
type HiddenParameter struct {
	Role       HiddenRole
	Assignment Assignment
}

// StackRequirements are the outgoing stack facts of the whole call.
// Rules: rules/platform/abi.md — §26; package25 §24.
type StackRequirements struct {
	ArgumentBytes  uint64
	HomeBytes      uint64
	AlignmentBytes uint64
	// VariadicFloats is the floating register count a variadic call reports
	// where the model asks for it, otherwise nil.
	VariadicFloats *uint32
}

// CallPlanSpec is a detached copy of every fact of a CallABIPlan.
// Rules: rules/platform/abi.md — §29; package25 §34.
type CallPlanSpec struct {
	Callable      string
	Instantiation string
	Model         ModelRef
	Return        *PlannedValue
	Hidden        []HiddenParameter
	Parameters    []PlannedValue
	Variadic      bool
	VarArgs       []PlannedValue
	Stack         StackRequirements
}

// CallABIPlan is the one immutable physical contract of a concrete callable
// or, with variadic arguments, of a call site. Its zero value is unresolved.
// Rules: rules/platform/abi.md — §§28–32; package25 §§34–36.
type CallABIPlan struct {
	spec        CallPlanSpec
	signature   Signature
	fingerprint string
	valid       bool
}

// Spec returns a detached copy of the plan.
// Rules: package25 §34.
func (plan CallABIPlan) Spec() (CallPlanSpec, error) {
	if !plan.valid {
		return CallPlanSpec{}, fmt.Errorf("call ABI plan is unresolved")
	}
	return plan.spec.clone(), nil
}

// Signature is the canonical physical contract.
// Rules: rules/platform/abi.md — §32; package25 §36.
func (plan CallABIPlan) Signature() Signature { return plan.signature }

// Fingerprint accelerates comparison; structural equality stays authoritative.
// Rules: rules/platform/abi.md — §34; package25 §36.
func (plan CallABIPlan) Fingerprint() string { return plan.fingerprint }

func (spec CallPlanSpec) clone() CallPlanSpec {
	values := func(source []PlannedValue) []PlannedValue {
		copied := append([]PlannedValue(nil), source...)
		for index := range copied {
			copied[index].Assignment = copied[index].Assignment.clone()
		}
		return copied
	}
	if spec.Return != nil {
		result := *spec.Return
		result.Assignment = result.Assignment.clone()
		spec.Return = &result
	}
	spec.Hidden = append([]HiddenParameter(nil), spec.Hidden...)
	for index := range spec.Hidden {
		spec.Hidden[index].Assignment = spec.Hidden[index].Assignment.clone()
	}
	spec.Parameters, spec.VarArgs = values(spec.Parameters), values(spec.VarArgs)
	if spec.Stack.VariadicFloats != nil {
		count := *spec.Stack.VariadicFloats
		spec.Stack.VariadicFloats = &count
	}
	return spec
}

// BuildCallPlan classifies the return first, adds the hidden inputs, then
// classifies and places every argument in source order and publishes one
// verified immutable plan. It repeats no source check.
// Rules: rules/platform/abi.md — §§25–31; package25 §§23–26,34–36.
func (model *Model) BuildCallPlan(request CallRequest) (CallABIPlan, error) {
	if err := validateIdentityComponent("semantic callable identity", request.Callable); err != nil {
		return CallABIPlan{}, err
	}
	reference, err := model.Ref(request.Convention)
	if err != nil {
		return CallABIPlan{}, err
	}
	foreign := request.Convention != ConventionSec
	if !foreign && (request.Variadic || len(request.VarArgs) != 0) {
		return CallABIPlan{}, fmt.Errorf("%s: only a foreign convention has variadic arguments", request.Callable)
	}
	if len(request.VarArgs) != 0 && !request.Variadic {
		return CallABIPlan{}, fmt.Errorf("%s: variadic arguments passed to a callable that is not variadic", request.Callable)
	}
	if uint64(len(request.Parameters))+uint64(len(request.VarArgs)) > math.MaxUint32 {
		return CallABIPlan{}, fmt.Errorf("%s: too many arguments", request.Callable)
	}
	spec := CallPlanSpec{Callable: request.Callable, Instantiation: request.Instantiation, Model: reference, Variadic: request.Variadic}
	state := assigner{model: model.physical}
	classify := func(kind PositionKind, index int, value ValueRequest) (Classification, error) {
		return model.Classify(ClassificationRequest{Convention: request.Convention, Position: SourcePosition{CallableIdentity: request.Callable, Kind: kind, Index: uint32(index)}, Value: value, Variadic: request.Variadic})
	}
	if request.Return != nil {
		classification, err := classify(ReturnPosition, 0, *request.Return)
		if err != nil {
			return CallABIPlan{}, err
		}
		info, err := classification.primary.Snapshot()
		if err != nil {
			return CallABIPlan{}, err
		}
		result := PlannedValue{TypeIdentity: request.Return.TypeIdentity, Representation: classification.Representation, Info: classification.primary}
		if info.Kind == Indirect {
			hidden := HiddenParameter{Role: ReturnStorageRole}
			if model.physical.resultInteger || model.physical.algorithm == algorithmWasm {
				hidden.Assignment = state.address()
			} else {
				hidden.Assignment = Assignment{Registers: []RegisterUse{{Class: OtherMachineClass, Count: 1}}}
			}
			spec.Hidden = append(spec.Hidden, hidden)
		} else {
			result.Assignment = model.returnAssignment(info)
		}
		spec.Return = &result
	}
	seen := map[HiddenRole]bool{}
	for _, role := range []HiddenRole{AllocationContextRole, EnvironmentRole} {
		for _, requested := range request.Hidden {
			if requested != role {
				continue
			}
			if foreign {
				return CallABIPlan{}, fmt.Errorf("%s: a foreign interface has no hidden %s", request.Callable, role)
			}
			if seen[role] {
				return CallABIPlan{}, fmt.Errorf("%s: duplicate hidden %s", request.Callable, role)
			}
			seen[role] = true
			spec.Hidden = append(spec.Hidden, HiddenParameter{Role: role, Assignment: state.address()})
		}
	}
	if len(seen) != len(request.Hidden) {
		return CallABIPlan{}, fmt.Errorf("%s: unknown hidden parameter role in %v", request.Callable, request.Hidden)
	}
	place := func(kind PositionKind, index int, value ValueRequest) (PlannedValue, error) {
		classification, err := classify(kind, index, value)
		if err != nil {
			return PlannedValue{}, err
		}
		info, assignment, err := state.value(classification)
		return PlannedValue{TypeIdentity: value.TypeIdentity, Representation: classification.Representation, Info: info, Assignment: assignment}, err
	}
	for index, parameter := range request.Parameters {
		planned, err := place(ParameterPosition, index, parameter)
		if err != nil {
			return CallABIPlan{}, err
		}
		spec.Parameters = append(spec.Parameters, planned)
	}
	for index, argument := range request.VarArgs {
		planned, err := place(VarArgPosition, index, argument)
		if err != nil {
			return CallABIPlan{}, err
		}
		spec.VarArgs = append(spec.VarArgs, planned)
	}
	bytes, ok := alignUp(state.stack, model.physical.stackAlignment)
	if !ok || state.overflow {
		return CallABIPlan{}, fmt.Errorf("%s: outgoing stack arguments exceed the addressable extent", request.Callable)
	}
	spec.Stack = StackRequirements{ArgumentBytes: bytes, HomeBytes: model.physical.homeBytes, AlignmentBytes: model.physical.stackAlignment}
	if request.Variadic && model.physical.variadicFloats {
		count := state.floatRegisters
		spec.Stack.VariadicFloats = &count
	}
	return publishPlan(spec)
}

// returnAssignment places a directly returned value in the result resources.
// Rules: rules/platform/abi.md — §§10,12; package25 §25.
func (model *Model) returnAssignment(info ABIArgSpec) Assignment {
	var used Assignment
	next := map[MachineClass]uint32{}
	for _, part := range info.Parts {
		count := uint32(1)
		switch {
		case part.Class == IntegerClass:
			count = uint32((part.WidthBits/8 + model.physical.word - 1) / model.physical.word)
		case model.physical.algorithm == algorithmAAPCS32:
			count = uint32(part.WidthBits / 32)
		}
		used.Registers = append(used.Registers, RegisterUse{Class: part.Class, First: next[part.Class], Count: count})
		next[part.Class] += count
	}
	return used
}

// publishPlan verifies the finished facts and freezes them with their
// canonical signature and fingerprint.
// Rules: rules/platform/abi.md — §§30–34; package25 §§35–36,43.
func publishPlan(spec CallPlanSpec) (CallABIPlan, error) {
	if err := verifyCallPlan(spec); err != nil {
		return CallABIPlan{}, err
	}
	signature, err := signatureOf(spec)
	if err != nil {
		return CallABIPlan{}, err
	}
	encoded, err := signature.Canonical()
	if err != nil {
		return CallABIPlan{}, err
	}
	digest := sha256.Sum256([]byte(encoded))
	return CallABIPlan{spec: spec.clone(), signature: signature, fingerprint: "abi1:" + hex.EncodeToString(digest[:]), valid: true}, nil
}

// verifyCallPlan checks the whole-call invariants: positions, one placement
// per transported value, disjoint resources and stack areas, hidden order.
// Rules: rules/platform/abi.md — §§12,25–26,30; package25 §§23–26,43.
func verifyCallPlan(spec CallPlanSpec) error {
	order := map[HiddenRole]int{ReturnStorageRole: 1, AllocationContextRole: 2, EnvironmentRole: 3}
	registers := map[MachineClass]map[uint32]bool{}
	type area struct{ start, end uint64 }
	var stack []area
	claim := func(what string, assignment Assignment) error {
		for _, use := range assignment.Registers {
			if registers[use.Class] == nil {
				registers[use.Class] = map[uint32]bool{}
			}
			for index := use.First; index < use.First+use.Count; index++ {
				if registers[use.Class][index] {
					return fmt.Errorf("%s: %s reuses %s resource %d", spec.Callable, what, use.Class, index)
				}
				registers[use.Class][index] = true
			}
		}
		if use := assignment.Stack; use != nil {
			if use.SizeBytes == 0 || !validABIAlignment(use.AlignmentBytes) || use.OffsetBytes%use.AlignmentBytes != 0 {
				return fmt.Errorf("%s: %s has an invalid or misaligned stack area", spec.Callable, what)
			}
			next := area{use.OffsetBytes, use.OffsetBytes + use.SizeBytes}
			for _, other := range stack {
				if next.start < other.end && other.start < next.end {
					return fmt.Errorf("%s: %s overlaps another stack argument", spec.Callable, what)
				}
			}
			if next.end > spec.Stack.ArgumentBytes {
				return fmt.Errorf("%s: %s lies outside the outgoing stack area", spec.Callable, what)
			}
			stack = append(stack, next)
		}
		return nil
	}
	indirectReturn, last := false, 0
	for _, hidden := range spec.Hidden {
		if order[hidden.Role] <= last {
			return fmt.Errorf("%s: hidden parameter %q is unknown or out of order", spec.Callable, hidden.Role)
		}
		last = order[hidden.Role]
		indirectReturn = indirectReturn || hidden.Role == ReturnStorageRole
		if err := claim("hidden "+string(hidden.Role), hidden.Assignment); err != nil {
			return err
		}
	}
	check := func(value PlannedValue, kind PositionKind, index int) (ABIArgSpec, error) {
		info, err := value.Info.Snapshot()
		if err != nil {
			return ABIArgSpec{}, fmt.Errorf("%s: %s %d: %w", spec.Callable, kind, index, err)
		}
		if info.Position != (SourcePosition{CallableIdentity: spec.Callable, Kind: kind, Index: uint32(index)}) {
			return ABIArgSpec{}, fmt.Errorf("%s: %s %d carries the classification of another position", spec.Callable, kind, index)
		}
		if value.Representation == "" {
			return ABIArgSpec{}, fmt.Errorf("%s: %s %d has no representation identity", spec.Callable, kind, index)
		}
		placed := len(value.Assignment.Registers) != 0 || value.Assignment.Stack != nil
		if placed != (info.Kind != Ignore) && !(kind == ReturnPosition && info.Kind == Indirect) {
			return ABIArgSpec{}, fmt.Errorf("%s: %s %d is %s but its placement disagrees", spec.Callable, kind, index, info.Kind)
		}
		return info, nil
	}
	if spec.Return != nil {
		info, err := check(*spec.Return, ReturnPosition, 0)
		if err != nil {
			return err
		}
		if (info.Kind == Indirect) != indirectReturn {
			return fmt.Errorf("%s: indirect return and hidden return storage disagree", spec.Callable)
		}
	} else if indirectReturn {
		return fmt.Errorf("%s: hidden return storage without a result", spec.Callable)
	}
	for index, parameter := range spec.Parameters {
		if _, err := check(parameter, ParameterPosition, index); err != nil {
			return err
		}
		if err := claim(fmt.Sprintf("parameter %d", index), parameter.Assignment); err != nil {
			return err
		}
	}
	for index, argument := range spec.VarArgs {
		if _, err := check(argument, VarArgPosition, index); err != nil {
			return err
		}
		if err := claim(fmt.Sprintf("variadic argument %d", index), argument.Assignment); err != nil {
			return err
		}
	}
	return nil
}
