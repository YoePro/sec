package sema

import "slices"

// noteDeferRequiredOwners records the owners whose storage a registered defer
// may reach through what name refers to: a borrowed local, or an Arena that
// holds the referent. Such an owner outlives its own scope until the defer ran.
// Rules: rules/control-flow/defer.md — §§ 8, 10, 11; rules/memory/arena.md — §§ 38, 44(1);
// rules/memory/lifetime_analysis.md — §§ 17.1(1)-(2), 18.1(1).
func (a *Analyzer) noteDeferRequiredOwners(name string) {
	visited := map[string]bool{}
	var follow func(string)
	follow = func(holder string) {
		symbol, known := a.symbols.lookup(holder)
		if !known || visited[holder] {
			return
		}
		visited[holder] = true
		if !mayHoldBorrow(symbol.Type) && !typeCarriesReferenceOrigin(symbol.Type) {
			return
		}
		roots := a.borrowedRoots(holder)
		domains := arenaDomainsOf(a.localRefContainers[holder])
		for root := range a.holderOriginRoots(holder, symbol) {
			roots[root] = true
		}
		for _, origin := range referenceOriginAlternatives(symbol.Type) {
			if origin.Storage == StorageOriginArena {
				domains = append(domains, origin.Name)
			} else {
				roots[origin.Name] = true
			}
		}
		for owner := range a.symbols.all() {
			if slices.ContainsFunc(a.ownedArenaDomains(owner), func(domain string) bool { return slices.Contains(domains, domain) }) {
				roots[owner] = true
			}
		}
		for root := range roots {
			if owner, local := a.symbols.lookup(root); local && owner.Local {
				if binding := a.bindingIDs[sourceTokenLocation(owner.Token)]; binding != 0 {
					if a.deferRequiredOwners == nil {
						a.deferRequiredOwners = map[BindingID]bool{}
					}
					a.deferRequiredOwners[binding] = true
				}
			}
			follow(root)
		}
	}
	follow(name)
}

// arenaDomainsOf lists the Arena domains the references of a holder depend on.
// Rules: rules/memory/arena.md — §§ 38, 44(1).
func arenaDomainsOf(origin localReferenceOrigin) []string {
	var domains []string
	for _, arena := range origin.Arena {
		domains = append(domains, arena.Name)
	}
	for _, held := range origin.Contained {
		domains = append(domains, arenaDomainsOf(held)...)
	}
	return domains
}

// DeferRequiresOwner reports a binding that a registered defer reaches through
// a reference, so that its cleanup belongs to the invocation, not its scope.
// Rules: rules/control-flow/defer.md — §§ 8, 10, 11.
func (a *Analyzer) DeferRequiresOwner(binding BindingID) bool {
	return a != nil && a.deferRequiredOwners[binding]
}
