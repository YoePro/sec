package abi

import "fmt"

// SignatureValue is the nominal-free physical transport of one position.
// Rules: rules/platform/abi.md — §32; package25 §36.
type SignatureValue struct {
	Kind           PassingKind
	AlignmentBytes uint64
	Parts          []SignaturePart
	Storage        IndirectStorageRole
	Attributes     []TransportAttribute
	Representation string
	Assignment     Assignment
}

// SignaturePart is one transported part without its source correspondence.
// Rules: rules/platform/abi.md — §§10,32.
type SignaturePart struct {
	OffsetBits, WidthBits uint64
	Class                 MachineClass
	Extension             TransportExtension
}

// Signature is the canonical physical call contract. It names neither the
// callable nor any source type, so nominally different callables may be equal.
// Rules: rules/platform/abi.md — §§32–33; package25 §§5,36.
type Signature struct {
	Schema     string
	Model      string
	Plan       string
	Return     *SignatureValue
	Hidden     []HiddenParameter
	Parameters []SignatureValue
	Variadic   bool
	VarArgs    []SignatureValue
	Stack      StackRequirements
}

// Canonical returns the one deterministic encoding of the contract.
// Rules: rules/platform/abi.md — §34; package25 §36.
func (signature Signature) Canonical() (string, error) {
	if signature.Schema == "" || signature.Model == "" || signature.Plan == "" {
		return "", fmt.Errorf("ABI signature is unresolved")
	}
	return canonicalJSON(signature)
}

// signatureOf removes names and source correspondence from a verified plan.
// Rules: rules/platform/abi.md — §32; package25 §§5,36.
func signatureOf(spec CallPlanSpec) (Signature, error) {
	family, err := spec.Model.Identity.CanonicalKey()
	if err != nil {
		return Signature{}, err
	}
	value := func(planned PlannedValue) (SignatureValue, error) {
		info, err := planned.Info.Snapshot()
		if err != nil {
			return SignatureValue{}, err
		}
		result := SignatureValue{Kind: info.Kind, AlignmentBytes: info.AlignmentBytes, Attributes: info.Attributes, Representation: planned.Representation, Assignment: planned.Assignment.clone()}
		if info.Indirect != nil {
			result.Storage = info.Indirect.Role
		}
		for _, part := range info.Parts {
			result.Parts = append(result.Parts, SignaturePart{OffsetBits: part.OffsetBits, WidthBits: part.WidthBits, Class: part.Class, Extension: part.Extension})
		}
		return result, nil
	}
	detached := spec.clone()
	signature := Signature{Schema: ABISchema, Model: family, Plan: spec.Model.PlanKey, Hidden: detached.Hidden, Variadic: spec.Variadic, Stack: detached.Stack}
	if spec.Return != nil {
		result, err := value(*spec.Return)
		if err != nil {
			return Signature{}, err
		}
		signature.Return = &result
	}
	for _, parameter := range spec.Parameters {
		result, err := value(parameter)
		if err != nil {
			return Signature{}, err
		}
		signature.Parameters = append(signature.Parameters, result)
	}
	for _, argument := range spec.VarArgs {
		result, err := value(argument)
		if err != nil {
			return Signature{}, err
		}
		signature.VarArgs = append(signature.VarArgs, result)
	}
	return signature, nil
}

// IncompatibleSignatureError reports two physical contracts that differ.
// Rules: rules/platform/abi.md — §§31,33; package25 §46.
type IncompatibleSignatureError struct{ Caller, Callee string }

func (failure *IncompatibleSignatureError) Error() string {
	return fmt.Sprintf("caller and callee use different ABI contracts:\n  caller %s\n  callee %s", failure.Caller, failure.Callee)
}

// CheckCompatible compares two contracts structurally. It says nothing about
// source types, callable compatibility or foreign legality.
// Rules: rules/platform/abi.md — §§31–34; package25 §§36,46.
func (signature Signature) CheckCompatible(other Signature) error {
	caller, err := signature.Canonical()
	if err != nil {
		return err
	}
	callee, err := other.Canonical()
	if err != nil {
		return err
	}
	if caller != callee {
		return &IncompatibleSignatureError{Caller: caller, Callee: callee}
	}
	return nil
}
