package sema

import "strings"

// matchArmHoldsNothing reports an arm that selects only variants whose end runs
// no code. In it the matched value owns nothing that needs destruction, just as
// after an arm that moved the payload out, and the value's own tag tells the
// two apart. The subject is an immutable local or a parameter matched by value;
// a parameter the body changes is excluded when requirements are listed.
// Rules: rules/memory/destruction.md — §§ 10.1, 11.1(3), 11.2(4).
func (a *Analyzer) matchArmHoldsNothing(root string, subjectType Type, info matchPatternInfo, seenKinds, seenVariants map[string]bool) bool {
	symbol, known := a.symbols.lookup(root)
	if !known || subjectType.CustomFree {
		return false
	}
	if _, parameter := a.ownedCleanupParameters[a.bindingIDs[sourceTokenLocation(symbol.Token)]]; symbol.Mutable && !parameter {
		return false
	}
	trivial := func(typ *Type) bool { return typ == nil || !mayRequireDestruction(*typ) }
	if subjectType.Kind == ResultType && len(subjectType.TypeArgs) == 2 {
		state := matchArmTopState(subjectType, info)
		holds := func(name string, index int) bool {
			possible := state == name || info.Kind == "catchall" && !seenKinds[name]
			return possible && !trivial(&subjectType.TypeArgs[index])
		}
		return (state != "" || info.Kind == "catchall") && !holds("Ok", 0) && !holds("Err", 1)
	}
	if subjectType.Kind != UnionType {
		return false
	}
	selected := info.Variant
	if selected == "" && isOptionType(subjectType) {
		selected = matchArmTopState(subjectType, info)
	}
	if selected == "" && info.Kind != "catchall" {
		return false
	}
	found := false
	for _, variant := range subjectType.UnionVariants {
		if selected != "" && variant.Name != selected || selected == "" && (seenVariants[variant.Name] || seenKinds[variant.Name]) {
			continue
		}
		found = true
		if !trivial(variant.Payload) {
			return false
		}
		for index := range variant.PayloadFields {
			if !trivial(&variant.PayloadFields[index].Type) {
				return false
			}
		}
	}
	return found || selected == ""
}

// variantPayloadRoot splits a key that names the whole payload of a binding's
// active variant, `u.<A>`, and returns the binding.
// Rules: rules/memory/ownership.md — § 4.
func variantPayloadRoot(key string) (string, bool) {
	root, variant, found := strings.Cut(key, ".<")
	return root, found && strings.HasSuffix(variant, ">") && !strings.ContainsAny(root, ".[") && !strings.ContainsAny(variant, ".[")
}

// emptiedOwner reports a path on which root holds nothing that needs
// destruction: its variant has nothing, the active payload moved out, or the
// whole value ended.
// Rules: rules/memory/destruction.md — § 11.1(3).
func (branch branchAnalysis) emptiedOwner(root string) bool {
	gone := func(state unavailablePlaceState) bool { return state.Settled || !isConditionallyUnavailable(state) }
	if whole, ended := branch.availabilityStates[root]; branch.emptied[root] || ended && gone(whole) {
		return true
	}
	for key, state := range branch.availabilityStates {
		if owner, payload := variantPayloadRoot(key); payload && owner == root && gone(state) {
			return true
		}
	}
	return false
}

// emptiedOnEveryPath reports whether the binding or active payload that key
// names is gone, or was never there, on all joining paths.
// Rules: rules/memory/destruction.md — § 11.1(3); rules/memory/ownership.md — § 20.
func emptiedOnEveryPath(key string, paths []branchAnalysis) bool {
	root, payload := variantPayloadRoot(key)
	if !payload && strings.ContainsAny(key, ".[") {
		return false
	}
	for _, path := range paths {
		if !path.emptiedOwner(root) {
			return false
		}
	}
	return true
}

// holdsNothingOnAnyPath reports a binding whose active payload has moved out,
// or never needed destruction, on every path that reaches here.
// Rules: rules/memory/destruction.md — §§ 11.1(3), 12.3.
func (a *Analyzer) holdsNothingOnAnyPath(place Place) bool {
	return branchAnalysis{availabilityStates: a.availabilityStates}.emptiedOwner(place.String())
}

// noteChangedOwner records a parameter that may get another variant.
// Rules: rules/declarations/functions.md — § 6; rules/memory/destruction.md — § 11.2(5).
func (a *Analyzer) noteChangedOwner(place Place) {
	binding := a.bindingIDs[sourceTokenLocation(place.RootToken)]
	if _, parameter := a.ownedCleanupParameters[binding]; !parameter {
		return
	}
	if a.changedOwners == nil {
		a.changedOwners = map[BindingID]bool{}
	}
	a.changedOwners[binding] = true
}

// settledByVariant reports a settled Place whose owner keeps its variant in the
// whole body, so that its tag decides the destruction.
// Rules: rules/memory/destruction.md — §§ 11.1(3), 11.2(4).
func (a *Analyzer) settledByVariant(place Place, settled bool) bool {
	return settled && !a.changedOwners[a.bindingIDs[sourceTokenLocation(place.RootToken)]]
}
