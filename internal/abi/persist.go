package abi

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// persistedPlan is the stored form of a call plan. The fingerprint is stored
// to detect damage; it is always recomputed from the facts.
type persistedPlan struct {
	Schema      string
	Compiler    string
	Fingerprint string
	Plan        CallPlanSpec
}

// StalePlanError reports a stored plan of another ABI generation or one whose
// facts do not match its fingerprint. The caller must build the plan again.
// Rules: rules/platform/abi.md — §§35–37; package25 §§37,46.
type StalePlanError struct{ Reason string }

func (failure *StalePlanError) Error() string {
	return "stored call ABI plan cannot be used: " + failure.Reason + "; rebuild the artifact"
}

// MarshalJSON stores the plan with its ABI generation and fingerprint; an
// unresolved plan is null.
// Rules: rules/platform/abi.md — §§5,35; package25 §37.
func (plan CallABIPlan) MarshalJSON() ([]byte, error) {
	if !plan.valid {
		return []byte("null"), nil
	}
	return json.Marshal(persistedPlan{Schema: ABISchema, Compiler: NativeCompilerABIVersion, Fingerprint: plan.fingerprint, Plan: plan.spec})
}

// UnmarshalJSON accepts only a plan of this ABI generation whose verified
// facts reproduce the stored fingerprint. Unknown fields are rejected.
// Rules: rules/platform/abi.md — §§35–37; package25 §§37,46.
func (plan *CallABIPlan) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		*plan = CallABIPlan{}
		return nil
	}
	var header struct{ Schema, Compiler string }
	if err := json.Unmarshal(data, &header); err != nil {
		return err
	}
	if header.Schema != ABISchema || header.Compiler != NativeCompilerABIVersion {
		return &StalePlanError{Reason: fmt.Sprintf("it has ABI schema %q and compiler ABI version %q, this compiler has %q and %q", header.Schema, header.Compiler, ABISchema, NativeCompilerABIVersion)}
	}
	var stored persistedPlan
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&stored); err != nil {
		return err
	}
	if stored.Plan.Model.Revision != ABISchema {
		return &StalePlanError{Reason: fmt.Sprintf("its model has revision %q", stored.Plan.Model.Revision)}
	}
	loaded, err := publishPlan(stored.Plan)
	if err != nil {
		return err
	}
	if loaded.fingerprint != stored.Fingerprint {
		return &StalePlanError{Reason: "its facts do not match fingerprint " + stored.Fingerprint}
	}
	*plan = loaded
	return nil
}

// MarshalJSON stores the classification facts.
// Rules: package25 §§33,37.
func (info ABIArgInfo) MarshalJSON() ([]byte, error) {
	spec, err := info.Snapshot()
	if err != nil {
		return nil, err
	}
	return json.Marshal(spec)
}

// UnmarshalJSON validates stored classification facts again.
// Rules: package25 §§33,37,46.
func (info *ABIArgInfo) UnmarshalJSON(data []byte) error {
	var spec ABIArgSpec
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return err
	}
	loaded, err := NewABIArgInfo(spec)
	if err != nil {
		return err
	}
	*info = loaded
	return nil
}
