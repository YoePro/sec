package sema

import (
	"sec/internal/lexer"
	"sort"
)

// walkConcreteGenericRequirements visits concretely demanded template contracts,
// composing forwarding substitutions and stopping recursive cycles without making
// an uninstantiated template invalid. Diagnostic roots are in source order.
// Rules: rules/compiler/monomorphization.md — §§6.1–6.4,7.2;
// rules/declarations/generics.md — template checking and specialization.
func (a *Analyzer) walkConcreteGenericRequirements(check func(sourceTokenKey, map[string]Type, lexer.Token)) {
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
	var visit func(sourceTokenKey, map[string]Type, lexer.Token, map[sourceTokenKey]bool)
	visit = func(template sourceTokenKey, substitution map[string]Type, call lexer.Token, active map[sourceTokenKey]bool) {
		if active[template] {
			return
		}
		active[template] = true
		defer delete(active, template)
		check(template, substitution, call)
		for _, inner := range forwarded[template] {
			composed := map[string]Type{}
			for name, typ := range inner.substitution {
				composed[name] = substituteGenericType(typ, substitution)
			}
			visit(inner.template, composed, call, active)
		}
	}
	for _, instance := range concrete {
		visit(instance.template, instance.substitution, instance.call, map[sourceTokenKey]bool{})
	}
}
