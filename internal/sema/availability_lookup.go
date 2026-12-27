package sema

import (
	"sec/internal/lexer"
	"strings"
)

// unavailablePlace chooses a deterministic ownership witness: definite loss
// outranks a possible loss, and a covering loss outranks a partial descendant
// at equal certainty. Whole-owner and child masks can coexist after arm joins.
// A moved reference holder does not end its transferred referent's ownership.
// Rules: rules/memory/ownership.md — §§5–6,14,20–21;
// rules/memory/reference_model.md — §3.2(5);
// rules/control-flow/flowcontrol_match.md — §18.
func (a *Analyzer) unavailablePlace(place Place) (lexer.Token, string, bool, bool) {
	key := place.String()
	best := ""
	bestPartial := false
	for candidate := range a.availabilityStates {
		if candidate == place.Root && a.referentOfMovedHolder(place) {
			continue
		}
		covers := candidate == key || strings.HasPrefix(key, candidate+".") || strings.HasPrefix(key, candidate+"[")
		partial := strings.HasPrefix(candidate, key+".") || strings.HasPrefix(candidate, key+"[")
		if !covers && !partial {
			continue
		}
		better := best == ""
		if !better {
			possible := isConditionallyUnavailable(a.availabilityStates[candidate])
			bestPossible := isConditionallyUnavailable(a.availabilityStates[best])
			switch {
			case possible != bestPossible:
				better = !possible
			case partial != bestPartial:
				better = !partial
			case len(candidate) != len(best):
				better = len(candidate) > len(best)
			default:
				better = candidate < best
			}
		}
		if better {
			best, bestPartial = candidate, partial
		}
	}
	if best != "" {
		return a.availabilityStates[best].Source, best, bestPartial, true
	}
	return lexer.Token{}, "", false, false
}
