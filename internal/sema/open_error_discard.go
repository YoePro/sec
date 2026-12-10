package sema

import (
	"sort"
	"strings"
)

// openErrorObligations returns the error-marked types of the analyzed
// program that are not discardable. The open error root may carry any of
// them after widening, so an error value is discardable only when this list
// is empty. The list is computed once per analysis, after declarations.
//
// Rules:
//   - rules/control-flow/discard.md — "Recursive discardability": Result is discardable when every possible active payload is
//   - rules/errors/errorhandling.md — §2.1 "Error assignability", §17 "Err(_) and explicit error acknowledgement"
func (a *Analyzer) openErrorObligations() []Type {
	if a.openErrorObligationsReady {
		return a.openErrorObligationList
	}
	names := make([]string, 0, len(a.types))
	for name, typ := range a.types {
		// A template's E ranges over the same declared open-error universe;
		// it is not itself a new concrete lifecycle obligation. Check the
		// template's fixed shape with that root instead. Unconditional owned
		// handles still count, even before a specialization is used.
		// Rules: rules/declarations/generics.md — §15A; MD-120 §4(4).
		if len(typ.GenericParameters) != 0 {
			parameters := make(map[string]Type, len(typ.GenericParameters))
			if len(typ.TypeArgs) == 0 {
				typ.TypeArgs = make([]Type, len(typ.GenericParameters))
				for index, parameter := range typ.GenericParameters {
					typ.TypeArgs[index] = Type{Name: parameter, Kind: GenericType}
				}
			}
			for _, parameter := range typ.GenericParameters {
				parameters[parameter] = Type{Name: "error", Kind: ErrorRootType}
			}
			typ = substituteGenericType(typ, parameters)
		}
		if typ.ErrorAssignable && typ.Kind != ErrorRootType && typ.Kind != InvalidType && !isDiscardableType(typ) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	list := make([]Type, 0, len(names))
	for _, name := range names {
		list = append(list, a.types[name])
	}
	a.openErrorObligationList = list
	a.openErrorObligationsReady = true
	return list
}

// isDiscardable extends recursive discardability to the open error root using
// the program's declared error types as the compiler-owned set of possible
// concrete payloads.
func (a *Analyzer) isDiscardable(typ Type) bool {
	// `E: error` does not establish discardability (MD-120 § 4(4)): its
	// instantiation may carry a lifecycle obligation the template cannot see.
	if typ.Kind == GenericType && typ.ErrorAssignable {
		return false
	}
	if !isDiscardableType(typ) {
		return false
	}
	return !typeMentionsErrorRoot(typ, map[string]bool{}) || len(a.openErrorObligations()) == 0
}

// nonDiscardableSubject names the type a discard diagnostic reports; for the
// open error root it also names the declared error types it may carry.
func (a *Analyzer) nonDiscardableSubject(typ Type) string {
	if !isDiscardableType(typ) || !typeMentionsErrorRoot(typ, map[string]bool{}) {
		return typeDisplayName(typ)
	}
	names := []string{}
	for _, obligation := range a.openErrorObligations() {
		names = append(names, typeDisplayName(obligation))
	}
	return typeDisplayName(typ) + ", which may carry " + strings.Join(names, ", ") + ","
}

// typeMentionsErrorRoot finds possible owned open-error payloads; a thread
// observer's result identity cannot carry such a payload.
// Rules: rules/errors/errorhandling.md §2.1; rules/concurrency/threads.md §42(3).
func typeMentionsErrorRoot(typ Type, visiting map[string]bool) bool {
	typ = dereferenceType(typ)
	// Observer type arguments never retain a completion/error payload.
	// Rules: rules/concurrency/threads.md §§40(3),42(2–3).
	if isThreadObserverType(typ) {
		return false
	}
	if typ.Kind == ErrorRootType {
		return true
	}
	if key := typeObligationKey(typ); key != "" {
		if visiting[key] {
			return false
		}
		visiting[key] = true
		defer delete(visiting, key)
	}
	for _, argument := range typ.TypeArgs {
		if typeMentionsErrorRoot(argument, visiting) {
			return true
		}
	}
	if typ.Element != nil && typeMentionsErrorRoot(*typ.Element, visiting) {
		return true
	}
	for _, field := range typ.Fields {
		if typeMentionsErrorRoot(field.Type, visiting) {
			return true
		}
	}
	for _, variant := range typ.UnionVariants {
		if variant.Payload != nil && typeMentionsErrorRoot(*variant.Payload, visiting) {
			return true
		}
		for _, field := range variant.PayloadFields {
			if typeMentionsErrorRoot(field.Type, visiting) {
				return true
			}
		}
	}
	return false
}
