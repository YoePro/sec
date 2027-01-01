package layout

import (
	"fmt"
	"sync"
)

// AtomicCapabilityTable is an immutable, validated set of atomic capability
// facts that several plans of one architecture share. It proves operations of
// an instruction set; a plan still binds its own snapshot and policy to it.
// Rules: rules/concurrency/atomics.md — § 37A(10)-(11), (14).
type AtomicCapabilityTable struct {
	facts   map[AtomicCapabilityKey]AtomicCapability
	meaning func() []any
}

// NewAtomicCapabilityTable validates the facts once. A duplicate key or a fact
// without its evidence is an error, as in WithAtomicCapabilities.
// Rules: rules/concurrency/atomics.md — § 37A(9)-(11), (13).
func NewAtomicCapabilityTable(facts []AtomicCapability) (*AtomicCapabilityTable, error) {
	table := &AtomicCapabilityTable{facts: make(map[AtomicCapabilityKey]AtomicCapability, len(facts))}
	for _, fact := range facts {
		if err := table.add(fact); err != nil {
			return nil, err
		}
	}
	table.meaning = sync.OnceValue(table.semanticFacts)
	return table, nil
}

// add validates one fact and refuses a second one for its key.
// Rules: rules/concurrency/atomics.md — § 37A(11), (13).
func (t *AtomicCapabilityTable) add(fact AtomicCapability) error {
	if fact.Activation != AtomicActivationUnknown || fact.ActivationProvenance != "" || fact.ActivationReason != "" {
		return fmt.Errorf("atomic activation must come from the plan policy, not an operation fact")
	}
	if err := fact.validate(); err != nil {
		return err
	}
	if _, duplicate := t.facts[fact.Key]; duplicate {
		return fmt.Errorf("duplicate atomic capability for %+v", fact.Key)
	}
	t.facts[fact.Key] = fact
	return nil
}

// WithAtomicCapabilityTable binds the shared facts of an architecture and a
// profile's permission to this exact plan. It is called again when a fact of
// the plan, such as its CPU, was selected after the table was bound.
// Rules: rules/concurrency/atomics.md — § 37A(10)-(11), (14);
// rules/platform/platform_model.md — § 21.
func (p ResolvedScalarPlan) WithAtomicCapabilityTable(policy AtomicProfilePolicy, table *AtomicCapabilityTable) (ResolvedScalarPlan, error) {
	p.Atomics = AtomicCapabilities{}
	if err := p.Validate(); err != nil {
		return ResolvedScalarPlan{}, err
	}
	if p.Profile == "" {
		return ResolvedScalarPlan{}, fmt.Errorf("atomic capabilities require a resolved target profile")
	}
	if err := policy.validate(); err != nil {
		return ResolvedScalarPlan{}, err
	}
	p.Atomics = AtomicCapabilities{snapshot: &atomicCapabilitySnapshot{schema: atomicKeySchema, plan: capabilityPlanBase(p), policy: policy, table: table}}
	return p, nil
}
