package abi

import (
	"fmt"
	"math"
)

// PassingKind is physical transport, never a Sec ownership/copy/move action.
// Direct may contain multiple parts; Ignore must be justified by the model.
// Rules: rules/platform/abi.md — §§9–13.
type PassingKind string

const (
	Direct   PassingKind = "direct"
	Indirect PassingKind = "indirect"
	Ignore   PassingKind = "ignore"
)

// PositionKind keeps parameter, return and foreign-vararg classification distinct.
// Rules: rules/platform/abi.md — §8; rules/mlir/packages/sec-mlir-dialect_package25.md — §10.
type PositionKind string

const (
	ParameterPosition PositionKind = "parameter"
	ReturnPosition    PositionKind = "return"
	VarArgPosition    PositionKind = "foreign-vararg"
)

// SourcePosition identifies a concrete callable's semantic call position.
// Return uses index zero; parameter and foreign-vararg indexes are zero-based.
// Rules: rules/platform/abi.md — §§8,29; rules/mlir/packages/sec-mlir-dialect_package25.md — §33.
type SourcePosition struct {
	CallableIdentity string
	Kind             PositionKind
	Index            uint32
}

// MachineClass describes an abstract transport resource, not a physical register.
// ModelClass gives an explicit model-owned refinement for OtherMachineClass.
// Rules: rules/platform/abi.md — §10; rules/mlir/packages/sec-mlir-dialect_package25.md — §12.
type MachineClass string

const (
	IntegerClass      MachineClass = "integer"
	FloatingClass     MachineClass = "floating"
	VectorClass       MachineClass = "vector"
	MemoryClass       MachineClass = "memory"
	OtherMachineClass MachineClass = "other"
)

// TransportExtension is machine transport only, never a Sec numeric conversion.
// Rules: rules/platform/abi.md — §14.
type TransportExtension string

const (
	NoExtension   TransportExtension = "none"
	SignExtension TransportExtension = "sign"
	ZeroExtension TransportExtension = "zero"
)

// TransportAttribute retains an ABI model's explicit transport fact. Empty Value
// is permitted for a flag. This is not a backend attribute spelling registry.
// Rules: rules/platform/abi.md — §§9,14; rules/mlir/packages/sec-mlir-dialect_package25.md — §33.
type TransportAttribute struct{ Name, Value string }

// ABIValuePartSpec supplies one resolved direct transport part. Offsets/widths
// are explicitly in bits; alignment is in bytes. CoercionIdentity names an
// already-approved model coercion, empty when absent. SemanticFieldPath retains
// field indexes for diagnostics/debugging without source names or LLVM types.
// No ordering, field disjointness or register eligibility is inferred here.
// Rules: rules/platform/abi.md — §§10,13–15; rules/mlir/packages/sec-mlir-dialect_package25.md — §12.
type ABIValuePartSpec struct {
	OffsetBits, WidthBits uint64
	Class                 MachineClass
	ModelClass            string
	AlignmentBytes        uint64
	Extension             TransportExtension
	CoercionIdentity      string
	SemanticFieldPath     []uint32
	Attributes            []TransportAttribute
}

// ABIValuePart freezes one canonical target-neutral transport part.
// Rules: rules/platform/abi.md — §10; rules/mlir/packages/sec-mlir-dialect_package25.md — §12.
type ABIValuePart struct {
	spec  ABIValuePartSpec
	valid bool
}

// NewABIValuePart validates and detaches the part's structural transport facts.
// Rules: rules/platform/abi.md — §§10,14; rules/mlir/packages/sec-mlir-dialect_package25.md — §§12,33.
func NewABIValuePart(spec ABIValuePartSpec) (ABIValuePart, error) {
	if err := validateABIValuePart(spec); err != nil {
		return ABIValuePart{}, err
	}
	return ABIValuePart{spec: cloneABIValuePartSpec(spec), valid: true}, nil
}

// Snapshot returns independent transport/correspondence facts for a valid part.
// Rules: rules/mlir/packages/sec-mlir-dialect_package25.md — §§12,33.
func (part ABIValuePart) Snapshot() (ABIValuePartSpec, error) {
	if !part.valid {
		return ABIValuePartSpec{}, fmt.Errorf("ABI value part is unresolved")
	}
	return cloneABIValuePartSpec(part.spec), nil
}

// IndirectStorageRole identifies ABI-managed storage, not a source pointer/owner.
// Rules: rules/platform/abi.md — §§11–13.
type IndirectStorageRole string

const (
	ArgumentTemporary IndirectStorageRole = "argument-temporary"
	ReturnStorage     IndirectStorageRole = "return-storage"
)

// IndirectTransport records the selected ABI's storage and bit-copy obligations.
// CopyIn/CopyOut never authorize a semantic Sec copy or ownership change.
// Rules: rules/platform/abi.md — §§11–13.
type IndirectTransport struct {
	Role            IndirectStorageRole
	CopyIn, CopyOut bool
}

// ABIArgSpec supplies model classification facts, independently of target/MLIR
// encodings. Provenance explains the model rule, including an Ignore decision.
// Physical classification and complete CallABIPlan validation remain separate.
// Rules: rules/platform/abi.md — §§8–14; rules/mlir/packages/sec-mlir-dialect_package25.md — §33.
type ABIArgSpec struct {
	Kind           PassingKind
	Position       SourcePosition
	AlignmentBytes uint64
	Parts          []ABIValuePartSpec
	Indirect       *IndirectTransport
	Attributes     []TransportAttribute
	Provenance     string
}

// ABIArgInfo is an immutable classification record. Its zero value is invalid.
// Nested slices/pointers are copied on input and on every exported snapshot.
// Rules: rules/platform/abi.md — §§8–14; rules/mlir/packages/sec-mlir-dialect_package25.md — §33.
type ABIArgInfo struct {
	spec  ABIArgSpec
	valid bool
}

// NewABIArgInfo verifies record structure without reclassifying the value,
// imposing a size threshold, looking up target layout or mutating Sema state.
// Rules: rules/platform/abi.md — §§8–15; rules/mlir/packages/sec-mlir-dialect_package25.md — §33.
func NewABIArgInfo(spec ABIArgSpec) (ABIArgInfo, error) {
	if err := validateIdentityComponent("semantic callable identity", spec.Position.CallableIdentity); err != nil {
		return ABIArgInfo{}, err
	}
	switch spec.Position.Kind {
	case ParameterPosition, VarArgPosition:
	case ReturnPosition:
		if spec.Position.Index != 0 {
			return ABIArgInfo{}, fmt.Errorf("return ABI position must have index zero")
		}
	default:
		return ABIArgInfo{}, fmt.Errorf("invalid ABI position %q", spec.Position.Kind)
	}
	if err := validateIdentityComponent("ABI classification provenance", spec.Provenance); err != nil {
		return ABIArgInfo{}, err
	}
	if err := validateTransportAttributes(spec.Attributes); err != nil {
		return ABIArgInfo{}, err
	}
	switch spec.Kind {
	case Direct:
		if len(spec.Parts) == 0 || spec.Indirect != nil {
			return ABIArgInfo{}, fmt.Errorf("direct ABI transport requires parts and no indirect storage")
		}
		if !validABIAlignment(spec.AlignmentBytes) {
			return ABIArgInfo{}, fmt.Errorf("direct ABI transport requires a positive power-of-two byte alignment")
		}
		for i, part := range spec.Parts {
			if err := validateABIValuePart(part); err != nil {
				return ABIArgInfo{}, fmt.Errorf("ABI part %d: %w", i, err)
			}
		}
	case Indirect:
		if len(spec.Parts) != 0 || spec.Indirect == nil {
			return ABIArgInfo{}, fmt.Errorf("indirect ABI transport requires storage and no direct parts")
		}
		if !validABIAlignment(spec.AlignmentBytes) {
			return ABIArgInfo{}, fmt.Errorf("indirect ABI transport requires a positive power-of-two byte alignment")
		}
		switch spec.Indirect.Role {
		case ArgumentTemporary:
			if spec.Position.Kind == ReturnPosition {
				return ABIArgInfo{}, fmt.Errorf("return ABI transport cannot use argument-temporary storage")
			}
		case ReturnStorage:
			if spec.Position.Kind != ReturnPosition {
				return ABIArgInfo{}, fmt.Errorf("return-storage ABI transport requires a return position")
			}
		default:
			return ABIArgInfo{}, fmt.Errorf("invalid indirect ABI storage role %q", spec.Indirect.Role)
		}
	case Ignore:
		if len(spec.Parts) != 0 || spec.Indirect != nil || spec.AlignmentBytes != 0 || len(spec.Attributes) != 0 {
			return ABIArgInfo{}, fmt.Errorf("ignored ABI transport cannot carry parts, storage, alignment or transport attributes")
		}
	default:
		return ABIArgInfo{}, fmt.Errorf("invalid ABI passing kind %q", spec.Kind)
	}
	return ABIArgInfo{spec: cloneABIArgSpec(spec), valid: true}, nil
}

// Snapshot returns detached, complete classification facts. An uninitialized
// record cannot masquerade as an ignored or empty direct value.
// Rules: rules/mlir/packages/sec-mlir-dialect_package25.md — §33.
func (info ABIArgInfo) Snapshot() (ABIArgSpec, error) {
	if !info.valid {
		return ABIArgSpec{}, fmt.Errorf("ABI argument classification is unresolved")
	}
	return cloneABIArgSpec(info.spec), nil
}

// validABIAlignment checks the positive power-of-two unit used by resolved
// storage alignments; the selected target still owns support for that value.
// Rules: rules/memory/layout.md — §47.2(1); rules/platform/abi.md — §§9–11.
func validABIAlignment(value uint64) bool { return value != 0 && value&(value-1) == 0 }

// validateABIValuePart checks exact bit-range/transport facts without requiring
// ordered, disjoint or naturally aligned semantic fields (bitfields may differ).
// Rules: rules/platform/abi.md — §§10,14; rules/mlir/packages/sec-mlir-dialect_package25.md — §12.
func validateABIValuePart(part ABIValuePartSpec) error {
	if part.WidthBits == 0 || part.OffsetBits > math.MaxUint64-part.WidthBits {
		return fmt.Errorf("invalid or overflowing ABI part bit range")
	}
	if !validABIAlignment(part.AlignmentBytes) {
		return fmt.Errorf("ABI part requires a positive power-of-two byte alignment")
	}
	switch part.Class {
	case IntegerClass, FloatingClass, VectorClass, MemoryClass:
		if part.ModelClass != "" {
			return fmt.Errorf("model class refinement requires other machine class")
		}
	case OtherMachineClass:
		if err := validateIdentityComponent("ABI model machine class", part.ModelClass); err != nil {
			return err
		}
	default:
		return fmt.Errorf("invalid ABI machine class %q", part.Class)
	}
	switch part.Extension {
	case NoExtension:
	case SignExtension, ZeroExtension:
		if part.Class != IntegerClass {
			return fmt.Errorf("sign/zero extension requires integer machine class")
		}
	default:
		return fmt.Errorf("invalid ABI transport extension %q", part.Extension)
	}
	if part.CoercionIdentity != "" {
		if err := validateIdentityComponent("ABI coercion identity", part.CoercionIdentity); err != nil {
			return err
		}
	}
	return validateTransportAttributes(part.Attributes)
}

// validateTransportAttributes rejects ambiguous repeated model-owned attributes.
// Attribute meaning/support is validated by the selected ABI model, not here.
// Rules: rules/platform/abi.md — §§9,14; rules/mlir/packages/sec-mlir-dialect_package25.md — §33.
func validateTransportAttributes(attributes []TransportAttribute) error {
	seen := map[string]bool{}
	for _, attribute := range attributes {
		if err := validateIdentityComponent("ABI transport attribute", attribute.Name); err != nil {
			return err
		}
		if seen[attribute.Name] {
			return fmt.Errorf("duplicate ABI transport attribute %q", attribute.Name)
		}
		seen[attribute.Name] = true
	}
	return nil
}

// cloneABIArgSpec isolates every mutable nested part of a classification record.
// Rules: rules/mlir/packages/sec-mlir-dialect_package25.md — §33 immutable records.
func cloneABIArgSpec(spec ABIArgSpec) ABIArgSpec {
	spec.Parts = append([]ABIValuePartSpec(nil), spec.Parts...)
	for i := range spec.Parts {
		spec.Parts[i] = cloneABIValuePartSpec(spec.Parts[i])
	}
	spec.Attributes = append([]TransportAttribute(nil), spec.Attributes...)
	if spec.Indirect != nil {
		indirect := *spec.Indirect
		spec.Indirect = &indirect
	}
	return spec
}

// cloneABIValuePartSpec isolates nested part correspondence and attributes.
// Rules: rules/mlir/packages/sec-mlir-dialect_package25.md — §33 immutable records.
func cloneABIValuePartSpec(spec ABIValuePartSpec) ABIValuePartSpec {
	spec.SemanticFieldPath = append([]uint32(nil), spec.SemanticFieldPath...)
	spec.Attributes = append([]TransportAttribute(nil), spec.Attributes...)
	return spec
}
