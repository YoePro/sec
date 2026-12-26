package sema

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/ast"
)

// typePackDemand is one concrete specialization reached from a source call.
type typePackDemand struct {
	origin       *ast.CallExpression
	template     sourceTokenKey
	substitution map[string]Type
}

// exploreDemandedTypePacks proves the pack calls that only become concrete
// inside a demanded template, such as Forward(v) in a `[T]` body or in a loop
// over a pack: a wrong expansion is an error of the source call that demands
// it, not a failure of a later stage.
//
// Rules:
//   - rules/declarations/functions.md — § 38A(4)(6), (10)(2)
//   - rules/compiler/monomorphization.md — §§ 5.4, 6.1-6.4, 7.2
func (a *Analyzer) exploreDemandedTypePacks(walk *typePackWalk) {
	instantiations := make([]genericInstantiation, 0, len(a.genericInstantiations))
	for _, instantiation := range a.genericInstantiations {
		instantiations = append(instantiations, instantiation)
	}
	instantiations = sortedInstantiations(instantiations)
	origins := make(map[sourceTokenKey]*ast.CallExpression, len(a.resolvedCalls))
	for call := range a.resolvedCalls {
		origins[sourceTokenLocation(callCalleeDefinitionToken(call))] = call
	}
	inner := map[sourceTokenKey][]genericInstantiation{}
	var pending []typePackDemand
	for _, instantiation := range instantiations {
		origin := origins[sourceTokenLocation(instantiation.call)]
		if instantiation.caller != (sourceTokenKey{}) {
			inner[instantiation.caller] = append(inner[instantiation.caller], instantiation)
		} else if !instantiation.forwarded && origin != nil {
			pending = append(pending, typePackDemand{origin: origin, template: instantiation.template, substitution: instantiation.substitution})
		}
	}
	seen, proved := map[string]bool{}, map[*ast.CallExpression]map[string]bool{}
	for len(pending) > 0 && len(seen) <= maxTypePackForwardInstances {
		demand := pending[0]
		pending = pending[1:]
		key := demand.key()
		if seen[key] {
			continue
		}
		seen[key] = true
		for _, call := range inner[demand.template] {
			template, found := a.genericTemplateAt(call.template, call.function.Name)
			if !found {
				continue
			}
			for _, substitution := range composedPackSubstitutions(call.substitution, demand.substitution) {
				pending = append(pending, typePackDemand{origin: demand.origin, template: call.template, substitution: substitution})
				if template.GenericTypePack == "" {
					continue
				}
				if proved[demand.origin] == nil {
					proved[demand.origin] = map[string]bool{}
				}
				a.exploreTypePackInstance(walk, demand.origin, a.instantiateGenericFunction(template, substitution), proved[demand.origin])
			}
		}
		for _, forward := range walk.forwards[demand.template] {
			resolved, known, problem := a.typePackForwardInstance(forward, typePackIndexedSubstitution(forward.pack, demand.substitution))
			if known && problem == "" && len(resolved.Function.GenericSubstitution) != 0 {
				pending = append(pending, typePackDemand{origin: demand.origin, template: sourceTokenLocation(resolved.Function.Token), substitution: resolved.Function.GenericSubstitution})
			}
		}
	}
}

// key identifies the specialization, whichever call demands it.
// Rules: rules/compiler/monomorphization.md — § 9.1.
func (d typePackDemand) key() string {
	parts := []string{fmt.Sprintf("%s:%d:%d", d.template.File, d.template.Line, d.template.Column)}
	for _, name := range sortedParameterNames(d.substitution) {
		parts = append(parts, name+"="+canonicalTypeArgumentsKey([]Type{d.substitution[name]}))
	}
	return strings.Join(parts, ";")
}

// composedPackSubstitutions applies the substitution of a specialization to the
// arguments of a call in its template. An argument naming the element of a
// pack loop gives one result per position.
// Rules: rules/declarations/functions.md — § 38A(5)(3), (9)(1).
func composedPackSubstitutions(arguments, outer map[string]Type) []map[string]Type {
	environments := []map[string]Type{outer}
	expanded := map[string]bool{}
	for _, parameter := range sortedParameterNames(arguments) {
		for _, name := range genericParameterNames(arguments[parameter]) {
			if pack, _, element := strings.Cut(name, "["); !element || expanded[name] || outer[pack].Kind != GenericTypePackType {
				continue
			}
			expanded[name] = true
			var next []map[string]Type
			for _, environment := range environments {
				for _, concrete := range concreteGenericReceivers(name, outer) {
					bound := make(map[string]Type, len(environment)+1)
					for key, typ := range environment {
						bound[key] = typ
					}
					bound[name] = concrete
					next = append(next, bound)
				}
			}
			environments = next
		}
	}
	result := make([]map[string]Type, 0, len(environments))
	for _, environment := range environments {
		composed := make(map[string]Type, len(arguments))
		for name, typ := range arguments {
			composed[name] = substituteGenericType(typ, environment)
		}
		result = append(result, composed)
	}
	return result
}

// sortedParameterNames lists the parameters of a substitution in a fixed order.
// Rules: rules/compiler/monomorphization.md — § 20.5.
func sortedParameterNames(substitution map[string]Type) []string {
	names := make([]string, 0, len(substitution))
	for name := range substitution {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
