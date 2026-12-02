package linking

// ForeignReferenceRequirements retains the graph's actual roots and cause paths
// alongside its live qualified foreign requirements. Symbols can feed the
// existing ArchiveSelectionRequest.Roots; these projected resolution requirements
// are not additional graph roots. Declarations alone never populate Symbols.
// Rules: rules/compiler/linking.md — §§20-22,34-41,64.
type ForeignReferenceRequirements struct {
	Reachability LinkReachability
	Symbols      []ArchiveSymbol
}

// CollectForeignReferenceRequirements activates foreign requirements only through
// the canonical root/edge closure. Merely declaring a foreign symbol, provider
// or version never creates a root. Calls, address/ABI uses and lifecycle edges
// follow the same reachability rules; explicit foreign contract roots also work.
// Consumers pass Symbols to canonical artifact resolution, which can satisfy
// them through included definitions, archive members or explicitly permitted
// imports; a foreign reference does not imply dynamic linkage. This query does
// not infer source edges, qualify providers, or materialize physical imports.
// Rules: rules/compiler/linking.md — §§11,20-22,33-41,64.
func CollectForeignReferenceRequirements(graph LinkReachabilityGraph) (ForeignReferenceRequirements, error) {
	reachability, err := AnalyzeLinkReachability(graph)
	if err != nil {
		return ForeignReferenceRequirements{}, err
	}
	result := ForeignReferenceRequirements{Reachability: reachability}
	for _, symbol := range reachability.Reachable {
		if symbol.ForeignName != "" {
			result.Symbols = append(result.Symbols, symbol)
		}
	}
	return result, nil
}
