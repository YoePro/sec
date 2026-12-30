package deadlock

import (
	"fmt"
	"sort"
)

// ResourceAliasRelation never treats different opaque IDs as proof of disjoint
// backing. Same resources must already use the same canonical actual identity.
// Rules: rules/analysis/deadlock_analysis.md §§5,32,40,43.
type ResourceAliasRelation string

const (
	AliasUnknown  ResourceAliasRelation = ""
	AliasSame     ResourceAliasRelation = "same"
	AliasDisjoint ResourceAliasRelation = "disjoint"
	AliasPossible ResourceAliasRelation = "may-alias"
)

type ResourceAlias struct {
	Left, Right NodeID
	Relation    ResourceAliasRelation
}

type CallResourceBinding struct{ Symbolic, Actual NodeID }

// SummaryCall supplies canonical caller-snapshot bindings, not argument names.
// All resource origins, including static/captured/allocation/unknown roots, need
// an explicit binding. The scope must match the summary's semantic snapshot.
// NonReentrantExclusive is positive producer evidence of resource semantics;
// absence cannot be interpreted as either reentrancy or capacity one.
// Rules: rules/analysis/deadlock_analysis.md §§5,28–29,38–43,47,81–82.
type SummaryCall struct {
	Scope, Site           string
	Bindings              []CallResourceBinding
	Relations             []ResourceAlias
	NonReentrantExclusive []NodeID
}

type resourceAliasPair struct{ left, right NodeID }
type summaryCallBindings struct {
	actual    map[NodeID]NodeID
	resources []NodeID
	relations map[resourceAliasPair]ResourceAliasRelation
	exclusive map[NodeID]bool
}

// aliasPair orders a canonical unordered identity relation without parsing IDs.
// Rules: rules/analysis/deadlock_analysis.md §§5,43,82.
func aliasPair(a, b NodeID) resourceAliasPair {
	if a > b {
		a, b = b, a
	}
	return resourceAliasPair{a, b}
}

// relation preserves Same, Disjoint, MayAlias and unavailable precision. It
// never guesses disjointness from two distinct bound identities.
// Rules: rules/analysis/deadlock_analysis.md §§5,32(4)–(6),43.
func (b summaryCallBindings) relation(a, c NodeID) ResourceAliasRelation {
	if a == c {
		return AliasSame
	}
	return b.relations[aliasPair(a, c)]
}

// prepareSummaryCall validates every binding and relation before constructing
// any flow, rejecting missing/extra bindings and contradictory identity facts.
// Rules: rules/analysis/deadlock_analysis.md §§5,28–29,38–43,82.
func prepareSummaryCall(input SummaryInput, call SummaryCall, callerResources []NodeID) (summaryCallBindings, error) {
	b := summaryCallBindings{actual: map[NodeID]NodeID{}, relations: map[resourceAliasPair]ResourceAliasRelation{}, exclusive: map[NodeID]bool{}}
	if call.Site == "" || call.Scope != input.Flow.Scope {
		return b, fmt.Errorf("summary call requires a site and the same canonical snapshot scope")
	}
	declared, actual := map[NodeID]bool{}, map[NodeID]bool{}
	for _, r := range input.Resources {
		declared[r.ID] = true
	}
	for _, binding := range call.Bindings {
		if !declared[binding.Symbolic] || binding.Actual == "" || b.actual[binding.Symbolic] != "" {
			return b, fmt.Errorf("invalid or duplicate summary binding %q", binding.Symbolic)
		}
		b.actual[binding.Symbolic] = binding.Actual
		actual[binding.Actual] = true
	}
	if len(b.actual) != len(declared) {
		return b, fmt.Errorf("summary call requires a binding for every symbolic resource")
	}
	callerSeen := map[NodeID]bool{}
	for _, id := range callerResources {
		if id == "" || callerSeen[id] {
			return b, fmt.Errorf("empty or duplicate caller resource %q", id)
		}
		callerSeen[id] = true
		actual[id] = true
	}
	for _, r := range call.Relations {
		key := aliasPair(r.Left, r.Right)
		_, duplicate := b.relations[key]
		if !actual[r.Left] || !actual[r.Right] || duplicate ||
			(r.Relation != AliasUnknown && r.Relation != AliasSame && r.Relation != AliasDisjoint && r.Relation != AliasPossible) ||
			((r.Relation == AliasSame) != (r.Left == r.Right)) {
			return b, fmt.Errorf("invalid, duplicate or contradictory resource relation %q/%q", r.Left, r.Right)
		}
		b.relations[key] = r.Relation
	}
	for _, id := range call.NonReentrantExclusive {
		if !actual[id] || b.exclusive[id] {
			return b, fmt.Errorf("invalid or duplicate non-reentrant resource %q", id)
		}
		b.exclusive[id] = true
	}
	for id := range actual {
		b.resources = append(b.resources, id)
	}
	sort.Slice(b.resources, func(i, j int) bool { return b.resources[i] < b.resources[j] })
	return b, nil
}
