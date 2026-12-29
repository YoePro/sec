package deadlock

import (
	"fmt"
	"sort"
)

// PathTerm retains a canonical symbolic predicate, not a source expression.
// Terms apply within the producer's execution instance; equal predicates in
// different instances do not establish cycle-path incompatibility by themselves.
// Rules: rules/analysis/deadlock_analysis.md §§20–22,49,51–52.
type PathTerm struct {
	Predicate string
	Negated   bool
}

// PathConditionSummary is a finite conjunction. Widened marks lost precision;
// neither retained terms nor an unrestricted summary prove reachable execution,
// overlap, capacity, blocking or absence of guaranteed progress.
// Rules: rules/analysis/deadlock_analysis.md §§20,49–51,57,59.
type PathConditionSummary struct {
	Terms   []PathTerm
	Widened bool
}

// canonicalEdgeEvidence validates and detaches dependency provenance. It never
// infers proof strength from source/context/path presence. Symbolic conjunctions
// are sorted and deduplicated; contradictory terms are malformed input rather
// than grounds for silently removing a dependency or claiming a safe cycle.
// Rules: rules/analysis/deadlock_analysis.md §§20,49–51,57,60–61,82.
func canonicalEdgeEvidence(fact EdgeEvidence) (EdgeEvidence, error) {
	if (fact.Strength != Unknown && fact.Strength != ConservativePossible && fact.Strength != ProvenPossible) || fact.Line < 0 || fact.Column < 0 {
		return EdgeEvidence{}, fmt.Errorf("invalid proof strength or source position")
	}
	fact = cloneEdgeEvidence(fact)
	if fact.Path == nil {
		return fact, nil
	}
	path := *fact.Path
	sort.Slice(path.Terms, func(i, j int) bool {
		if path.Terms[i].Predicate != path.Terms[j].Predicate {
			return path.Terms[i].Predicate < path.Terms[j].Predicate
		}
		return !path.Terms[i].Negated && path.Terms[j].Negated
	})
	unique := path.Terms[:0]
	for _, term := range path.Terms {
		if term.Predicate == "" {
			return EdgeEvidence{}, fmt.Errorf("empty dependency path predicate")
		}
		if len(unique) > 0 && unique[len(unique)-1].Predicate == term.Predicate {
			if unique[len(unique)-1].Negated != term.Negated {
				return EdgeEvidence{}, fmt.Errorf("contradictory dependency path predicate %q", term.Predicate)
			}
			continue
		}
		unique = append(unique, term)
	}
	path.Terms = unique
	fact.Path = &path
	return fact, nil
}

// cloneEdgeEvidence gives each projected edge and published reader independent
// path/uncertainty storage without changing canonical producer facts.
// Rules: rules/analysis/deadlock_analysis.md §§49,61,82.
func cloneEdgeEvidence(fact EdgeEvidence) EdgeEvidence {
	fact.Uncertainty = append([]string(nil), fact.Uncertainty...)
	if fact.Path != nil {
		path := *fact.Path
		path.Terms = append([]PathTerm(nil), path.Terms...)
		fact.Path = &path
	}
	return fact
}

// heldOrderEvidence caps an edge by both the producer's dependency proof and
// its predecessor's held certainty. A definite hold cannot upgrade Unknown;
// a possible hold or widened path cannot retain ProvenPossible strength.
// Rules: rules/analysis/deadlock_analysis.md §§12,19(3)–(4),49–51,57.
func heldOrderEvidence(fact EdgeEvidence, held HeldCertainty) EdgeEvidence {
	if held == PossiblyHeld {
		fact.Uncertainty = append(fact.Uncertainty, "predecessor resource is only possibly held")
	}
	if held == PossiblyHeld || (fact.Path != nil && fact.Path.Widened) {
		if fact.Strength == ProvenPossible {
			fact.Strength = ConservativePossible
		}
	}
	if fact.Path != nil && fact.Path.Widened {
		fact.Uncertainty = append(fact.Uncertainty, "dependency path summary is widened")
	}
	return fact
}
