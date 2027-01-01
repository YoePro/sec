package sema

import (
	"reflect"
	"sort"

	"sec/internal/ast"
	"sec/internal/layout"
	"sec/internal/lexer"
)

// AllocationKnowledge is presentation of canonical synchronous allocation
// evidence, distinct from source validity, allocation context and panic.
// Rules: rules/memory/allocation.md — §§6,24,29(1)-(2).
type AllocationKnowledge string

const (
	AllocationFree        AllocationKnowledge = "allocation-free"
	AllocationMayAllocate AllocationKnowledge = "may-allocate"
	AllocationUnknown     AllocationKnowledge = "unknown"
)

// AllocationEvidence explains incomplete coverage or a canonical unknown site.
// Rules: rules/memory/allocation.md — §§24(6),28,29.
type AllocationEvidence struct {
	Source lexer.Token
	Reason string
}

const allocationInvalidSourceReason = "semantic analysis is incomplete or invalid; allocation freedom is not proven"

// AllocationCallableFact retains independent positive and unresolved evidence:
// a known allocating path wins the classification even if another path is
// unresolved. Free requires completed semantic analysis and coverage, not
// merely an empty list of recorded allocation sites.
// Rules: rules/memory/allocation.md — §§24(2),(4),(6),29(1)-(2).
type AllocationCallableFact struct {
	Callable                    CallableID
	Declaration                 lexer.Token
	Knowledge                   AllocationKnowledge
	HasUnknown                  bool
	AllocationPath, UnknownPath []CallableID
	UnknownEvidence             []AllocationEvidence
}

// AllocationFacts returns deterministic detached facts for every represented
// callable, consuming canonical graph effects/relations, resolved types and
// foreign contracts. No additional source diagnostics are produced.
// Rules: rules/memory/allocation.md — §§24,29; rules/analysis/call_graph.md — "One canonical graph, multiple analysis views".
func (a *Analyzer) AllocationFacts() []AllocationCallableFact {
	unknown := a.allocationCoverageUnknowns()
	result := []AllocationCallableFact{}
	for _, node := range a.callGraph.Nodes() {
		result = append(result, a.allocationCallableFact(node.ID, unknown))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Callable < result[j].Callable })
	return result
}

// AllocationFact returns unknown for a missing callable rather than treating
// absent semantic evidence as a proof of allocation freedom.
// Rules: rules/memory/allocation.md — §§6(4),24(6),29(2).
func (a *Analyzer) AllocationFact(id CallableID) AllocationCallableFact {
	return a.allocationCallableFact(id, a.allocationCoverageUnknowns())
}

// allocationCallableFact correlates independent positive and unknown shortest
// paths, retaining coverage uncertainty instead of strengthening the existing
// allocation model at a tooling boundary.
// Rules: rules/memory/allocation.md — §§24(2),(6),29(1)-(2).
func (a *Analyzer) allocationCallableFact(id CallableID, unknown map[CallableID][]AllocationEvidence) AllocationCallableFact {
	return a.callGraph.allocationCallableFact(id, unknown)
}

// allocationCallableFact derives allocation classification from canonical graph
// effects and explicit coverage uncertainty, shared by live and restored facts.
// Rules: rules/memory/allocation.md — §24(2),(4)-(6).
func (g *CallGraph) allocationCallableFact(id CallableID, unknown map[CallableID][]AllocationEvidence) AllocationCallableFact {
	fact := AllocationCallableFact{Callable: id, Knowledge: AllocationUnknown, HasUnknown: true}
	node, known := g.Node(id)
	if !known {
		fact.UnknownEvidence = []AllocationEvidence{{Reason: "no canonical callable body is available"}}
		return fact
	}
	fact.Declaration = node.Declaration
	summary := g.ArenaSummary(id)
	fact.AllocationPath = append([]CallableID(nil), summary.AllocationPath...)
	fact.UnknownPath = g.synchronousPathTo(id, func(candidate CallableID) bool { return len(unknown[candidate]) > 0 })
	fact.HasUnknown = len(fact.UnknownPath) > 0
	if fact.HasUnknown {
		fact.UnknownEvidence = append([]AllocationEvidence(nil), unknown[fact.UnknownPath[len(fact.UnknownPath)-1]]...)
	}
	switch {
	case summary.MayAllocate:
		fact.Knowledge = AllocationMayAllocate
	case fact.HasUnknown:
		fact.Knowledge = AllocationUnknown
	default:
		fact.Knowledge = AllocationFree
	}
	return fact
}

// allocationCoverageUnknowns supplies conservative canonical coverage guards.
// Bodyless foreign declarations need trusted @noAlloc; unfinished Sema,
// unmodeled storage-producing operations and nontrivial cleanup cannot acquire
// positive freedom solely because the represented graph has no allocation site.
// This does not classify those operations as allocating. ISR and noalloc-profile
// policies consume coverage conservatively; complete operation effect models
// remain owned by frontend allocation.
// Rules: rules/memory/allocation.md — §§3(1),6(4),13,18,19,24(6);
// rules/compiler/compiler_analysis.md — unknown versus proven facts.
func (a *Analyzer) allocationCoverageUnknowns() map[CallableID][]AllocationEvidence {
	return a.allocationCoverageUnknownsForProgram(a.iteratorLoweringProgram)
}

// allocationCoverageUnknownsForProgram computes the same coverage evidence for
// a completed body-analysis input before the final tooling snapshot is retained.
// Rules: rules/memory/allocation.md — §24(2),(6);
// rules/declarations/properties.md — §14 (accessor bodies and setter cleanup).
func (a *Analyzer) allocationCoverageUnknownsForProgram(program *ast.Program) map[CallableID][]AllocationEvidence {
	unknown := map[CallableID][]AllocationEvidence{}
	bodies := map[CallableID]*ast.BlockStatement{}
	parameters := map[CallableID][]*ast.Parameter{}
	functions := map[CallableID]Function{}
	for _, overloads := range a.functions {
		for _, fn := range overloads {
			functions[callableID(fn)] = fn
		}
	}
	// rules/declarations/properties.md §14 and
	// rules/analysis/effect_analysis.md §10: accessor bodies need the same
	// coverage and parameter-cleanup checks as ordinary callable bodies.
	for _, owner := range a.types {
		for _, property := range owner.Properties {
			for _, function := range []*Function{property.GetterCallable, property.SetterCallable} {
				if function != nil {
					functions[callableID(*function)] = *function
				}
			}
		}
	}
	if program != nil {
		walkASTValue(reflect.ValueOf(program), func(value any) {
			var token lexer.Token
			var body *ast.BlockStatement
			var params []*ast.Parameter
			switch value := value.(type) {
			case *ast.PropertyDeclaration:
				if value != nil {
					if value.Getter != nil {
						for _, node := range a.callGraph.NodesForDeclaration(value.Getter.Token) {
							bodies[node.ID] = value.Getter
						}
					}
					if value.Setter != nil && value.Setter.Body != nil {
						token = value.Setter.Body.Token
						body = value.Setter.Body
					}
				}
			case *ast.FunctionDeclaration:
				if value != nil && value.Name != nil {
					token = value.Name.Token
					body = value.Body
					params = value.Parameters
				}
			case *ast.LambdaExpression:
				if value != nil {
					token = value.Token
					body = value.Body
					params = value.Parameters
				}
			case *ast.DeferStatement:
				if value != nil {
					token = value.Token
					body = value.Body
				}
			}
			if body != nil {
				for _, node := range a.callGraph.NodesForDeclaration(token) {
					bodies[node.ID] = body
					parameters[node.ID] = params
				}
			}
		})
	}
	for _, node := range a.callGraph.Nodes() {
		add := func(source lexer.Token, reason string) {
			unknown[node.ID] = append(unknown[node.ID], AllocationEvidence{source, reason})
		}
		for _, site := range a.callGraph.arenaEffects[node.ID] {
			if site.UnknownAllocation {
				add(site.Source, "canonical allocation effect is unresolved: "+string(site.Kind))
			}
		}
		if len(a.errors) > 0 {
			add(node.Declaration, allocationInvalidSourceReason)
		}
		if node.Extern {
			if fn, known := functions[node.ID]; !known || !fn.TrustedNoAlloc {
				add(node.Declaration, "foreign body has no trusted allocation-free contract")
			}
			continue
		}
		body, known := bodies[node.ID]
		if !known {
			add(node.Declaration, "completed allocation coverage is unavailable for this callable body")
			continue
		}
		if fn, known := functions[node.ID]; known {
			if len(fn.GenericParameters) > 0 {
				add(node.Declaration, "generic instantiation has no complete allocation-effect coverage")
			}
			for _, parameter := range fn.Parameters {
				if !allocationCleanupCovered(parameter.Type) {
					add(node.Declaration, "nontrivial parameter cleanup has no complete allocation-effect coverage")
				}
			}
		}
		for _, parameter := range parameters[node.ID] {
			if binding, known := a.ResolvedBindingOf(parameter.Name); !known || !allocationCleanupCovered(binding.Type) {
				add(parameter.Token, "parameter cleanup has no complete allocation-effect coverage")
			}
		}
		walkASTValue(reflect.ValueOf(body), func(value any) {
			if expression, ok := value.(ast.Expression); ok {
				if typ, known := a.expressionTypes[expression]; known && !allocationCleanupCovered(typ) {
					add(expressionToken(expression), "nontrivial value cleanup has no complete allocation-effect coverage")
				}
			}
			switch value := value.(type) {
			case *ast.LetStatement:
				if binding, known := a.ResolvedBindingOf(value.Name); !known || !allocationCleanupCovered(binding.Type) {
					add(value.Token, "local cleanup has no complete allocation-effect coverage")
				}
			case *ast.SpawnExpression:
				add(value.Token, "spawn control storage has no complete allocation-effect coverage")
			case *ast.RuntimeCallExpression:
				add(value.Token, "runtime call has no complete allocation-effect coverage")
			case *ast.AsmStatement:
				// What a resolved asm may allocate is an effect of the graph
				// already (inline_assembly.md §§ 157(7), 158.5).
				if _, resolved := a.ResolvedInlineAsmOf(value); !resolved {
					add(value.Token, "assembly has no complete allocation-effect coverage")
				}
			case *ast.NewExpression:
				add(value.Token, "construction has no complete allocation-effect coverage")
			case *ast.AwaitExpression:
				add(value.Token, "await runtime storage has no complete allocation-effect coverage")
			case *ast.LambdaExpression:
				if len(value.Captures) == 0 {
					return // no environment exists (lambda-functions.md § 25)
				}
				add(value.Token, "closure environment storage has no complete allocation-effect coverage")
			case *ast.CallExpression:
				if a.namedConversionAllocationCovered(value) {
					return
				}
				if _, known := a.ResolvedCallTarget(value); known {
					return
				}
				if a.functionValueCallCovered(value) {
					return
				}
				if member, ok := value.Callee.(*ast.MemberExpression); ok && member.Property != nil {
					contract, known := a.CompilerKnownMemberAt(member.Property.Token.File, member.Property.Token.Line, member.Property.Token.Column)
					if known && contract.AllocationBehavior == AllocationFree {
						return
					}
				}
				// Known allocation operations already have canonical direct
				// effects. Other compiler-known calls cannot prove freedom
				// without an allocation-effect contract.
				for _, site := range a.callGraph.arenaEffects[node.ID] {
					if sourceTokenLocation(site.Source) == sourceTokenLocation(callCalleeDefinitionToken(value)) {
						return
					}
				}
				add(expressionToken(value), "call has no complete resolved allocation-effect contract")
			case *ast.CollectionLiteral:
				typ, known := a.expressionTypes[value]
				if !known || typ.Kind != ArrayType || arrayShapeOf(typ) != ArrayShapeFixed {
					add(value.Token, "owning collection storage has no complete allocation-effect coverage")
				}
			}
		})
	}
	for id, evidence := range unknown {
		sort.Slice(evidence, func(i, j int) bool {
			left, right := evidence[i], evidence[j]
			if left.Source.File != right.Source.File {
				return left.Source.File < right.Source.File
			}
			if left.Source.Line != right.Source.Line {
				return left.Source.Line < right.Source.Line
			}
			if left.Source.Column != right.Source.Column {
				return left.Source.Column < right.Source.Column
			}
			return left.Reason < right.Reason
		})
		unique := evidence[:0]
		for _, item := range evidence {
			if len(unique) == 0 || item != unique[len(unique)-1] {
				unique = append(unique, item)
			}
		}
		unknown[id] = unique
	}
	return unknown
}

// functionValueCallCovered reports a call through a function value whose
// allocation effect the graph states: every target it may reach is known and
// has its own edge, or the callable type states guarantees, and the call then
// recorded an effect for each one it lacks.
// Rules: rules/analysis/closure_analysis.md — § 20; rules/memory/allocation.md — §§ 6(4), 24(6);
// rules/foundations/attributes.md — § 68(8).
func (a *Analyzer) functionValueCallCovered(call *ast.CallExpression) bool {
	if typ, through := a.FunctionValueCallOf(call); !through {
		return false
	} else if len(typ.FunctionEffectGuarantees) != 0 {
		return true
	}
	targets, known := a.ResolvedCallableTargetsOf(call.Callee)
	return known && targets.IsClosed && !targets.HasOpenContract && len(targets.KnownTargets) != 0
}

// allocationCleanupCovered excludes unresolved templates from the otherwise
// canonical trivial-destruction proof. Raw pointers never destroy their pointee,
// including pointers whose resolved type retains generic declaration metadata.
// The builtin Arena terminates through compiler-known Release, which ends
// control of borrowed storage or reclaims owned backing without allocation.
// Other nontrivial cleanup coverage is still partial.
// Rules: rules/memory/allocation.md — §§6(4),13,24(6); rules/memory/destruction.md — §3.3;
// rules/memory/raw_pointers.md — §§2(9),4(6); rules/memory/arena.md — §§43–46;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§135–136.
func allocationCleanupCovered(typ Type) bool {
	if isBuiltinArenaType(typ) {
		return true
	}
	if typ.Kind == RawPtrType {
		return TriviallyDestructible(typ)
	}
	// An owning T[] is destroyed by destroying its elements, ending its
	// backing domain and reclaiming the backing by plan; ending and
	// reclaiming deallocate and never allocate, so its cleanup is
	// allocation-free exactly when its element's cleanup is. The empty
	// default therefore stays valid in a no-allocation profile.
	// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 18, 30–32, 54, 120;
	// rules/memory/allocation.md — § 24.
	if typ.Kind == ArrayType && arrayShapeOf(typ) == ArrayShapeDynamic && typ.Element != nil {
		return allocationCleanupCovered(*typ.Element)
	}
	return typ.Kind != GenericType && typ.Kind != InterfaceType && len(typ.GenericParameters) == 0 && TriviallyDestructible(typ)
}

// AllocationCapabilities returns the allocation of the plan's resolved profile.
// Source analysis without a plan assumes a hosted policy; a plan whose profile
// is unresolved does not.
// Rules: rules/memory/allocation.md — §§22,24(4),29(1);
// rules/platform/target_profiles.md — §§3,31,41A(10).
func (a *Analyzer) AllocationCapabilities() layout.AllocationCapabilities {
	if !a.allocationSelected {
		return layout.AssumedAllocation("hosted")
	}
	return a.allocation
}

// SetAllocationCapabilities supplies resolved allocation facts when the scalar
// representation is independent of the target, for example when several
// variants of different width allocate alike. It is called before analysis.
// Rules: rules/platform/target_profiles.md — §§2,23,31-32;
// rules/memory/allocation.md — §29(1).
func (a *Analyzer) SetAllocationCapabilities(facts layout.AllocationCapabilities) {
	a.recordConfiguration(func(b *Analyzer) { b.SetAllocationCapabilities(facts) })
	a.allocation, a.allocationSelected = facts, true
	if a.targetProfile == "" {
		a.targetProfile = facts.Profile
	}
}

// AssumeAllocationPolicy analyzes source as if the target had a provider for
// the policy. It is for analysis without a target plan.
// Rules: rules/platform/target_profiles.md — §§ 31, 41A(10).
func (a *Analyzer) AssumeAllocationPolicy(policy string) {
	a.SetAllocationCapabilities(layout.AssumedAllocation(policy))
}

// allocationPolicy is the selected policy, empty without a selection.
// Rules: rules/platform/target_profiles.md — § 31.
func (a *Analyzer) allocationPolicy() string { return a.allocation.Profile }

// AllocationFacts exposes detached canonical summaries carried by a compiler
// graph snapshot. A graph without coverage evidence cannot prove freedom.
// Rules: rules/memory/allocation.md — §24(2),(4)-(6).
func (g *CallGraph) AllocationFacts() []AllocationCallableFact {
	unknown := map[CallableID][]AllocationEvidence{}
	for _, node := range g.Nodes() {
		evidence, covered := g.allocationCoverage[node.ID]
		if !covered {
			evidence = []AllocationEvidence{{Source: node.Declaration, Reason: "allocation coverage is unavailable"}}
		}
		unknown[node.ID] = evidence
	}
	result := []AllocationCallableFact{}
	for _, node := range g.Nodes() {
		result = append(result, g.allocationCallableFact(node.ID, unknown))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Callable < result[j].Callable })
	return result
}

// CallGraph returns an immutable snapshot of the graph produced by the most
// recent analysis, with stable declaration/lexical identities and current
// navigation positions and allocation coverage. Concrete plan binding is explicit.
// Rules: rules/analysis/call_graph.md — "Callable node identity", "Call-site identity";
// rules/memory/allocation.md — §24(2),(4)-(6).
func (a *Analyzer) CallGraph() *CallGraph {
	graph := a.callGraph.clone()
	graph.syntaxOrigins = nil // Traversal lookup is not a retained semantic fact.
	unknown := a.allocationCoverageUnknowns()
	graph.allocationCoverage = map[CallableID][]AllocationEvidence{}
	for _, node := range graph.Nodes() {
		graph.allocationCoverage[node.ID] = append([]AllocationEvidence(nil), unknown[node.ID]...)
	}
	return graph
}
