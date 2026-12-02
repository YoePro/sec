package linking

import (
	"fmt"
	"strings"
)

type RetentionStrategy string

const GNUDriverSectionGC RetentionStrategy = "gnu-driver-section-gc"

// RetentionMaterializer freezes a selected toolchain's section-GC mechanism.
// This validates policy completeness, not target qualification or graph/binding
// completeness; the responsible producers establish those separate facts.
// Rules: rules/compiler/linking.md — §§34-45,52-53.
type RetentionMaterializer struct {
	environment string
	toolchain   string
	model       string
	strategy    RetentionStrategy
}

// NewRetentionMaterializer requires an explicit environment, toolchain, symbol
// model and implemented retention strategy. No host/executable-name inference
// or permissive fallback silently selects a linker mechanism.
// Rules: rules/compiler/linking.md — §§4,10,44-45,52-53.
func NewRetentionMaterializer(environment, toolchain, model string, strategy RetentionStrategy) (RetentionMaterializer, error) {
	if environment == "" || toolchain == "" || model == "" || strategy != GNUDriverSectionGC {
		return RetentionMaterializer{}, fmt.Errorf("retention materialization requires resolved environment/toolchain/model and a supported explicit strategy")
	}
	return RetentionMaterializer{environment: environment, toolchain: toolchain, model: model, strategy: strategy}, nil
}

// RetentionSymbolBinding associates canonical native/qualified-foreign identity
// with its producer-resolved object spelling. Names are already encoded by the
// selected symbol model; source names and import aliases are not resolved here.
// Rules: rules/compiler/linking.md — §§8-11,34-45.
type RetentionSymbolBinding struct {
	Symbol ArchiveSymbol
	Name   string
}

// RetentionSymbolBindings scopes physical names to one graph and selected model.
// The producer supplies qualified physical names; this query does not validate
// ABI/version compatibility or establish provider/interposition contracts.
// Rules: rules/compiler/linking.md — §§4,8-11,32-34,45.
type RetentionSymbolBindings struct {
	Scope, Environment, Model string
	Symbols                   []RetentionSymbolBinding
}

// RetentionInvocation keeps canonical liveness evidence distinct from concrete
// section-GC arguments. Bindings contains only required symbols, in canonical
// identity order. Linker success alone is not final artifact-retention proof.
// Rules: rules/compiler/linking.md — §§34-45,50-51,65.
type RetentionInvocation struct {
	Environment, Toolchain, Model string
	Strategy                      RetentionStrategy
	Reachability                  LinkReachability
	Bindings                      []RetentionSymbolBinding
	Arguments                     []string
}

// Materialize derives requirements from the canonical graph before enabling
// GNU section GC. Conservatively forcing every live binding retains required
// roots/dependencies even without ordinary physical call relocations; keeping
// more implementation entities than a stronger optimization needs is allowed.
// Unreachable bindings never create roots. Each name is a separate -Xlinker
// argument so commas or whitespace cannot become driver option separators.
// This does not produce a complete LinkPlan, inspect artifacts or prove that
// the graph/bindings cover every whole-program obligation.
// Rules: rules/compiler/linking.md — §§34-45,50-51,59.
func (materializer RetentionMaterializer) Materialize(graph LinkReachabilityGraph, bindings RetentionSymbolBindings) (RetentionInvocation, error) {
	if materializer.environment == "" || materializer.toolchain == "" || materializer.model == "" || materializer.strategy != GNUDriverSectionGC {
		return RetentionInvocation{}, fmt.Errorf("retention materialization requires a resolved toolchain strategy")
	}
	if bindings.Environment != materializer.environment || bindings.Model != materializer.model || bindings.Scope != graph.Scope {
		return RetentionInvocation{}, fmt.Errorf("retention bindings require matching graph scope, environment and symbol model")
	}
	reachability, err := AnalyzeLinkReachability(graph)
	if err != nil {
		return RetentionInvocation{}, err
	}
	known := map[ArchiveSymbol]bool{}
	for _, symbol := range graph.Nodes {
		known[symbol] = true
	}
	physical := map[ArchiveSymbol]RetentionSymbolBinding{}
	for _, binding := range bindings.Symbols {
		if !known[binding.Symbol] || binding.Name == "" || strings.IndexByte(binding.Name, 0) >= 0 {
			return RetentionInvocation{}, fmt.Errorf("retention binding requires known canonical identity and nonempty non-NUL physical name")
		}
		if _, duplicate := physical[binding.Symbol]; duplicate {
			return RetentionInvocation{}, fmt.Errorf("duplicate physical retention binding for %s", archiveSymbolDescription(binding.Symbol))
		}
		physical[binding.Symbol] = binding
	}
	result := RetentionInvocation{Environment: materializer.environment, Toolchain: materializer.toolchain, Model: materializer.model, Strategy: materializer.strategy, Reachability: reachability, Arguments: []string{"-Wl,--gc-sections"}}
	names := map[string]ArchiveSymbol{}
	for _, symbol := range reachability.Reachable {
		binding, found := physical[symbol]
		if !found {
			return RetentionInvocation{}, fmt.Errorf("required %s has no physical retention binding", archiveSymbolDescription(symbol))
		}
		if previous, collision := names[binding.Name]; collision {
			return RetentionInvocation{}, fmt.Errorf("live %s and %s need explicit physical symbol disambiguation", archiveSymbolDescription(previous), archiveSymbolDescription(symbol))
		}
		names[binding.Name] = symbol
		result.Bindings = append(result.Bindings, binding)
		result.Arguments = append(result.Arguments, "-Xlinker", "--undefined="+binding.Name)
	}
	return result, nil
}
