package sema

import (
	"sort"
	"strings"

	"sec/internal/lexer"
)

// AvailabilityOrigin identifies a continuing-path ownership end. Certainty is
// kept separately: distinct causes never imply a conditional availability state.
// Rules: rules/memory/ownership.md — §§5–6,20–21;
// rules/control-flow/flowcontrol_match.md — §18(6–10).
type AvailabilityOrigin struct {
	Source lexer.Token
	Reason string
}

// branchPlaceAvailability reads a Place's exact mask and its containing masks
// from one predecessor. A definitely ended ancestor also ends the child, while
// a definite child end remains definite beneath a conditional ancestor mask.
// A descendant never ends an independently usable sibling or the whole owner.
// Rules: rules/memory/ownership.md — §§5.4–5.6,14,20–21;
// rules/control-flow/flowcontrol_match.md — §18.
func branchPlaceAvailability(branch branchAnalysis, key string) (placeAvailability, []AvailabilityOrigin) {
	certainty := availabilityAvailable
	var origins []AvailabilityOrigin
	for candidate := key; candidate != ""; {
		if token, exists := branch.moved[candidate]; exists {
			state := branch.availabilityStates[candidate]
			if state.Availability == availabilityUnavailable {
				certainty = availabilityUnavailable
			} else if certainty == availabilityAvailable {
				certainty = state.Availability
			}
			if len(state.Origins) > 0 {
				origins = append(origins, state.Origins...)
			} else {
				origins = append(origins, AvailabilityOrigin{Source: token, Reason: state.Reasons})
			}
		}
		i := strings.LastIndexAny(candidate, ".[")
		if i < 0 {
			break
		}
		candidate = candidate[:i]
	}
	return certainty, origins
}

// canonicalAvailabilityOrigins detaches, deduplicates and source-orders the
// complete continuing-path witnesses without choosing one path as all paths.
// Rules: rules/memory/ownership.md — §6; rules/tooling/diagnostics.md — §§8–9,28.
func canonicalAvailabilityOrigins(origins []AvailabilityOrigin) []AvailabilityOrigin {
	seen := map[AvailabilityOrigin]bool{}
	var out []AvailabilityOrigin
	for _, origin := range origins {
		if !seen[origin] {
			seen[origin] = true
			out = append(out, origin)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		x, y := out[i], out[j]
		if x.Source.File != y.Source.File {
			return x.Source.File < y.Source.File
		}
		if x.Source.Line != y.Source.Line {
			return x.Source.Line < y.Source.Line
		}
		if x.Source.Column != y.Source.Column {
			return x.Source.Column < y.Source.Column
		}
		return x.Reason < y.Reason
	})
	return out
}
