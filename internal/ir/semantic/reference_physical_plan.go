package semantic

import (
	"fmt"
	"strings"

	"sec/internal/layout"
	"sec/internal/sema"
)

// ReferenceGuarantee is one of the independent conditions a safe access
// through a reference needs. One of them never stands in for another.
type ReferenceGuarantee string

const (
	GuaranteeTemporal       ReferenceGuarantee = "temporal"
	GuaranteeSpatial        ReferenceGuarantee = "spatial"
	GuaranteeProvenance     ReferenceGuarantee = "provenance"
	GuaranteeRepresentation ReferenceGuarantee = "representation"
	GuaranteeAlignment      ReferenceGuarantee = "alignment"
	GuaranteeAuthority      ReferenceGuarantee = "authority"
	GuaranteeAddressSpace   ReferenceGuarantee = "address-space"
	GuaranteeRelocation     ReferenceGuarantee = "relocation"
)

// DischargeKind says what discharges one guarantee.
type DischargeKind string

const (
	// DischargeStatic names an exact Sema proof.
	DischargeStatic DischargeKind = "static-proof"
	// DischargeCheck names the check operation whose success edge dominates
	// the access.
	DischargeCheck DischargeKind = "dynamic-check"
	// DischargeTarget names a fact of the selected CompilationPlan.
	DischargeTarget DischargeKind = "target-guarantee"
	// DischargeCaller is the contract an unsafe caller took on.
	DischargeCaller DischargeKind = "unsafe-caller"
)

// GuaranteeDischarge is the single discharge of one guarantee.
type GuaranteeDischarge struct {
	Guarantee ReferenceGuarantee
	Kind      DischargeKind
	Evidence  string
}

// ReferencePhysicalPlan is the read-only physical decision of one reference:
// the layout record of the selected representation together with the semantic
// identities it was selected for. It is derived from facts the operation and
// the layout table already hold, never chosen here.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 7, 8, 12, 38
//   - rules/memory/reference_model.md — §§ 13, 45, 70-76
type ReferencePhysicalPlan struct {
	Type               TypeID
	Layout             LayoutRefID
	Policy             string
	OriginStorages     []uint32
	InvalidationDomain uint32
	EpochDependency    uint32
	AddressSpace       AddressSpace
	Discharges         []GuaranteeDischarge

	source string
	record LayoutRecord
}

// ReferencePhysicalPlanOf returns the plan of the reference op produces. ok is
// false for an operation that forms no reference with a selected layout; an
// error means the layout record belongs to another representation than the
// reference's own facts select.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 8, 38
//   - rules/memory/layout.md — §§ 21(6), 22(5)-(6)
func (m *Module) ReferencePhysicalPlanOf(op Operation) (ReferencePhysicalPlan, bool, error) {
	if op.Layout == 0 || op.Reference == nil || len(op.Results) == 0 || !referenceRepresented(m.Types, op.Results[0].Type) {
		return ReferencePhysicalPlan{}, false, nil
	}
	record, known := m.LayoutRecordOf(op.Layout)
	if !known {
		return ReferencePhysicalPlan{}, false, fmt.Errorf("reference names no layout record #%d", op.Layout)
	}
	policy, missing := layout.SelectReferencePolicy(referenceRepresentationFacts(op.Reference))
	if policy == "" {
		return ReferencePhysicalPlan{}, false, fmt.Errorf("reference with layout #%d has no selected representation: %s", op.Layout, missing)
	}
	if record.ReferencePolicy != policy {
		return ReferencePhysicalPlan{}, false, fmt.Errorf("layout #%d is the %q representation, but the reference's facts select %q", op.Layout, record.ReferencePolicy, policy)
	}
	typ, _ := m.Types.Lookup(op.Results[0].Type)
	return ReferencePhysicalPlan{Type: op.Results[0].Type, Layout: op.Layout, Policy: policy,
		OriginStorages: append([]uint32(nil), op.Reference.OriginStorages...), InvalidationDomain: op.Reference.InvalidationDomain,
		EpochDependency: op.Reference.EpochDependency, AddressSpace: op.Reference.AddressSpace,
		Discharges: referenceDischarges(op, typ), source: record.Requirement, record: record}, true, nil
}

// referenceDischarges names, for each guarantee, the one fact that discharges
// it.
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 7, 12;
// rules/memory/raw_pointers.md — § 18A(4).
func referenceDischarges(op Operation, typ Type) []GuaranteeDischarge {
	facts := op.Reference
	static := func(guarantee ReferenceGuarantee, evidence string) GuaranteeDischarge {
		return GuaranteeDischarge{Guarantee: guarantee, Kind: DischargeStatic, Evidence: evidence}
	}
	discharges := []GuaranteeDischarge{
		static(GuaranteeTemporal, facts.ProofProvenance),
		static(GuaranteeSpatial, "whole-place"),
		static(GuaranteeProvenance, facts.Provenance),
		static(GuaranteeRepresentation, "initialized-place"),
		static(GuaranteeAlignment, "resolved-layout"),
		static(GuaranteeAuthority, fmt.Sprintf("borrow#%d", facts.Borrow)),
		{Guarantee: GuaranteeAddressSpace, Kind: DischargeTarget, Evidence: "ordinary-data-space"},
		static(GuaranteeRelocation, strings.ToLower(facts.AddressStability)),
	}
	if facts.Validity == ReferenceDynamicEpoch {
		discharges[0] = GuaranteeDischarge{Guarantee: GuaranteeTemporal, Kind: DischargeCheck, Evidence: string(OpReferenceIsValid)}
	}
	if typ.Kind != TypeReference && (op.Slice == nil || op.Slice.StaticRange == nil) {
		discharges[1] = GuaranteeDischarge{Guarantee: GuaranteeSpatial, Kind: DischargeCheck, Evidence: "slice-length"}
	}
	if facts.ProofProvenance == sema.ReferenceProofUnsafeContract {
		// The caller vouches for everything a raw address does not say.
		for _, index := range []int{0, 1, 2, 3, 4, 7} {
			discharges[index].Kind, discharges[index].Evidence = DischargeCaller, facts.ProofProvenance
		}
	}
	return discharges
}

// CacheKey identifies the plan by canonical meaning: the structural type and
// complete compilation plan of the layout record, the representation with its
// size and alignment, every validity identity and every discharge. No source
// name and no bare hash takes part, so a cached plan of another target, policy
// or domain never matches.
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 8, 37.
func (p ReferencePhysicalPlan) CacheKey() string {
	var key strings.Builder
	fmt.Fprintf(&key, "type=%q plan=%q policy=%s size=%v align=%v space=%s origins=%v domain=%d epoch=%d",
		p.source, p.record.Plan.String(), p.Policy, p.record.SizeBytes, p.record.AlignBytes, p.AddressSpace,
		p.OriginStorages, p.InvalidationDomain, p.EpochDependency)
	for _, discharge := range p.Discharges {
		fmt.Fprintf(&key, " %s=%s:%q", discharge.Guarantee, discharge.Kind, discharge.Evidence)
	}
	return key.String()
}

// verifyReferencePhysicalPlan checks the plan of one reference-producing
// operation: its layout record is the representation its facts select, and
// every guarantee has exactly one discharge with named evidence.
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 7, 12, 43, 45.
func verifyReferencePhysicalPlan(m *Module, op Operation) error {
	plan, ok, err := m.ReferencePhysicalPlanOf(op)
	if err != nil || !ok {
		return err
	}
	for _, discharge := range plan.Discharges {
		if discharge.Evidence == "" {
			return fmt.Errorf("reference guarantee %s has no evidence", discharge.Guarantee)
		}
	}
	return nil
}
