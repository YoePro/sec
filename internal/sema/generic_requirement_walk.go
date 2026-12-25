package sema

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/lexer"
)

// maximumRequirementSpecializations bounds the walk of one concrete call. Only
// a chain that S1198 already rejected could reach it.
const maximumRequirementSpecializations = 4096

// concreteGenericRequirement is one specialization that a concrete call
// demands, directly or through forwarding templates.
type concreteGenericRequirement struct {
	template     sourceTokenKey
	substitution map[string]Type
	call         lexer.Token
	trace        []InstantiationStep
}

// walkConcreteGenericRequirements visits concretely demanded template contracts,
// composing forwarding substitutions and visiting each specialization once per
// concrete call, so a cycle ends without making an uninstantiated template
// invalid. Calls are followed in source order, which also makes the trace to a
// specialization the same in every run.
// Rules: rules/compiler/monomorphization.md — §§6.1–6.4,7.2,20.4–20.5,21;
// rules/declarations/generics.md — template checking and specialization.
func (a *Analyzer) walkConcreteGenericRequirements(check func(concreteGenericRequirement)) {
	forwarded := map[sourceTokenKey][]genericInstantiation{}
	var concrete []genericInstantiation
	for _, instance := range a.genericInstantiations {
		if instance.forwarded {
			forwarded[instance.caller] = append(forwarded[instance.caller], instance)
		} else {
			concrete = append(concrete, instance)
		}
	}
	sort.Slice(concrete, func(i, j int) bool { return tokenBefore(concrete[i].call, concrete[j].call) })
	for key := range forwarded {
		sort.Slice(forwarded[key], func(i, j int) bool { return tokenBefore(forwarded[key][i].call, forwarded[key][j].call) })
	}
	for _, instance := range concrete {
		visited := map[string]bool{}
		var visit func(genericInstantiation, map[string]Type, []InstantiationStep)
		visit = func(current genericInstantiation, substitution map[string]Type, trace []InstantiationStep) {
			key := genericSpecializationKey(current.template, substitution)
			if visited[key] || len(visited) >= maximumRequirementSpecializations {
				return
			}
			visited[key] = true
			trace = append(trace[:len(trace):len(trace)], InstantiationStep{Specialization: a.specializationName(current.function, substitution), Source: current.call})
			check(concreteGenericRequirement{template: current.template, substitution: substitution, call: instance.call, trace: trace})
			for _, inner := range forwarded[current.template] {
				composed := map[string]Type{}
				for name, typ := range inner.substitution {
					composed[name] = substituteGenericType(typ, substitution)
				}
				visit(inner, composed, trace)
			}
		}
		visit(instance, instance.substitution, nil)
	}
}

// genericSpecializationKey separates the specializations of one template.
// Rules: rules/compiler/monomorphization.md — § 4.1.
func genericSpecializationKey(template sourceTokenKey, substitution map[string]Type) string {
	names := make([]string, 0, len(substitution))
	for name := range substitution {
		names = append(names, name)
	}
	sort.Strings(names)
	key := fmt.Sprintf("%v", template)
	for _, name := range names {
		key += "|" + name + "=" + canonicalTypeIdentity(substitution[name])
	}
	return key
}

// specializationName is the source-level name of a specialization: `Outer[Packet]`,
// or `Box[int].Map[string]` for a method of a generic type.
// Rules: rules/compiler/monomorphization.md — §§ 6.4, 20.1.
func (a *Analyzer) specializationName(function Function, substitution map[string]Type) string {
	arguments := func(names []string) string {
		var shown []string
		for _, name := range names {
			if typ, known := substitution[name]; known {
				shown = append(shown, typeDisplayName(typ))
			}
		}
		if len(shown) == 0 {
			return ""
		}
		return "[" + strings.Join(shown, ", ") + "]"
	}
	template, known := a.genericCallableTemplate(function)
	if !known {
		return function.Name
	}
	own := arguments(template.GenericParameters)
	owner := template.ImplTarget
	if owner == "" {
		return template.Name + own
	}
	member := strings.TrimPrefix(template.Name, owner+".")
	return owner + arguments(a.types[owner].GenericParameters) + "." + member + own
}

// SpecializationName is the source-level name of a specialization of function.
// Rules: rules/compiler/monomorphization.md — § 20.1.
func (a *Analyzer) SpecializationName(function Function, substitution map[string]Type) string {
	return a.specializationName(function, substitution)
}

// attachInstantiationTrace adds the demanding chain to the newest diagnostic.
// before is the number of diagnostics from before it was reported, because a
// repeated diagnostic is not added again.
// Rules: rules/compiler/monomorphization.md — §§ 20.3–20.5.
func (a *Analyzer) attachInstantiationTrace(before int, trace []InstantiationStep) {
	if len(a.errors) > before {
		a.errors[len(a.errors)-1].Instantiations = append([]InstantiationStep(nil), trace...)
	}
}
