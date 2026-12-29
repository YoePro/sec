package deadlock

import "fmt"

var edgeWitnessObligations = [...]WitnessObligation{ParticipantReachable,
	ResourceIdentityCompatible, BlockingSemanticsValid, OwnershipProgressDependency,
	CapacityAllowsBlockedState, NoGuaranteedCycleEscape}
var jointWitnessObligations = [...]WitnessObligation{JointPathCompatible, JointExecutionCompatible}

type witnessFactKey struct {
	kind WitnessObligation
	edge EdgeID
}

// validateWitness binds every fact to an exact candidate and shared witness,
// validates obligation applicability and rejects duplicate/foreign claims.
// It returns the COMPLETE canonical obligation table: omitted proofs remain
// visibly unproven rather than disappearing from the universal proof check.
// Rules: rules/analysis/deadlock_analysis.md §§8–9,49–58,77–82.
func (c CycleCandidate) validateWitness(witness CycleWitness) ([]WitnessFact, error) {
	var zero [32]byte
	empty := witness.Binding == zero && witness.Producer == "" && witness.WitnessID == "" && len(witness.Facts) == 0
	if !empty && (witness.Binding != c.snapshot.Binding || witness.Producer == "" || witness.WitnessID == "") {
		return nil, fmt.Errorf("cycle witness requires matching dependency binding, producer and joint witness identity")
	}
	var result []WitnessFact
	index := map[witnessFactKey]int{}
	for _, edge := range c.snapshot.Edges {
		for _, kind := range edgeWitnessObligations {
			index[witnessFactKey{kind, edge.ID}] = len(result)
			result = append(result, WitnessFact{Obligation: kind, Edge: edge.ID})
		}
	}
	for _, kind := range jointWitnessObligations {
		index[witnessFactKey{kind, ""}] = len(result)
		result = append(result, WitnessFact{Obligation: kind})
	}
	seen := map[witnessFactKey]bool{}
	for _, fact := range witness.Facts {
		key := witnessFactKey{fact.Obligation, fact.Edge}
		position, ok := index[key]
		if !ok || seen[key] || (fact.State != WitnessUnproven && fact.State != WitnessProven && fact.State != WitnessRefuted) || (fact.State != WitnessUnproven && fact.EvidenceID == "") {
			return nil, fmt.Errorf("invalid, duplicate or unprovenanceable cycle witness fact %q on %q", fact.Obligation, fact.Edge)
		}
		seen[key] = true
		result[position] = fact
	}
	return result, nil
}
