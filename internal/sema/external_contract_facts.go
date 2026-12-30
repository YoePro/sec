package sema

import (
	"encoding/json"
	"errors"
	"math/big"
	"sort"

	"sec/internal/platform/analysiscontracts"
)

// StackTrustDependency is one trusted assumption that a stack result rests on.
// It keeps the identities that decide whether the assumption still holds.
// Rules: rules/platform/ffi.md — §§ 57.3, 57.6; rules/analysis/effect_analysis.md — § 66(2)-(5).
type StackTrustDependency struct {
	Origin                 analysiscontracts.Origin
	Kind                   analysiscontracts.Kind
	Contract               string
	CompilationPlanID      string
	Package                string
	PackageVersion         string
	PackageFingerprint     string
	DeclarationFingerprint string `json:",omitempty"`
	Library                string
	Implementation         string
	// Dependencies is the canonical JSON list of the other facts the claim needs.
	Dependencies string `json:",omitempty"`
}

// trustDependency retains the identities of one selected contract fact.
// Rules: rules/platform/ffi.md — § 57.6.
func trustDependency(fact analysiscontracts.Fact) StackTrustDependency {
	result := StackTrustDependency{Origin: fact.Origin, Kind: fact.Kind, Contract: fact.ID, CompilationPlanID: fact.Plan, Package: fact.PackageID,
		PackageVersion: fact.PackageVersion, PackageFingerprint: fact.PackageFingerprint, DeclarationFingerprint: fact.DeclarationFingerprint,
		Library: fact.Library, Implementation: fact.Implementation}
	if len(fact.Dependencies) != 0 {
		encoded, _ := json.Marshal(fact.Dependencies)
		result.Dependencies = string(encoded)
	}
	return result
}

// valid rejects a trust record without a trusted origin or an identity. A
// verified result needs no such record.
// Rules: rules/platform/ffi.md — § 57.3.
func (trust StackTrustDependency) valid() bool {
	return (trust.Origin == analysiscontracts.CompilerTrusted || trust.Origin == analysiscontracts.ExternalTrusted) &&
		trust.Contract != "" && trust.CompilationPlanID != "" && trust.Package != "" && trust.PackageFingerprint != ""
}

// less orders trust records by their whole content.
// Rules: rules/analysis/stack_analysis.md — "Determinism".
func (trust StackTrustDependency) less(other StackTrustDependency) bool {
	left, _ := json.Marshal(trust)
	right, _ := json.Marshal(other)
	return string(left) < string(right)
}

// mergeStackTrust is the sorted union of two sets of assumptions.
// Rules: rules/platform/ffi.md — § 57.3; rules/analysis/stack_analysis.md — "Determinism".
func mergeStackTrust(left, right []StackTrustDependency) []StackTrustDependency {
	set := map[StackTrustDependency]bool{}
	var result []StackTrustDependency
	for _, trust := range append(append([]StackTrustDependency(nil), left...), right...) {
		if !set[trust] {
			set[trust] = true
			result = append(result, trust)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].less(result[j]) })
	return result
}

// Origins lists every kind of evidence behind a stack result: frames that the
// compiler verified and the trusted contracts of the calls below it.
// Rules: rules/platform/ffi.md — § 57.3; rules/analysis/effect_analysis.md — § 66(5).
func (evidence StackEvidence) Origins() []analysiscontracts.Origin {
	present := map[analysiscontracts.Origin]bool{analysiscontracts.Verified: len(evidence.Contributors) != 0}
	for _, trust := range evidence.Trust {
		present[trust.Origin] = true
	}
	var result []analysiscontracts.Origin
	for _, origin := range []analysiscontracts.Origin{analysiscontracts.Verified, analysiscontracts.CompilerTrusted, analysiscontracts.ExternalTrusted} {
		if present[origin] {
			result = append(result, origin)
		}
	}
	return result
}

// StaleTrust lists the assumptions that no longer match a current fact. A
// result with any of them must be computed again.
// Rules: rules/platform/ffi.md — § 57.6.
func (evidence StackEvidence) StaleTrust(current []analysiscontracts.Fact) []StackTrustDependency {
	valid := map[StackTrustDependency]bool{}
	for _, fact := range current {
		valid[trustDependency(fact)] = true
	}
	var stale []StackTrustDependency
	for _, trust := range evidence.Trust {
		if !valid[trust] {
			stale = append(stale, trust)
		}
	}
	return stale
}

// ForeignContractSubject gives the contract identity of one foreign
// declaration that is linked from library. The identity binds the module, the
// whole signature, the symbol, the ABI, the library and the contract package;
// the fingerprint adds the declared guarantee and the other caller facts. It
// never includes a source position or a file path.
// Rules: rules/platform/ffi.md — §§ 57.1, 57.6.
func ForeignContractSubject(function Function, library string) (analysiscontracts.Subject, bool) {
	contract := CallableContractOf(function)
	if contract == nil || !function.Extern || library == "" {
		return analysiscontracts.Subject{}, false
	}
	claims, ok := function.CallableGuarantees.claims()
	if !ok {
		return analysiscontracts.Subject{}, false
	}
	signature := *contract
	signature.Guarantees, signature.ID, signature.Unsafe = DeclaredCallableGuarantees{}, "", false
	encoded, _ := json.Marshal(signature)
	symbol := function.LinkName
	if symbol == "" {
		symbol = function.Name
	}
	semantics, _ := json.Marshal([]any{function.Unsafe, function.TrustedNoAlloc, function.TrustedNoPanic, function.TrustedNoBlock, function.ExecutionRequirements})
	facts := []string{function.Module, string(encoded), function.InstantiationIdentity, symbol, function.ABI, library}
	if function.CVariadic {
		facts = append(facts, "variadic")
	}
	return analysiscontracts.Subject{Kind: analysiscontracts.Foreign, Name: function.Name, Declaration: true, Declared: claims,
		Identity: func(packageID string) (string, string) {
			id := analysiscontracts.ContractID(analysiscontracts.Foreign, append([]string{packageID}, facts...)...)
			return id, analysiscontracts.DeclarationFingerprint(id, claims, string(semantics))
		}}, true
}

// claims converts the declared guarantee to the form that contracts attest to.
// Rules: rules/foundations/attributes.md — §§ 96(3)-(4), 97.
func (g DeclaredCallableGuarantees) claims() (analysiscontracts.Claims, bool) {
	claims := analysiscontracts.Claims{NoReentry: g.NoReentry}
	for _, level := range []struct {
		declared DeclaredStackGuarantee
		to       **big.Int
	}{{g.Semantic, &claims.Semantic}, {g.Machine, &claims.Machine}} {
		if !level.declared.Present {
			continue
		}
		bytes, ok := new(big.Int).SetString(level.declared.Bytes, 10)
		if !ok || bytes.Sign() < 0 {
			return analysiscontracts.Claims{}, false
		}
		*level.to = bytes
	}
	return claims, true
}

// PublishForeignContracts records each selected fact at the calls of its
// declaration. A call through a pointer or an open set gets nothing, and the
// fact covers stack use and reentry only: it says nothing about panics,
// retention, lifetimes or the arguments.
// Rules: rules/platform/ffi.md — §§ 57.1, 57.6; rules/analysis/stack_analysis.md —
// "Foreign, runtime, and platform calls".
func (store *StackExternalContractStore) PublishForeignContracts(graph *CallGraph, facts map[CallableID]analysiscontracts.Fact) error {
	if store == nil || graph == nil {
		return errors.New("publishing foreign contracts requires a store and a call graph")
	}
	for _, site := range graph.sites {
		if site.Dispatch != CallDispatchForeign || !site.TargetSet.IsClosed || len(site.Targets) != 1 {
			continue
		}
		fact, found := facts[site.Targets[0]]
		if !found {
			continue
		}
		trust := trustDependency(fact)
		if fact.Kind != analysiscontracts.Foreign || !trust.valid() {
			return errors.New("a foreign contract fact needs a trusted origin and a complete identity")
		}
		for _, level := range []struct {
			measurement StackMeasurementLevel
			bytes       *big.Int
		}{{StackMeasurementSemantic, fact.Claims.Semantic}, {StackMeasurementMachine, fact.Claims.Machine}} {
			if level.bytes == nil {
				continue
			}
			bound, err := NewUpperStackBound(level.bytes)
			if err != nil {
				return err
			}
			if err := store.RecordCall(StackExternalCallContract{Site: site.ID, Caller: site.Caller, Target: site.Targets[0], Source: site.Source, Kind: StackExternalForeign,
				Guarantee: StackExternalGuarantee{MeasurementLevel: level.measurement, CompilationPlanID: fact.Plan, Maximum: bound, NoReentry: fact.Claims.NoReentry, Trust: trust}}); err != nil {
				return err
			}
		}
	}
	return nil
}
