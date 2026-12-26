package sema

import (
	"fmt"
	"sort"
	"strings"
)

// LifetimeFacts enumerates accepted holder facts in deterministic source order.
// Safety facts are produced at every depth; this read-only query adds no proof,
// budget exemption or new lifetime inference.
// Rules: rules/memory/lifetime_analysis.md — §§1(2),32.3,33.1–33.2;
// rules/compiler/compiler_analysis.md — §§55,60,62.
func (a *Analyzer) LifetimeFacts() []ResolvedLifetimeFact {
	if a == nil {
		return nil
	}
	facts := make([]ResolvedLifetimeFact, 0, len(a.lifetimeFacts))
	for key := range a.lifetimeFacts {
		if fact, ok := a.ResolvedLifetimeAt(key.File, key.Line, key.Column); ok {
			facts = append(facts, fact)
		}
	}
	sort.Slice(facts, func(i, j int) bool {
		x, y := facts[i].HolderToken, facts[j].HolderToken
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

// DisplayLines presents canonical holder origins and validity dependencies for
// CLI and editor at every analysis depth, without exposing internal region IDs.
// Rules: rules/memory/lifetime_analysis.md — §§33.1–33.2;
// rules/compiler/semantic_ir.md — §109(1–4).
func (fact ResolvedLifetimeFact) DisplayLines() []string {
	lines := fact.kindLines()
	if fact.ReturnedBy != "" {
		source := "an origin the callee summary leaves unknown"
		if len(fact.ReturnedFrom) > 0 {
			source = "`" + strings.Join(fact.ReturnedFrom, "` or `") + "`"
		}
		lines = append(lines, fmt.Sprintf("- returned reference: `%s` returns a reference into %s", fact.ReturnedBy, source))
	}
	if fact.Origin != "" && !strings.HasPrefix(fact.Origin, "$") {
		origin := fmt.Sprintf("- origin: `%s`", fact.Origin)
		if fact.OriginToken.Line > 0 {
			origin += fmt.Sprintf(" (%d:%d)", fact.OriginToken.Line, fact.OriginToken.Column)
		}
		if fact.Storage != "" {
			origin += fmt.Sprintf(", %s storage", fact.Storage)
		}
		lines = append(lines, origin)
	}
	if fact.ArenaDomain != "" {
		lines = append(lines, fmt.Sprintf("- generation: valid in Arena epoch %d of its domain", fact.Generation))
		if len(fact.Invalidations) == 0 {
			lines = append(lines, "- invalidation: no later Reset or Release of that Arena in this analysis")
		} else {
			sites := []string{}
			for _, invalidation := range fact.Invalidations {
				sites = append(sites, fmt.Sprintf("%s at %d:%d", invalidation.Kind, invalidation.Source.Line, invalidation.Source.Column))
			}
			lines = append(lines, "- invalidation: ends the reference's validity at "+strings.Join(sites, ", ")+"; a later use is rejected")
		}
	} else if fact.Validity == ReferenceValidityProven {
		referent := "its referent"
		if fact.Origin != "" && !strings.HasPrefix(fact.Origin, "$") {
			referent = "`" + fact.Origin + "`"
		} else if len(fact.ReturnedFrom) > 0 {
			referent = "`" + strings.Join(fact.ReturnedFrom, "` or `") + "`"
		}
		lines = append(lines, "- invalidation: none while the reference is needed; moving, freeing or replacing "+referent+" before then is rejected")
	}
	lines = append(lines, fact.guaranteeLines()...)
	lines = append(lines, fmt.Sprintf("- retained by: `%s`; %s", fact.Holder, lifetimeDependencyEndSpelling(fact.Ends)))
	return lines
}

// kindLines names the reference category and the extent it reaches, saying
// where a bound is only known at run time.
// Rules: rules/memory/reference_model.md — §§ 79(2)-(4).
func (fact ResolvedLifetimeFact) kindLines() []string {
	kind := ""
	switch fact.Kind {
	case ReferenceSharedDirect:
		kind = "shared (`ref`)"
	case ReferenceMutableDirect:
		kind = "mutable (`ref mut`)"
	default:
		return nil
	}
	if fact.View {
		kind += " slice"
	}
	bounds, extent := "one value", fact.Bounds
	switch {
	case fact.View && extent.Length != "":
		bounds = fmt.Sprintf("%s elements, `%s..<%s` of its source", extent.Length, extent.Start, extent.End)
	case fact.View:
		bounds = "the length is known at run time and carried by the slice"
	case extent.Length != "":
		bounds = extent.Length + " elements, fixed by the type"
	}
	if extent.RangeChecked {
		bounds += "; the range is checked where the slice is created"
	}
	return []string{"- reference: " + kind, "- bounds: " + bounds}
}

// guaranteeLines keeps what the language promises about a use apart from how
// the selected plan represents the reference; the second may change with the
// target or profile, the first may not.
// Rules: rules/memory/reference_model.md — §§ 33–34, 45, 79(2), 79(4).
func (fact ResolvedLifetimeFact) guaranteeLines() []string {
	switch fact.Validity {
	case ReferenceValidityProven:
		representation := "one address"
		if fact.View {
			representation = "an address and a length"
		}
		return []string{
			"- guarantee: every accepted use reaches the live referent; proven at compile time, no validity check at run time",
			"- representation: " + representation,
		}
	case ReferenceValidityDynamicEpoch:
		representation := fmt.Sprintf("an address, the location of the Arena's current epoch and the expected %d-bit epoch", fact.EpochBits)
		if fact.View {
			representation = "none selected yet for a slice in Arena storage (MD-167)"
		}
		return []string{
			"- guarantee: every use reaches the live referent or panics with `InvalidReferenceGeneration`; each access is checked at run time",
			"- representation: " + representation,
		}
	}
	return nil
}

// lifetimeDependencyEndSpelling labels the canonical borrow-end presentation.
// Rules: rules/memory/lifetime_analysis.md — §§9.1,33.2.
func lifetimeDependencyEndSpelling(ends []ReferenceLifetimeEnd) string {
	text := ReferenceLifetimeEndDescription(ends)
	if text == "when the holder goes out of scope" {
		return "the dependency ends when the holder goes out of scope"
	}
	return "the dependency ends " + text
}

// ReferenceLifetimeEndDescription describes resolved end sites, preferring the
// last-required-use end over a redundant scope-exit end of the same holder.
// Rules: rules/memory/borrowing.md — non-lexical lifetimes;
// rules/corrections/applied/md065-path-exact-borrow-end-correction-20261021.md — §8.1(9).
func ReferenceLifetimeEndDescription(ends []ReferenceLifetimeEnd) string {
	if len(ends) == 0 {
		return "when the holder goes out of scope"
	}
	// A last-required-use end drops the borrow (MD-065), so a later
	// scope-exit end of the same holder is not a second live-range end.
	parts := []string{}
	seen := map[string]bool{}
	for _, end := range ends {
		if end.Before.Line > 0 {
			part := fmt.Sprintf("after its last required use, before %d:%d", end.Before.Line, end.Before.Column)
			if !seen[part] {
				seen[part] = true
				parts = append(parts, part)
			}
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "; ")
	}
	for _, end := range ends {
		part := "at scope exit"
		if end.Source.Line > 0 {
			part = fmt.Sprintf("at scope exit or rebinding, %d:%d", end.Source.Line, end.Source.Column)
		}
		if !seen[part] {
			seen[part] = true
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "; ")
}
