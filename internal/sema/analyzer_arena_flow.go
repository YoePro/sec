// Arena epoch state across continuing branches, loop backedges and exits.
// Rules: rules/control-flow/flowcontrol_while.md — §§28–29;
// rules/control-flow/flowcontrol_for.md — §§30–31, 42;
// rules/memory/arena.md — §§4.5, 38;
// rules/corrections/applied/correction25-20260823.md — Parts I–II.
package sema

import (
	"sort"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// copyArenaGenerations detaches per-domain epoch flow state so speculative
// branches and loop replays cannot mutate their entry snapshots.
// Rules: rules/memory/arena.md — §4.5;
// rules/corrections/applied/correction25-20260823.md — Part I, loop-header state.
func copyArenaGenerations(in map[string]int) map[string]int {
	out := make(map[string]int, len(in))
	for name, generation := range in {
		out[name] = generation
	}
	return out
}

// mergeContinuingArenaGenerations joins represented epochs from branches
// that continue, excluding terminated paths from the continuation state.
// Rules: rules/control-flow/flowcontrol_if.md — §§19, 27; rules/memory/arena.md — §38.
func mergeContinuingArenaGenerations(before map[string]int, branches ...branchAnalysis) map[string]int {
	merged := copyArenaGenerations(before)
	for _, branch := range branches {
		if !branch.continues {
			continue
		}
		for name, generation := range branch.arenaGenerations {
			if generation > merged[name] {
				merged[name] = generation
			}
		}
	}
	return merged
}

// arenaGenerationStatesEqual compares the complete represented epoch
// state so an Arena-only backedge change can trigger next-iteration checking.
// Rules: rules/corrections/applied/correction25-20260823.md — Part I, required correction 3;
// rules/control-flow/flowcontrol_while.md — §28; rules/control-flow/flowcontrol_for.md — §§30–31, 42.
func arenaGenerationStatesEqual(left, right map[string]int) bool {
	if len(left) != len(right) {
		return false
	}
	for name, generation := range left {
		other, exists := right[name]
		if !exists || other != generation {
			return false
		}
	}
	return true
}

// mergeArenaGenerationMaxInto preserves the greatest represented epoch
// on a flow join so earlier references cannot become current through merging.
// The integer approximation does not implement runtime epoch rekey/retirement.
// Rules: rules/memory/arena.md — §38(1–6);
// rules/corrections/applied/correction25-20260823.md — Part I, loop-header state.
func mergeArenaGenerationMaxInto(merged, next map[string]int) {
	for name, generation := range next {
		if current, ok := merged[name]; !ok || generation > current {
			merged[name] = generation
		}
	}
}

// visibleArenaDomains lists, sorted, the ArenaDomains of the Arena owners and
// Arena references visible where a defer registers; an owner that has no
// domain yet receives it here, in the registering scope.
// Rules: rules/memory/arena.md — §§ 4.2, 7.
func (a *Analyzer) visibleArenaDomains() []string {
	seen := map[string]bool{}
	var names []string
	for name, symbol := range a.symbols.all() {
		arena := symbol.Type.Kind != ReferenceType && symbol.Type.Name == "Arena"
		reference := symbol.Type.Kind == ReferenceType && symbol.Type.Element != nil && symbol.Type.Element.Name == "Arena"
		if (arena || reference) && symbol.Local {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var domains []string
	for _, name := range names {
		symbol, _ := a.symbols.lookup(name)
		if domain, ok := a.arenaReceiverDomain(&ast.Identifier{Token: symbol.Token, Value: name}); ok && !seen[domain] {
			seen[domain] = true
			domains = append(domains, domain)
		}
	}
	sort.Strings(domains)
	return domains
}

// deferArenaEntry relates the epoch of an ArenaDomain where a defer
// registered to the symbolic cleanup-time epoch its body starts from.
type deferArenaEntry struct {
	registration, entry int
}

// enterDeferArenaEpochs gives every represented ArenaDomain a symbolic
// cleanup-time epoch for the defer body at token: the body runs at cleanup,
// after operations the function performs later, so an operation in it must
// not claim the epoch transition of the registration point (and two Resets
// never claim the same transition). The epoch is distinct from every
// generation of the function body and deterministic per defer site.
// Rules: rules/control-flow/defer.md — § 24; rules/memory/arena.md — § 38;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 139–140.
func (a *Analyzer) enterDeferArenaEpochs(token lexer.Token, domains []string) {
	if len(domains) == 0 {
		return
	}
	entries := make(map[string]deferArenaEntry, len(domains))
	for domain, entry := range a.deferArenaEntries {
		entries[domain] = entry
	}
	base := -(token.Line*1_000_000 + token.Column*1_000)
	for _, domain := range domains {
		generation := a.arenaGenerations[domain]
		registration := generation
		if outer, nested := entries[domain]; nested && outer.entry == generation {
			registration = outer.registration
		}
		entries[domain] = deferArenaEntry{registration: registration, entry: base}
		a.arenaGenerations[domain] = base
	}
	a.deferArenaEntries = entries
}

// arenaGenerationCurrent reports whether a reference of generation still
// sees the current epoch of domain. In a defer body a reference of the
// registration epoch is current while the body has not advanced the domain:
// a registered deferred use keeps every later Reset or Release of its Arena
// in the function body rejected, so that epoch is still the epoch at cleanup.
// Rules: rules/memory/arena.md — §§ 38(1)–(4), 44(1); rules/control-flow/defer.md — §§ 9–11, 24.
func (a *Analyzer) arenaGenerationCurrent(domain string, generation int) bool {
	current := a.arenaGenerations[domain]
	if generation == current {
		return true
	}
	entry, deferred := a.deferArenaEntries[domain]
	return deferred && a.inDeferBlock && current == entry.entry && generation == entry.registration
}
