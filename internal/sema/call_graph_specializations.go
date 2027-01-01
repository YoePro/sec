package sema

import (
	"strconv"
	"strings"

	"sec/internal/lexer"
)

// genericConstraintCall is a method call inside a generic template whose
// receiver is a template parameter, resolved only through its constraint.
// The template uses its declared guarantees; every concrete specialization
// may refine inferred facts through a static edge to the concrete method.
type genericConstraintCall struct {
	parameter  string
	method     string
	arguments  int
	token      lexer.Token
	execution  CallExecutionRelation
	contract   *OpenCallableContract
	guarantees []DeclaredEffectGuarantee
	// fallback marks a universal ToString() call (MD-122), which a concrete
	// type without its own ToString answers with the compiler-known member.
	fallback bool
	// accessor is "get" or "set" when the call is a property access.
	accessor string
	context  AllocationContext
}

// recordGenericToString retains a template's ToString() call on a generic
// value, so each specialization gets the effects of what it selects.
// Rules: rules/compiler/compiler_known_members.md — § 15(3);
// rules/compiler/monomorphization.md — §§ 5.4, 12.5.
func (a *Analyzer) recordGenericToString(receiver Type, token lexer.Token) {
	receiver = dereferenceType(receiver)
	if a.summaryPass || receiver.Kind != GenericType || !validDefinitionToken(a.currentFunctionMetadata.Token) {
		return
	}
	key := sourceTokenLocation(a.currentFunctionMetadata.Token)
	for _, existing := range a.genericConstraintCalls[key] {
		if sameSourceToken(existing.token, token) {
			return
		}
	}
	a.noteStaticWriteCall("ToString", token)
	a.noteUnknownStaticWrites(a.currentCallable, token, constraintCallReason)
	a.genericConstraintCalls[key] = append(a.genericConstraintCalls[key], genericConstraintCall{
		parameter: receiver.Name, method: "ToString", token: token, execution: CallExecutionSynchronous,
		fallback: true, context: a.activeAllocationContext(),
	})
}

// SelectedToString is the ToString() a concrete type answers a generic call
// with: its own exact method, or the compiler-known member ID.
type SelectedToString struct {
	Method     *Function
	CompilerID string
}

// SelectToString resolves the universal ToString() of a generic value for
// one concrete type. false means the type is not concrete.
// Rules: rules/compiler/compiler_known_members.md — §§ 11(5), 15(3), 58.
func (a *Analyzer) SelectToString(concrete Type) (SelectedToString, bool) {
	concrete = dereferenceType(concrete)
	if a == nil || concrete.Kind == GenericType || concrete.Kind == InterfaceType || !compilerKnownToStringReceiver(concrete) {
		return SelectedToString{}, false
	}
	if method, replaced := a.exactUserToStringReplacement(concrete); replaced {
		method = a.instantiateGenericImplMethod(method, methodReceiverInfo{Type: concrete})
		return SelectedToString{Method: &method}, true
	}
	return SelectedToString{CompilerID: compilerKnownToStringID(concrete)}, true
}

// concreteGenericReceivers lists the types a template receiver has in one
// specialization: its argument, or for an element of a heterogeneous pack
// every position the call can select.
// Rules: rules/declarations/functions.md — § 38A(4)-(5).
func concreteGenericReceivers(parameter string, substitution map[string]Type) []Type {
	pack, binding, element := strings.Cut(strings.TrimSuffix(parameter, "]"), "[")
	if types, known := substitution[pack]; element && known && types.Kind == GenericTypePackType {
		if position, err := strconv.Atoi(binding); err == nil {
			if position < 0 || position >= len(types.TypeArgs) {
				return nil
			}
			return types.TypeArgs[position : position+1]
		}
		return types.TypeArgs
	}
	return []Type{substituteGenericType(Type{Name: parameter, Kind: GenericType}, substitution)}
}

// recordGenericConstraintCall retains a constraint-resolved call of the
// generic template currently being analyzed, preserving its execution domain
// and its declared effect guarantees independently of a later specialization.
// Rules: rules/analysis/call_graph.md — "Spawn effect transfer";
// rules/errors/panic.md §§6–9,21; rules/compiler/monomorphization.md §§5.4,12.5.
func (a *Analyzer) recordGenericConstraintCall(receiver Type, method Function, token lexer.Token, execution CallExecutionRelation) {
	receiver = dereferenceType(receiver)
	if a.summaryPass || receiver.Kind != GenericType || !validDefinitionToken(a.currentFunctionMetadata.Token) {
		return
	}
	key := sourceTokenLocation(a.currentFunctionMetadata.Token)
	for _, existing := range a.genericConstraintCalls[key] {
		if sameSourceToken(existing.token, token) {
			return
		}
	}
	a.noteStaticWriteCall(method.Name, token)
	a.noteUnknownStaticWrites(a.currentCallable, token, constraintCallReason)
	a.genericConstraintCalls[key] = append(a.genericConstraintCalls[key], genericConstraintCall{
		parameter: receiver.Name, method: method.Name, arguments: len(method.Parameters), token: token, execution: execution,
		contract:   functionTypeGraphContract(functionTypeFromFunction(method)),
		guarantees: append([]DeclaredEffectGuarantee(nil), method.EffectGuarantees...),
	})
}

// linkGenericSpecializations gives every concrete specialization reached
// from a concrete call an executable call-graph node: the template's own
// effects and call sites, constraint calls replaced by static edges to the
// concrete methods, and forwarded generic calls replaced by edges to their
// concrete inner specializations. Effect, allocation and blocking
// guarantees therefore see what a specialization really executes. Symbolic
// instances receive finite summaries for template proof without creating new
// concrete specialization demands.
//
// Rules:
//   - rules/compiler/monomorphization.md — §§5.4,6.1–6.4,12.4–12.5 specialization nodes
//   - rules/analysis/call_graph.md — "Callable node", generic specializations
//   - rules/memory/allocation.md — § 24 allocation effects
func (a *Analyzer) linkGenericSpecializations() {
	graph := a.callGraph
	if graph == nil {
		return
	}
	linked := map[CallableID]bool{}
	forwards, forwarded := a.typePackForwardsByTemplate(), 0
	var link func(specialization Function, template sourceTokenKey, substitution map[string]Type, expand bool)
	link = func(specialization Function, template sourceTokenKey, substitution map[string]Type, expand bool) {
		templateFunction, ok := a.genericTemplateAt(template, specialization.Name)
		if !ok {
			return
		}
		specID := graph.addCallable(specialization)
		templateID := callableID(templateFunction)
		if specID == templateID || linked[specID] {
			return
		}
		linked[specID] = true
		// cancellation.md §24A(9): a constraint invocation keeps its
		// declared contract after selecting a weaker concrete method.
		// Direct task/thread/cancel operations stay in this execution too.
		if sites := a.executionRequirements[templateID]; len(sites) != 0 {
			a.executionRequirements[specID] = append([]executionRequirementSite(nil), sites...)
		}
		if sites := a.executionRequirementInvocations[templateID]; len(sites) != 0 {
			a.executionRequirementInvocations[specID] = append([]executionRequirementInvocation(nil), sites...)
		}
		constraintTokens := map[sourceTokenKey]bool{}
		for _, call := range a.genericConstraintCalls[template] {
			constraintTokens[sourceTokenLocation(call.token)] = true
		}
		cleanupTokens := a.linkSpecializedCleanupEffects(templateID, specID, substitution)
		for _, effect := range graph.effects[templateID] {
			if !constraintTokens[sourceTokenLocation(effect.Source)] && !cleanupTokens[sourceTokenLocation(effect.Source)] {
				graph.addEffect(specID, effect)
			}
		}
		for _, effect := range graph.arenaEffects[templateID] {
			if !constraintTokens[sourceTokenLocation(effect.Source)] && !cleanupTokens[sourceTokenLocation(effect.Source)] {
				graph.addArenaEffect(specID, effect)
			}
		}
		for _, effect := range graph.blockEffects[templateID] {
			if !constraintTokens[sourceTokenLocation(effect.Source)] && !cleanupTokens[sourceTokenLocation(effect.Source)] {
				graph.addBlockEffect(specID, effect)
			}
		}
		for _, site := range graph.asmStack[templateID] {
			graph.addAsmStack(specID, site)
		}
		// A forwarded pack selects its concrete callee per specialization.
		// Growing recursive forwards are reported by typePackInstances.
		selected := map[sourceTokenKey]Function{}
		for _, forward := range forwards[template] {
			if !expand || forwarded >= maxTypePackForwardInstances {
				break
			}
			resolved, known, problem := a.typePackForwardInstance(forward, typePackIndexedSubstitution(forward.pack, substitution))
			if known && problem == "" {
				selected[sourceTokenLocation(callCalleeDefinitionToken(forward.call))] = resolved.Function
			}
		}
		for _, site := range append([]CallSite(nil), graph.sites...) {
			if callee, forward := selected[sourceTokenLocation(site.Source)]; forward && site.Caller == templateID {
				graph.addCall(specID, callee, site.Source, site.Dispatch, site.Execution)
				if len(callee.GenericSubstitution) != 0 {
					forwarded++
					link(callee, sourceTokenLocation(callee.Token), callee.GenericSubstitution, true)
				}
				continue
			}
			if site.Caller != templateID || constraintTokens[sourceTokenLocation(site.Source)] || (site.Dispatch == CallDispatchGenerated && cleanupTokens[sourceTokenLocation(site.Source)]) {
				continue
			}
			if inner, nested := a.genericInstantiations[sourceTokenLocation(site.Source)]; nested && inner.caller == template {
				// Template proof retains the already finite symbolic call graph.
				// Only concretely demanded bodies compose more specializations;
				// otherwise growing recursive substitutions could expand forever.
				// Rules: monomorphization.md §§5.4,6.1–6.4,12.5.
				if !expand {
					graph.addSpecializedSite(specID, site)
					continue
				}
				composed := make(map[string]Type, len(inner.substitution))
				for name, typ := range inner.substitution {
					composed[name] = substituteGenericType(typ, substitution)
				}
				innerTemplate, found := a.genericTemplateAt(inner.template, inner.function.Name)
				if !found {
					continue
				}
				innerSpecialization := a.instantiateGenericFunction(innerTemplate, composed)
				graph.addCall(specID, innerSpecialization, site.Source, site.Dispatch, site.Execution)
				link(innerSpecialization, inner.template, composed, true)
				continue
			}
			graph.addSpecializedSite(specID, site)
		}
		for _, call := range a.genericConstraintCalls[template] {
			if call.fallback {
				for _, concrete := range concreteGenericReceivers(call.parameter, substitution) {
					selected, known := a.SelectToString(concrete)
					switch {
					case !known:
						a.recordInterfaceInvocationEffects(specID, nil, call.token)
					case selected.Method != nil:
						graph.addCall(specID, *selected.Method, call.token, CallDispatchStaticMethod, call.execution)
						if expand && len(selected.Method.GenericSubstitution) != 0 {
							link(*selected.Method, sourceTokenLocation(selected.Method.Token), selected.Method.GenericSubstitution, true)
						}
					case toStringMaterializes(selected.CompilerID, concrete):
						a.reportStringMaterialization(
							stringMaterializationSite{callable: specID, reachable: true, token: call.token},
							StringConcatPlan{Runtime: true, Allocation: StringMaterializationAllocation{Context: call.context, FailureType: a.types["StringError"]}}, true)
					}
				}
				continue
			}
			concrete := dereferenceType(substituteGenericType(Type{Name: call.parameter, Kind: GenericType}, substitution))
			if concrete.Kind == GenericType || concrete.Name == "" {
				a.recordOpenGenericConstraintInvocation(specID, call)
				continue
			}
			if call.accessor != "" {
				if !a.linkConstraintAccessor(specID, concrete, call) {
					a.recordOpenGenericConstraintInvocation(specID, call)
				}
				continue
			}
			if method, found := a.concreteConstraintMethod(concrete, call); found {
				graph.addCall(specID, method, call.token, CallDispatchStaticMethod, call.execution)
			} else {
				// Preserve an unresolved child boundary as unknown rather than
				// losing it or attributing its effects to the spawner's stack.
				a.recordOpenGenericConstraintInvocation(specID, call)
			}
		}
	}
	instantiations := make([]genericInstantiation, 0, len(a.genericInstantiations))
	for _, instantiation := range a.genericInstantiations {
		instantiations = append(instantiations, instantiation)
	}
	instantiations = sortedInstantiations(instantiations)
	for _, instantiation := range instantiations {
		if !instantiation.forwarded && instantiation.caller == (sourceTokenKey{}) {
			link(instantiation.function, instantiation.template, instantiation.substitution, true)
		}
	}
	// Uninstantiated forwarding templates still have explicit guarantees to
	// prove. Fill their symbolic nodes without creating new concrete demands.
	// Rules: rules/compiler/monomorphization.md — §§5.4,6.1–6.4,12.5.
	for _, instantiation := range instantiations {
		link(instantiation.function, instantiation.template, instantiation.substitution, false)
	}
}

// recordOpenGenericConstraintInvocation retains the validated abstract contract
// when a symbolic or unresolved specialization has no unique concrete body.
// Undeclared effects remain unknown; child effects stay outside the spawner.
// Rules: rules/compiler/monomorphization.md — §§5.4,12.5;
// rules/declarations/interfaces.md — §7 Amendment MD-053;
// rules/errors/panic.md — §§6–9,21.
func (a *Analyzer) recordOpenGenericConstraintInvocation(caller CallableID, call genericConstraintCall) {
	if call.contract != nil {
		contract := cloneOpenCallableContract(call.contract)
		a.callGraph.addTargetSetCall(caller, CallableTargetSet{HasOpenContract: true, OpenContract: contract.ID, Contract: contract}, call.token, CallDispatchInterface, call.execution)
	}
	if sameStackExecution(call.execution) {
		a.recordInterfaceInvocationEffects(caller, call.guarantees, call.token)
	}
}

// genericTemplateAt finds a callable template, including an ordinary method
// whose generic environment belongs entirely to its owner.
// Rules: rules/compiler/monomorphization.md — §§6.4,9.3,12.4–12.5.
func (a *Analyzer) genericTemplateAt(key sourceTokenKey, name string) (Function, bool) {
	for _, function := range a.functions[name] {
		if sourceTokenLocation(function.Token) == key {
			return a.genericCallableTemplate(function)
		}
	}
	return Function{}, false
}

// concreteConstraintMethod resolves the unique concrete implementation of a
// constraint method on a substituted receiver type.
func (a *Analyzer) concreteConstraintMethod(receiver Type, call genericConstraintCall) (Function, bool) {
	var found []Function
	for _, method := range a.functions[receiver.Name+"."+call.method] {
		if len(method.Parameters) == call.arguments && len(method.GenericParameters) == 0 {
			found = append(found, method)
		}
	}
	if len(found) != 1 {
		return Function{}, false
	}
	return found[0], true
}

func sortedInstantiations(instantiations []genericInstantiation) []genericInstantiation {
	for i := 1; i < len(instantiations); i++ {
		for j := i; j > 0 && tokenBefore(instantiations[j].call, instantiations[j-1].call); j-- {
			instantiations[j], instantiations[j-1] = instantiations[j-1], instantiations[j]
		}
	}
	return instantiations
}

// addSpecializedSite copies one template call site to a specialization node.
func (g *CallGraph) addSpecializedSite(caller CallableID, site CallSite) {
	id := g.semanticCallSiteID(caller, site.Source, site.Dispatch, site.Execution)
	if g.siteIDs[id] {
		return
	}
	g.siteIDs[id] = true
	g.invalidateAllocationFixedPoint()
	copied := site
	copied.ID = id
	copied.Caller = caller
	copied.Targets = append([]CallableID(nil), site.Targets...)
	copied.TargetSet = cloneCallableTargetSet(site.TargetSet)
	g.sites = append(g.sites, copied)
}
