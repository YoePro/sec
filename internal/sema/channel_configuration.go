package sema

import (
	"math/big"
	"sort"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// ResolvedChannelConfiguration is the canonical configuration of one
// Channel[T](options) construction: the established sender limit and the
// finite capability membership (enum member names in declaration order,
// each once; empty when Capabilities is omitted or empty). Capacity stays an
// ordinary runtime-capable value and is not part of this metadata.
//
// Rules:
//   - rules/concurrency/channels.md — §§6(3), 6(7) Amendment MD-137
//   - rules/compiler/compile_time_evaluation.md — §8(8)
type ResolvedChannelConfiguration struct {
	MaxSenders   *big.Int
	Capabilities []string
	Token        lexer.Token
}

type deferredChannelConfiguration struct {
	call                     *ast.CallExpression
	maxSenders, capabilities ast.Expression
	maxSendersKnown          bool
	module, file             string
}

// deferChannelConfiguration records the required semantic CTE fields of a
// channel construction for evaluation once every callable body is analyzed.
// Rules: rules/concurrency/channels.md — §6(3) Amendment MD-137.
func (a *Analyzer) deferChannelConfiguration(call *ast.CallExpression, maxSenders, capabilities ast.Expression, maxSendersKnown bool) {
	if a.summaryPass {
		return
	}
	a.deferredChannelConfigurations = append(a.deferredChannelConfigurations, deferredChannelConfiguration{
		call: call, maxSenders: maxSenders, capabilities: capabilities, maxSendersKnown: maxSendersKnown,
		module: a.currentModule, file: a.currentSourceFile,
	})
}

// recordConstantChannelConfiguration publishes a configuration whose sender
// limit is a literal constant and whose Capabilities are omitted.
// Rules: rules/concurrency/channels.md — §6(7) Amendment MD-137.
func (a *Analyzer) recordConstantChannelConfiguration(call *ast.CallExpression, maxSenders *big.Int) {
	if a.summaryPass || maxSenders.Sign() <= 0 {
		return
	}
	a.resolvedChannelConfigurations[call] = ResolvedChannelConfiguration{MaxSenders: new(big.Int).Set(maxSenders), Capabilities: []string{}, Token: call.Token}
}

// executeChannelConfigurations establishes the deferred MaxSenders and
// Capabilities fields with the canonical semantic CTE evaluator in a
// metadata context: values are consumed as facts and never statically
// materialized. A field that cannot be established (a runtime-only
// dependency, an unexecuted form or a failure) is a compile-time error that
// names the field; nothing is accepted because an optimization could fold
// it. MaxSenders must be at least 1. Capability membership is canonical and
// duplicates count once. No selected CompilationPlan yet carries channel
// capability facts (channels.md §56(2)), so a nonempty capability set fails
// closed as a compiler capability boundary rather than being reduced.
//
// Rules:
//   - rules/concurrency/channels.md — §§6(2)–(7), 56(4) Amendment MD-137
//   - rules/compiler/compile_time_evaluation.md — §§8(2), 8(8)
func (a *Analyzer) executeChannelConfigurations(program *ast.Program) {
	done := map[*ast.CallExpression]bool{}
	for _, deferred := range a.deferredChannelConfigurations {
		if done[deferred.call] || a.errorsWithin(deferred.call) {
			continue
		}
		done[deferred.call] = true
		previousModule, previousFile := a.currentModule, a.currentSourceFile
		a.currentModule, a.currentSourceFile = deferred.module, deferred.file
		configuration, ok := a.establishChannelConfiguration(program, deferred)
		a.currentModule, a.currentSourceFile = previousModule, previousFile
		if ok {
			a.resolvedChannelConfigurations[deferred.call] = configuration
		}
	}
}

// establishChannelConfiguration evaluates one deferred construction's
// MaxSenders and Capabilities and validates them.
// Rules: rules/concurrency/channels.md — §§6(2)–(7), 56(4) Amendment MD-137.
func (a *Analyzer) establishChannelConfiguration(program *ast.Program, deferred deferredChannelConfiguration) (ResolvedChannelConfiguration, bool) {
	configuration := ResolvedChannelConfiguration{Capabilities: []string{}, Token: deferred.call.Token}
	maxSenders, ok := a.channelMetadataValue(program, deferred.maxSenders, "MaxSenders")
	if !ok {
		return configuration, false
	}
	if maxSenders.Integer == nil || maxSenders.Integer.Sign() <= 0 {
		shown := "0"
		if maxSenders.Integer != nil {
			shown = maxSenders.Integer.String()
		}
		message := "channel MaxSenders must be at least 1, got %s"
		if deferred.maxSendersKnown {
			message = "ChannelOptions.MaxSenders must be at least 1, got %s"
		}
		a.addErrorAtTokenWithMetadata(expressionToken(deferred.maxSenders), "",
			"Set MaxSenders to at least 1; the initial Tx counts toward it.",
			message, shown)
		return configuration, false
	}
	configuration.MaxSenders = new(big.Int).Set(maxSenders.Integer)
	if deferred.capabilities != nil {
		value, ok := a.channelMetadataValue(program, deferred.capabilities, "Capabilities")
		if !ok {
			return configuration, false
		}
		if value.Aggregate == nil {
			a.addErrorAtToken(expressionToken(deferred.capabilities), "channel Capabilities did not establish a capability set")
			return configuration, false
		}
		configuration.Capabilities = canonicalChannelCapabilities(value.Aggregate.Elements)
	}
	if len(configuration.Capabilities) > 0 {
		a.reportCapabilityUnavailable(expressionToken(deferred.capabilities),
			"The selected CompilationPlan has no channel capability facts yet, so no optional channel capability can be proven supported; the capability set is never silently reduced. Omit Capabilities until target support exists.",
			"selected target does not establish support for channel capability %s", joinCapabilities(configuration.Capabilities))
		return configuration, false
	}
	return configuration, true
}

// channelMetadataValue evaluates one required channel field in the semantic
// metadata context and reports a failure with the shared CTE categories,
// naming the field and where evaluation stopped.
// Rules: rules/compiler/compile_time_evaluation.md — §§8(2), 8(8), 72.
func (a *Analyzer) channelMetadataValue(program *ast.Program, root ast.Expression, field string) (DefaultConstant, bool) {
	executor := newCTEExecutor(a, program)
	executor.metadata = true
	result := executor.evaluate(root)
	if a.cteResults == nil {
		a.cteResults = map[ast.Expression]cteResult{}
	}
	a.cteResults[root] = result
	if result.Failure != nil {
		if !a.reportCompileTimeExecutionFailure(root, "channel "+field) {
			a.addErrorAtTokenWithMetadata(expressionToken(root), diagnostics.SemanticCompileTimeExecutionUnavailable, "",
				"channel %s must be established by semantic compile-time evaluation", field)
		}
		return DefaultConstant{}, false
	}
	return result.Value, true
}

// canonicalChannelCapabilities returns each member once, in ChannelCapability
// declaration order. Rules: rules/concurrency/channels.md — §6(7) Amendment MD-137.
func canonicalChannelCapabilities(elements []DefaultConstant) []string {
	order := map[string]int{}
	for index, name := range builtinChannelCapabilityType().EnumValues {
		order[name] = index
	}
	seen := map[string]bool{}
	members := []string{}
	for _, element := range elements {
		name := element.Nominal.Member
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		members = append(members, name)
	}
	sort.SliceStable(members, func(left, right int) bool { return order[members[left]] < order[members[right]] })
	return members
}

// joinCapabilities spells canonical capability members for a diagnostic.
// Rules: rules/concurrency/channels.md — §6(7) Amendment MD-137.
func joinCapabilities(members []string) string {
	joined := ""
	for index, member := range members {
		if index > 0 {
			joined += ", "
		}
		joined += "ChannelCapability." + member
	}
	return joined
}

// ResolvedChannelConfigurationOf reads the canonical configuration of a
// channel construction, detached. Rules: rules/concurrency/channels.md — §6(3).
func (a *Analyzer) ResolvedChannelConfigurationOf(call *ast.CallExpression) (ResolvedChannelConfiguration, bool) {
	if a == nil || call == nil {
		return ResolvedChannelConfiguration{}, false
	}
	configuration, ok := a.resolvedChannelConfigurations[call]
	if !ok {
		return ResolvedChannelConfiguration{}, false
	}
	configuration.MaxSenders = new(big.Int).Set(configuration.MaxSenders)
	configuration.Capabilities = append([]string(nil), configuration.Capabilities...)
	return configuration, true
}
