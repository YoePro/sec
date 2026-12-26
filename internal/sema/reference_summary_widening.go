package sema

import "sec/internal/lexer"

// referenceSummaryGrowthLimit is the number of rounds that may extend a
// returned origin before the ranges it names are widened. A chain of distinct
// functions extends a summary once; only a recursion keeps extending it.
const referenceSummaryGrowthLimit = 2

// widenGrowingSummary ends the growth of a recursion that narrows a range on
// every level, as in `return Tail(ref s[1..], n - 1)`: the ranges of one place
// become one range of it with unknown bounds. The place is still the only
// storage the result depends on, and no element of the result is identified
// with an element of the place.
// Rules: rules/memory/lifetime_analysis.md — §§ 28.2-28.3; rules/analysis/escape_analysis.md — "Recursive summaries";
// rules/compiler/compiler_analysis.md — § 14(1)-(3).
func (a *Analyzer) widenGrowingSummary(token lexer.Token, previous localReferenceOrigin, known bool, current localReferenceOrigin) localReferenceOrigin {
	if !a.summaryPass || !known || sameReferenceOrigin(previous, current) {
		return current
	}
	if a.referenceSummaryGrowth == nil {
		a.referenceSummaryGrowth = map[sourceTokenKey]int{}
	}
	key := sourceTokenLocation(token)
	a.referenceSummaryGrowth[key]++
	if a.referenceSummaryGrowth[key] < referenceSummaryGrowthLimit {
		return current
	}
	return widenRanges(current)
}

// widenRanges joins the ranges of each place in origin, and of each part it
// contains.
// Rules: rules/memory/lifetime_analysis.md — § 28.3(1); rules/memory/borrowing.md — § 14.4.
func widenRanges(origin localReferenceOrigin) localReferenceOrigin {
	origin = cloneLocalReferenceOrigin(origin)
	for path, part := range origin.Contained {
		origin.Contained[path] = widenRanges(part)
	}
	places := localOriginPlaces(origin)
	if origin.Unknown || len(places) < 2 {
		return origin
	}
	prefixes := make([]Place, len(places))
	ranged := make([]bool, len(places))
	for index, place := range places {
		prefix := clonePlace(place)
		for position, projection := range prefix.Projections {
			if projection.Kind == PlaceSlice {
				prefix.Projections = prefix.Projections[:position]
				ranged[index] = position == len(place.Projections)-1 || place.Projections[position+1].Kind == PlaceSlice
				break
			}
		}
		prefixes[index] = prefix
	}
	widened := make([]Place, 0, len(places))
	for index, place := range places {
		joins, joinedRange := false, Place{}
		for other := range places {
			if other != index && samePlaceIdentity(prefixes[index], prefixes[other]) && (ranged[index] || ranged[other]) {
				joins = true
			}
			if joinedRange.Type.Kind == "" && ranged[other] && samePlaceIdentity(prefixes[index], prefixes[other]) {
				joinedRange = places[other]
			}
		}
		if joins {
			position := len(prefixes[index].Projections)
			unknown := PlaceProjection{Kind: PlaceSlice, Token: joinedRange.Projections[position].Token}
			place = clonePlace(joinedRange)
			place.Projections = append(place.Projections[:position], unknown)
		}
		widened = append(widened, place)
	}
	return localOriginWithPlaces(origin, widened)
}
