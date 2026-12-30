package sema

import (
	"fmt"
	"strings"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// DeclaredEffectGuarantee is one verified effect guarantee written on an
// interface method requirement, with the attribute that declares it.
// Rules: rules/declarations/interfaces.md — § 2 Amendment MD-053.
type DeclaredEffectGuarantee struct {
	Guarantee Guarantee
	Token     lexer.Token
}

// interfaceEffectGuaranteeOrder is the canonical normalized order of a
// requirement's guarantee set; source order never changes the set.
var interfaceEffectGuaranteeOrder = []Guarantee{GuaranteeNoAlloc, GuaranteeNoPanic, GuaranteeNoBlock}

// declaredEffectGuarantees normalizes the @noAlloc, @noPanic and @noBlock
// attributes of an interface method requirement. The parser accepts only
// these three on a requirement and reports duplicates.
// Rules: rules/declarations/interfaces.md — § 2 Amendment MD-053;
// rules/foundations/attributes.md — § 68(7).
func declaredEffectGuarantees(attributes []*ast.Attribute) []DeclaredEffectGuarantee {
	var result []DeclaredEffectGuarantee
	for _, guarantee := range interfaceEffectGuaranteeOrder {
		for _, attribute := range attributes {
			if attribute != nil && attribute.Name != nil && Guarantee(attribute.Name.Value) == guarantee {
				result = append(result, DeclaredEffectGuarantee{Guarantee: guarantee, Token: attribute.Token})
				break
			}
		}
	}
	return result
}

// validateInterfaceEffectGuarantees checks G ⊆ P for every structurally
// valid conformance once the call-graph effect summaries are complete: each
// guarantee declared on a requirement must be proven for the implementing
// method with the same transitive obligations as an explicit attribute on its
// body. A possible effect, and an unknown effect fact, both fail the proof,
// whether or not anything calls the conformance. Failures update the
// compiler-owned conformance facts consumed by tooling.
//
// Rules:
//   - rules/declarations/interfaces.md — § 6 Amendment MD-053
//   - rules/foundations/attributes.md — §§ 55–68
//   - rules/analysis/effect_analysis.md — "Declared guarantees"
func (a *Analyzer) validateInterfaceEffectGuarantees() {
	for index := range a.interfaceConformanceFacts {
		fact := &a.interfaceConformanceFacts[index]
		if fact.State != diagnostics.ProofValid {
			continue
		}
		typ, exists := a.types[fact.TypeName]
		if !exists || typ.Module != fact.TypeModule {
			continue
		}
		for _, iface := range typ.Implements {
			if typeDisplayName(iface) != fact.Interface {
				continue
			}
			for _, required := range iface.InterfaceMethods {
				if len(required.EffectGuarantees) == 0 {
					continue
				}
				method, found := a.interfaceImplementingMethod(typ, iface, required)
				if !found {
					continue
				}
				for _, guarantee := range required.EffectGuarantees {
					failure, failed := a.interfaceEffectGuaranteeFailure(method, guarantee.Guarantee)
					if !failed {
						continue
					}
					diagnostic := a.reportInterfaceEffectGuaranteeFailure(typ, iface, required, method, guarantee, failure)
					fact.State = diagnostics.ProofInvalid
					fact.Failures = append(fact.Failures, InterfaceConformanceFailure{Member: required.Name, Diagnostic: diagnostic})
				}
			}
		}
	}
}

// interfaceImplementingMethod returns the concrete method that structurally
// conforms to a requirement.
// Rules: rules/declarations/interfaces.md — § 6.
func (a *Analyzer) interfaceImplementingMethod(typ Type, iface Type, required Function) (Function, bool) {
	for _, method := range a.functions[typ.Name+"."+required.Name] {
		if a.hasCompatibleInterfaceMethod(typ, iface, []Function{method}, required) && validDefinitionToken(method.Token) {
			return method, true
		}
	}
	return Function{}, false
}

// interfaceEffectFailure describes why one guarantee is not proven for an
// implementing method: the reachable path, the introducing site and whether
// the effect is possible or only unknown.
type interfaceEffectFailure struct {
	path    []CallableID
	site    lexer.Token
	kind    string
	help    string
	unknown bool
}

// interfaceEffectGuaranteeFailure proves one guarantee from the callable's
// complete transitive summary, exactly as validateFunctionNoAllocGuarantee,
// validateFunctionNoPanicGuarantee and validateFunctionNoBlockGuarantee prove
// an explicit attribute on that body. A callable without a summary is
// unproven, never proven.
// Rules: rules/declarations/interfaces.md — § 6 Amendment MD-053;
// rules/foundations/attributes.md — "@noAlloc verification", "@noPanic and proof", "@noBlock verification".
func (a *Analyzer) interfaceEffectGuaranteeFailure(method Function, guarantee Guarantee) (interfaceEffectFailure, bool) {
	return a.callableEffectGuaranteeFailure(callableID(method), guarantee)
}

// callableEffectGuaranteeFailure is the shared proof of one effect guarantee
// from a call-graph node's complete transitive summary; interface conformance
// and named function-type introduction (§68(8)) both consume it.
func (a *Analyzer) callableEffectGuaranteeFailure(id CallableID, guarantee Guarantee) (interfaceEffectFailure, bool) {
	if _, exists := a.callGraph.Node(id); !exists {
		return interfaceEffectFailure{kind: "unknown effect behavior", unknown: true,
			help: "The compiler has no effect facts for this implementation, so it cannot prove the guarantee."}, true
	}
	switch guarantee {
	case GuaranteeNoAlloc:
		summary := a.callGraph.ArenaSummary(id)
		path, unknown := summary.AllocationPath, false
		if !summary.MayAllocate {
			if !summary.AllocationUnknown {
				return interfaceEffectFailure{}, false
			}
			path, unknown = summary.UnknownAllocationPath, true
		}
		failure := interfaceEffectFailure{path: path, kind: "allocation", unknown: unknown}
		if unknown {
			failure.kind = "unknown allocation behavior"
		}
		if len(path) > 0 {
			if site, found := introducingAllocationSite(a.callGraph.ArenaSummary(path[len(path)-1]).DirectEffects, unknown); found {
				failure.site = site.Source
				failure.help = noAllocEffectHelp(site.Kind)
			}
		}
		return failure, true
	case GuaranteeNoPanic:
		summary := a.callGraph.EffectSummary(id)
		if !summary.MayPanic {
			return interfaceEffectFailure{}, false
		}
		failure := interfaceEffectFailure{path: summary.PanicPath, kind: "may-panic effect"}
		if len(summary.PanicPath) > 0 {
			introducing := summary.PanicPath[len(summary.PanicPath)-1]
			for _, cause := range summary.PanicCauses {
				if cause.Callable == introducing {
					failure.kind = string(cause.Effect.Kind) + " effect"
					failure.site = cause.Source
					failure.help = noPanicEffectHelp(cause.Effect.Kind)
					failure.unknown = cause.Effect.Kind == EffectMayPanicUnknownCallee || cause.Effect.Kind == EffectMayPanicForeign
					break
				}
			}
		}
		return failure, true
	case GuaranteeNoBlock:
		summary := a.callGraph.BlockSummary(id)
		if !summary.MayBlock {
			return interfaceEffectFailure{}, false
		}
		failure := interfaceEffectFailure{path: summary.BlockPath, kind: "blocking operation"}
		if len(summary.BlockPath) > 0 {
			for _, effect := range a.callGraph.BlockSummary(summary.BlockPath[len(summary.BlockPath)-1]).DirectEffects {
				if effect.Source.Line <= 0 {
					continue
				}
				failure.site = effect.Source
				failure.help = noBlockEffectHelp(effect.Kind)
				switch effect.Kind {
				case BlockEffectForeign:
					failure.kind, failure.unknown = "foreign call with unknown blocking behavior", true
				case BlockEffectUnknownCallee:
					failure.kind, failure.unknown = "call with unknown blocking behavior", true
				case BlockEffectAssembly:
					failure.kind, failure.unknown = "asm with unknown blocking behavior", true
				case BlockEffectOperation:
					failure.kind = "blocking operation " + effect.Operation
				}
				break
			}
		}
		return failure, true
	}
	return interfaceEffectFailure{}, false
}

// reportInterfaceEffectGuaranteeFailure emits the mandatory conformance
// error with the existing guarantee diagnostic class. It names the type,
// interface, member and unsatisfied guarantee, relates the requirement's
// attribute, and never suggests that repeating the attribute proves it.
// Rules: rules/declarations/interfaces.md — § 6 Amendment MD-053;
// rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md — § 6(3)–(4).
func (a *Analyzer) reportInterfaceEffectGuaranteeFailure(typ Type, iface Type, required Function, method Function, guarantee DeclaredEffectGuarantee, failure interfaceEffectFailure) Error {
	chain := make([]string, 0, len(failure.path))
	for _, step := range failure.path {
		if node, exists := a.callGraph.Node(step); exists {
			chain = append(chain, node.Name)
		}
	}
	message := fmt.Sprintf("type %s method %s does not satisfy @%s required by interface %s: reachable %s",
		typ.Name, required.Name, guarantee.Guarantee, iface.Name, failure.kind)
	if len(chain) > 0 {
		message += " via " + strings.Join(chain, " -> ")
	}
	if failure.site.Line > 0 && failure.site.Column > 0 {
		message += "; introduced at " + formatLocation(failure.site.File, failure.site.Line, failure.site.Column)
	}
	help := "Interface " + iface.Name + " promises @" + string(guarantee.Guarantee) + " for " + required.Name +
		"; every conforming implementation must satisfy it. Remove the effect from the implementation, or change the interface contract and its callers."
	if failure.unknown {
		help = "The compiler cannot prove @" + string(guarantee.Guarantee) + " for this implementation because an effect fact is unknown. " + help
	}
	if failure.help != "" {
		help += " " + failure.help
	}
	id := diagnostics.NoAllocViolation
	switch guarantee.Guarantee {
	case GuaranteeNoPanic:
		id = diagnostics.NoPanicViolation
	case GuaranteeNoBlock:
		id = diagnostics.NoBlockViolation
	}
	state := diagnostics.ProofInvalid
	if failure.unknown {
		state = diagnostics.ProofUnproven
	}
	before := len(a.errors)
	diagnostic := a.addInterfaceConformanceError(method.Token, guarantee.Token, id, help, "%s", message)
	diagnostic.ProofState = state
	if len(a.errors) > before {
		a.errors[len(a.errors)-1].ProofState = state
		a.errors[len(a.errors)-1].RelatedLabel = "interface guarantee"
	}
	return diagnostic
}
