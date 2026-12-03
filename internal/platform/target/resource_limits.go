package target

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
)

// ResourceCount and ResourceBytes are distinct quantitative profile domains.
// Their limits cannot be assigned or compared across domains.
// Rules: rules/platform/target_profiles.md §14.
type ResourceCount struct{}
type ResourceBytes struct{}

type resourceUnit interface{ ResourceCount | ResourceBytes }

type ResourceLimitState string

const (
	KnownLimit      ResourceLimitState = "KnownLimit"
	NoDeclaredLimit ResourceLimitState = "NoDeclaredLimit"
	UnknownLimit    ResourceLimitState = "UnknownLimit"
)

// ResourceLimit is an immutable quantitative profile fact. The zero value is
// explicitly UnknownLimit, never zero or unlimited. Finite values use canonical
// nonnegative arbitrary-precision integers rather than compiler-host int widths.
// Provenance records the supplying profile/target/device/runtime/project fact;
// constructing a value does not qualify a target or enforce a runtime budget.
// Rules: rules/platform/target_profiles.md §§14-15,21-22.
type ResourceLimit[Unit resourceUnit] struct {
	unit       Unit
	state      ResourceLimitState
	bound      string
	provenance string
}

// NewKnownResourceLimit snapshots a finite bound and its producer provenance.
// Zero is a valid known bound; absent/negative bounds are invalid, not Unknown.
// Rules: rules/platform/target_profiles.md §§14-15,21-22.
func NewKnownResourceLimit[Unit resourceUnit](value *big.Int, provenance string) (ResourceLimit[Unit], error) {
	if value == nil || value.Sign() < 0 || strings.TrimSpace(provenance) == "" {
		return ResourceLimit[Unit]{}, fmt.Errorf("known resource limit requires a nonnegative bound and provenance")
	}
	return ResourceLimit[Unit]{state: KnownLimit, bound: value.String(), provenance: provenance}, nil
}

// NewNoDeclaredResourceLimit records absence of a finite semantic policy limit.
// It asserts neither infinite physical capacity nor a finite capacity proof.
// Rules: rules/platform/target_profiles.md §§15,17,21.
func NewNoDeclaredResourceLimit[Unit resourceUnit](provenance string) (ResourceLimit[Unit], error) {
	if strings.TrimSpace(provenance) == "" {
		return ResourceLimit[Unit]{}, fmt.Errorf("no-declared resource limit requires provenance")
	}
	return ResourceLimit[Unit]{state: NoDeclaredLimit, provenance: provenance}, nil
}

// NewUnknownResourceLimit records a missing usable bound and its known origin.
// Rules: rules/platform/target_profiles.md §§15,21-22.
func NewUnknownResourceLimit[Unit resourceUnit](provenance string) ResourceLimit[Unit] {
	return ResourceLimit[Unit]{provenance: provenance}
}

// State returns an explicit state even for an unconfigured profile field.
// Rules: rules/platform/target_profiles.md §§15,22.
func (limit ResourceLimit[Unit]) State() ResourceLimitState {
	if limit.state == "" {
		return UnknownLimit
	}
	return limit.state
}

// Provenance returns the source of the supplied constraint, if one is known.
// Rules: rules/platform/target_profiles.md §21.
func (limit ResourceLimit[Unit]) Provenance() string { return limit.provenance }

// FiniteBound returns a detached number only for KnownLimit; absence of a
// declared limit and missing knowledge never become a fabricated numeric bound.
// Rules: rules/platform/target_profiles.md §15.
func (limit ResourceLimit[Unit]) FiniteBound() (*big.Int, bool) {
	if limit.State() != KnownLimit {
		return nil, false
	}
	value, ok := new(big.Int).SetString(limit.bound, 10)
	return value, ok
}

// ProvesWithinFiniteLimit compares an exact, nonnegative demand with an explicit
// finite bound. NoDeclaredLimit is a policy fact, not a physical capacity proof;
// UnknownLimit never proves even zero demand fits. Enforcement remains separate.
// A successful comparison does not establish physical provisioning or activate
// a capability such as heap allocation.
// Rules: rules/platform/target_profiles.md §§15-18.
func (limit ResourceLimit[Unit]) ProvesWithinFiniteLimit(demand *big.Int) bool {
	bound, known := limit.FiniteBound()
	return known && demand != nil && demand.Sign() >= 0 && demand.Cmp(bound) <= 0
}

// resourceLimitUnit preserves the semantic unit in JSON/tooling transport.
// Rules: rules/platform/target_profiles.md §14.
func resourceLimitUnit[Unit resourceUnit]() string {
	var unit Unit
	if _, count := any(unit).(ResourceCount); count {
		return "count"
	}
	return "bytes"
}

// ResourceLimitSnapshot is detached transport data, not a validated limit or
// target qualification. Consumers import it through ResourceLimit's validator.
// Rules: rules/platform/target_profiles.md §§14-15,21-22.
type ResourceLimitSnapshot struct {
	State      ResourceLimitState `json:"state"`
	Unit       string             `json:"unit"`
	Value      *string            `json:"value,omitempty"`
	Provenance string             `json:"provenance,omitempty"`
}

// Snapshot exposes the canonical transport shape without exposing mutable fact
// storage; schema-based consumers use this same owner-defined representation.
// Rules: rules/platform/target_profiles.md §§14-15,21-22.
func (limit ResourceLimit[Unit]) Snapshot() ResourceLimitSnapshot {
	record := ResourceLimitSnapshot{State: limit.State(), Unit: resourceLimitUnit[Unit](), Provenance: limit.provenance}
	if limit.State() == KnownLimit {
		value := limit.bound
		record.Value = &value
	}
	return record
}

// MarshalJSON retains explicit Unknown/NoDeclared states, domain and arbitrary-
// precision finite values in profile/tooling snapshots; it never emits null.
// Rules: rules/platform/target_profiles.md §§14-15,21-22.
func (limit ResourceLimit[Unit]) MarshalJSON() ([]byte, error) {
	return json.Marshal(limit.Snapshot())
}

// UnmarshalJSON validates every state/domain/value before replacing the fact.
// Missing/null/duplicate/unknown fields and cross-domain values fail closed;
// transport preserves supplied facts, not their target qualification/trust.
// Rules: rules/platform/target_profiles.md §§14-15,21-22.
func (limit *ResourceLimit[Unit]) UnmarshalJSON(data []byte) error {
	// Reject duplicate keys as well as unknown fields: an ambiguous record
	// must not select a different bound for different consumers.
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return fmt.Errorf("resource limit requires an explicit state/unit record")
	}
	seen := map[string]bool{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return err
		}
		name, _ := key.(string)
		if seen[name] || (name != "state" && name != "unit" && name != "value" && name != "provenance") {
			return fmt.Errorf("duplicate or unknown resource-limit field %q", name)
		}
		seen[name] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return err
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("resource-limit field %q cannot be null", name)
		}
	}
	var record ResourceLimitSnapshot
	if err := json.Unmarshal(data, &record); err != nil {
		return err
	}
	if record.Unit != resourceLimitUnit[Unit]() {
		return fmt.Errorf("resource limit requires unit %s, got %q", resourceLimitUnit[Unit](), record.Unit)
	}
	var resolved ResourceLimit[Unit]
	switch record.State {
	case KnownLimit:
		if record.Value == nil {
			return fmt.Errorf("KnownLimit requires a finite value")
		}
		value, ok := new(big.Int).SetString(*record.Value, 10)
		if !ok || value.Sign() < 0 || value.String() != *record.Value {
			return fmt.Errorf("resource bound must be a canonical nonnegative decimal integer")
		}
		resolved, err = NewKnownResourceLimit[Unit](value, record.Provenance)
	case NoDeclaredLimit:
		resolved, err = NewNoDeclaredResourceLimit[Unit](record.Provenance)
	case UnknownLimit:
		resolved = NewUnknownResourceLimit[Unit](record.Provenance)
	default:
		return fmt.Errorf("unknown resource-limit state %q", record.State)
	}
	if err != nil {
		return err
	}
	if record.State != KnownLimit && record.Value != nil {
		return fmt.Errorf("only KnownLimit may carry a finite value")
	}
	*limit = resolved
	return nil
}

// ProfileResourceLimits keeps each canonical resource independent. An absent
// producer leaves UnknownLimit; profile family/allocation activation never
// implies a byte budget, count limit or physical capacity. This is a fact model,
// not the resource enforcement, context-policy or source configuration engine.
// Rules: rules/platform/target_profiles.md §§14-18,22.
type ProfileResourceLimits struct {
	MaximumTasks, MaximumDetachedTasks, MaximumTasksPerParent ResourceLimit[ResourceCount]
	MaximumThreads, SchedulerQueueCapacity                    ResourceLimit[ResourceCount]
	MainStackBudget, ThreadStackBudget, TaskStackBudget       ResourceLimit[ResourceBytes]
	InterruptStackBudget, StaticStorageBudget, HeapBudget     ResourceLimit[ResourceBytes]
}
