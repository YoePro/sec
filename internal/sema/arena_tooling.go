package sema

import (
	"fmt"
	"sort"
)

// ArenaFacts enumerates source-qualified, detached Arena observations in source
// order. Epochs are recorded analysis facts, not reconstructed reset counts or
// a promise about physical epoch representation. Missing creation stays absent.
// Rules: rules/compiler/semantic_ir.md — §109; rules/memory/arena.md — §122.
func (a *Analyzer) ArenaFacts() []ResolvedArenaFact {
	if a == nil {
		return nil
	}
	facts := make([]ResolvedArenaFact, 0, len(a.arenaUses))
	for key := range a.arenaUses {
		if fact, ok := a.ResolvedArenaAt(key.File, key.Line, key.Column); ok {
			facts = append(facts, fact)
		}
	}
	sort.Slice(facts, func(i, j int) bool {
		x, y := facts[i].Source, facts[j].Source
		if x.File != y.File {
			return x.File < y.File
		}
		if x.Line != y.Line {
			return x.Line < y.Line
		}
		return x.Column < y.Column
	})
	return facts
}

// DisplayLines presents recorded domain, epoch and backing evidence identically
// in CLI and editor inspection. Provider requirements never imply a verified
// physical provider or a capacity/lifetime proof.
// Rules: rules/memory/arena.md — §§4.2,10–12,44,77,122;
// rules/compiler/semantic_ir.md — §109.
func (fact ResolvedArenaFact) DisplayLines() []string {
	domain := fact.Domain
	lines := []string{fmt.Sprintf("- domain: `%s`", domain)}
	profile := "hosted analysis default"
	if fact.Profile != "" {
		profile = "`" + fact.Profile + "`"
	}
	if creation := fact.Creation; creation != nil {
		lines = append(lines, fmt.Sprintf("- created by: `Arena.%s` at %d:%d", creation.Constructor, creation.Source.Line, creation.Source.Column))
		if creation.Constructor == "FromBuffer" {
			lines = append(lines, fmt.Sprintf("- backing: borrowed `%s` for the whole Arena lifetime; no provider is involved", creation.Backing))
		} else {
			kind := "owned backing"
			if creation.Constructor == "Growable" {
				kind = "owned, growable backing (later growth acquires segments from the provider)"
			}
			lines = append(lines, "- backing: "+kind)
			lines = append(lines, "- provider: the selected target/profile backing provider (profile "+profile+")")
		}
		if creation.Capacity != "" {
			capacity := "`" + creation.Capacity + "`"
			if creation.CapacityValue != "" && creation.CapacityValue != creation.Capacity {
				capacity += " = " + creation.CapacityValue
			}
			lines = append(lines, "- capacity: "+capacity+" bytes requested")
		}
	} else {
		lines = append(lines, "- created by: the caller; backing, provider and capacity belong to that domain's creation")
	}
	epoch := fmt.Sprintf("- epoch: %d (Reset calls on the analyzed path before this point)", fact.Epoch)
	if fact.Epoch == 0 {
		epoch = "- epoch: 0 (no Reset before this point on the analyzed path)"
	}
	lines = append(lines, epoch)
	lines = append(lines, "- profile: "+profile)
	return lines
}
