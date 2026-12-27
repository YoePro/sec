package sema

import (
	"slices"

	"sec/internal/lexer"
)

// AvailabilityEnd is one source position that may take the value out of a
// Place: a move, a discard or a release.
type AvailabilityEnd struct {
	Place Place
	Token lexer.Token
}

// noteAvailabilityEnd retains where a binding, or a stored field of it, stops
// holding its value, for the run-time state of `is available`.
// Rules: rules/memory/ownership.md — §§ 5, 21.3.
func (a *Analyzer) noteAvailabilityEnd(place Place, token lexer.Token) {
	binding := a.bindingIDs[sourceTokenLocation(place.RootToken)]
	if binding == 0 {
		return
	}
	end := AvailabilityEnd{Place: place, Token: token}
	if slices.ContainsFunc(a.availabilityEnds[binding], func(known AvailabilityEnd) bool {
		return known.Token == token && known.Place.String() == place.String()
	}) {
		return
	}
	if a.availabilityEnds == nil {
		a.availabilityEnds = map[BindingID][]AvailabilityEnd{}
	}
	a.availabilityEnds[binding] = append(a.availabilityEnds[binding], end)
}

// moveAvailabilityEnd names an end by the match arm that takes the payload.
// Rules: rules/control-flow/flowcontrol_match.md — § 19.
func (a *Analyzer) moveAvailabilityEnd(place Place, from, to lexer.Token) {
	ends := a.availabilityEnds[a.bindingIDs[sourceTokenLocation(place.RootToken)]]
	for index := range ends {
		if ends[index].Token == from {
			ends[index].Token = to
		}
	}
}

// AvailabilityEndsOf lists every position that may end a value of the binding.
// Rules: rules/memory/ownership.md — § 21.3; rules/compiler/semantic_ir.md — § 40.
func (a *Analyzer) AvailabilityEndsOf(binding BindingID) []AvailabilityEnd {
	if a == nil {
		return nil
	}
	return slices.Clone(a.availabilityEnds[binding])
}

// FieldPath names the stored fields from the root to the Place; it reports
// false for a Place reached any other way.
// Rules: rules/memory/ownership.md — § 4.
func (p Place) FieldPath() ([]string, bool) {
	var path []string
	for _, projection := range p.Projections {
		if projection.Kind == PlaceUnionPayload {
			// A payload is all its union held.
			break
		}
		if projection.Kind != PlaceField {
			return nil, false
		}
		path = append(path, projection.Name)
	}
	return path, true
}
