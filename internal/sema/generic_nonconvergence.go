package sema

import (
	"sort"

	"sec/internal/diagnostics"
)

// specializationParameter is one generic parameter of one template.
type specializationParameter struct {
	template sourceTokenKey
	name     string
}

// rejectNonConvergingSpecializations finds demanded templates whose calls
// return to one of their own parameters with a larger argument, through any
// number of other templates. An argument that names a parameter carries its
// value to the callee, and one that properly contains it makes a larger value;
// a cycle with a larger step therefore demands a new canonical key on every
// round. Unchanged and permuted arguments give no such step, so finite cycles
// stay valid, and a template nobody demands specializes nothing. The rejected
// call is forgotten, so no later pass follows the chain.
// Rules: rules/compiler/monomorphization.md — §§ 18.2–18.7.
func (a *Analyzer) rejectNonConvergingSpecializations() {
	calls := make([]genericInstantiation, 0, len(a.genericInstantiations))
	for _, instantiation := range a.genericInstantiations {
		calls = append(calls, instantiation)
	}
	calls = sortedInstantiations(calls)
	demanded := map[sourceTokenKey]bool{}
	for changed := true; changed; {
		changed = false
		for _, call := range calls {
			if !demanded[call.template] && (call.caller == (sourceTokenKey{}) && !call.forwarded || demanded[call.caller]) {
				demanded[call.template], changed = true, true
			}
		}
	}
	edges := map[specializationParameter][]specializationParameter{}
	visit := func(call genericInstantiation, step func(from, to specializationParameter, argument Type)) {
		names := make([]string, 0, len(call.substitution))
		for name := range call.substitution {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			for _, source := range genericParameterNames(call.substitution[name]) {
				step(specializationParameter{call.caller, source}, specializationParameter{call.template, name}, call.substitution[name])
			}
		}
	}
	for _, call := range calls {
		if demanded[call.caller] {
			visit(call, func(from, to specializationParameter, _ Type) {
				edges[from] = append(edges[from], to)
			})
		}
	}
	for _, call := range calls {
		if !demanded[call.caller] {
			continue
		}
		reported := false
		visit(call, func(from, to specializationParameter, argument Type) {
			if reported || argument.Kind == GenericType || !specializationReaches(edges, to, from) {
				return
			}
			reported = true
			delete(a.genericInstantiations, sourceTokenLocation(call.call))
			a.addErrorAtTokenWithMetadata(call.call, diagnostics.NonConvergingSpecialization, nonConvergingSpecializationHelp,
				"recursion through %s specializes %s as %s, which contains %s; the specializations never converge",
				call.function.Name, to.name, typeDisplayName(argument), from.name)
		})
	}
}

// genericParameterNames lists the generic parameters a type names, sorted.
// Rules: rules/compiler/monomorphization.md — §§ 6.1, 18.6.
func genericParameterNames(typ Type) []string {
	found := map[string]bool{}
	var walk func(Type)
	walk = func(typ Type) {
		if typ.Kind == GenericType {
			found[typ.Name] = true
			return
		}
		if typ.Element != nil {
			walk(*typ.Element)
		}
		for _, argument := range typ.TypeArgs {
			walk(argument)
		}
		for _, parameter := range typ.FunctionParameterTypes {
			walk(parameter)
		}
		if typ.FunctionReturnType != nil {
			walk(*typ.FunctionReturnType)
		}
	}
	walk(typ)
	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// specializationReaches reports whether the arguments of one parameter flow,
// changed or not, into another.
// Rules: rules/compiler/monomorphization.md — § 18.5.
func specializationReaches[P comparable](edges map[P][]P, from, to P) bool {
	seen := map[P]bool{from: true}
	for pending := []P{from}; len(pending) != 0; {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if current == to {
			return true
		}
		for _, next := range edges[current] {
			if !seen[next] {
				seen[next] = true
				pending = append(pending, next)
			}
		}
	}
	return false
}
