package sema

import (
	"strconv"
	"strings"

	"sec/internal/ast"
)

// ReturnReferenceOriginKind classifies the external root a returned
// reference may refer to.
type ReturnReferenceOriginKind string

const (
	ReturnOriginParameter ReturnReferenceOriginKind = "parameter"
	ReturnOriginReceiver  ReturnReferenceOriginKind = "receiver"
	ReturnOriginStatic    ReturnReferenceOriginKind = "static"
)

// ReturnReferenceOrigin is one possible origin of a function's returned
// reference: a parameter (by index), the receiver or static storage, and the
// canonical projection path below that root's referent.
type ReturnReferenceOrigin struct {
	Kind      ReturnReferenceOriginKind
	Parameter int
	// Pack marks a variadic parameter, whose every expanded position may be the origin.
	Pack bool
	// Static names the module-level static binding of a static origin.
	Static string
	// StaticModule is the module that declares it; empty when not recorded.
	StaticModule string
	Projections  []PlaceProjection
}

// ReturnReferenceSummary is the read-only returned-reference origin summary
// of one function (package15.md §§ 61-62; semantic_ir.md § 45(12)): the
// finite set of possible origins, or Unknown when Sema could not establish
// it. Roots are positional (parameter index, receiver), never source names.
type ReturnReferenceSummary struct {
	Origins []ReturnReferenceOrigin
	Unknown bool
}

// ReturnReferenceSummaryOf returns the returned-reference origin summary of
// function, or false when its result carries no reference.
func (a *Analyzer) ReturnReferenceSummaryOf(function Function) (ReturnReferenceSummary, bool) {
	if !function.HasReturnOrigin || !typeCarriesReferenceOrigin(function.ReturnType) {
		return ReturnReferenceSummary{}, false
	}
	origin := function.ReturnOrigin
	summary := ReturnReferenceSummary{Unknown: origin.Unknown || len(origin.Contained) != 0}
	for _, place := range localOriginPlaces(origin) {
		resolved := ReturnReferenceOrigin{Projections: append([]PlaceProjection(nil), place.Projections...)}
		switch {
		case strings.HasPrefix(place.Root, "$param:"):
			index, err := strconv.Atoi(strings.TrimPrefix(place.Root, "$param:"))
			if err != nil {
				summary.Unknown = true
				continue
			}
			resolved.Kind, resolved.Parameter = ReturnOriginParameter, index
		case strings.HasPrefix(place.Root, typePackOriginRoot):
			index, err := strconv.Atoi(strings.TrimPrefix(place.Root, typePackOriginRoot))
			if err != nil {
				summary.Unknown = true
				continue
			}
			resolved.Kind, resolved.Parameter, resolved.Pack = ReturnOriginParameter, index, true
		case place.Root == "$receiver":
			resolved.Kind = ReturnOriginReceiver
		case strings.HasPrefix(place.Root, "$static:"):
			resolved.Kind = ReturnOriginStatic
			resolved.StaticModule, resolved.Static = splitStaticOriginRoot(place.Root)
		default:
			summary.Unknown = true
			continue
		}
		summary.Origins = append(summary.Origins, resolved)
	}
	if len(summary.Origins) == 0 {
		summary.Unknown = true
	}
	return summary, true
}

// ReturnedArenaReference reports whether the reference a function returns as
// the success value of a Result lies in an Arena its caller lends (dynamic),
// and whether another return hands over a reference that does not (mixed).
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/layout.md — § 22(6).
func ReturnedArenaReference(function Function) (dynamic, mixed bool) {
	if function.ReturnType.Kind != ResultType || len(function.ReturnType.TypeArgs) != 2 || !typeCarriesReferenceOrigin(function.ReturnType.TypeArgs[0]) {
		return false, false
	}
	return len(function.ReturnOrigin.Arena) != 0, len(function.ReturnOrigin.Arena) != 0 && function.ReturnOrigin.ArenaMixed
}

// recordCallReferenceFacts publishes the caller-side facts of a reference
// returned by a call, itself or as the success value of a Result, instantiated from the callee's
// returned-origin summary over the actual arguments (package15.md § 62).
func (a *Analyzer) recordCallReferenceFacts(call *ast.CallExpression, function Function, origin localReferenceOrigin) {
	returned := function.ReturnType
	success := returned.Kind == ResultType && len(returned.TypeArgs) == 2 && returned.TypeArgs[0].Kind == ReferenceType
	if success {
		returned = returned.TypeArgs[0]
	}
	// A returned StringView is a shared borrow of its origin (MD-126).
	if a.summaryPass || returned.Kind != ReferenceType && returned.Kind != StringViewType || origin.Unknown {
		return
	}
	if success && (len(origin.Arena) != 0 || origin.ArenaMixed) {
		return // recordCallOkReference states the facts of an Arena's reference
	}
	place, ok := placeFromReferenceOrigin(origin, "")
	if !ok {
		return
	}
	if success {
		a.resolvedCallOkReferences[call] = a.referenceFactsForPlace(place, returned.ReferenceMutable, call.Token)
		return
	}
	if a.resolvedCallReferences == nil {
		a.resolvedCallReferences = map[*ast.CallExpression]ReferenceFacts{}
	}
	a.resolvedCallReferences[call] = a.referenceFactsForPlace(place, returned.ReferenceMutable, call.Token)
}

// ResolvedCallReferenceOf returns the caller-side facts of the direct
// reference a call returns, instantiated from the callee's returned-origin
// summary; false when the call returns no reference or its origin is unknown.
func (a *Analyzer) ResolvedCallReferenceOf(call *ast.CallExpression) (ReferenceFacts, bool) {
	facts, ok := a.resolvedCallReferences[call]
	return facts, ok
}

// ReturnReferenceOriginsOfCallable renders the returned-reference origin
// summary of one analyzed callable with source parameter names, for tooling
// (references.md returned-reference summaries; lsp.md "Hover"). It returns
// false when the callable returns no reference; Unknown origins are reported
// as such rather than guessed.
func (a *Analyzer) ReturnReferenceOriginsOfCallable(id CallableID) ([]string, bool, bool) {
	if a == nil || id == "" {
		return nil, false, false
	}
	for _, functions := range a.functions {
		for _, function := range functions {
			if callableID(function) != id {
				continue
			}
			summary, ok := a.ReturnReferenceSummaryOf(function)
			if !ok {
				return nil, false, false
			}
			origins := []string{}
			for _, origin := range summary.Origins {
				root := ""
				switch origin.Kind {
				case ReturnOriginParameter:
					if origin.Parameter >= 0 && origin.Parameter < len(function.Parameters) {
						root = function.Parameters[origin.Parameter].Name
					}
					if origin.Pack {
						root += "[…]"
					}
				case ReturnOriginReceiver:
					root = "self"
				case ReturnOriginStatic:
					root = origin.Static
				}
				if root == "" {
					continue
				}
				origins = append(origins, Place{Root: root, Projections: origin.Projections}.String())
			}
			return origins, summary.Unknown, true
		}
	}
	return nil, false, false
}
