package linking

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/diagnostics"
)

// ArchiveDependencyEdge retains the actual selected member reference and its
// provider. Intra-archive extraction stays within ordinary archive semantics;
// these edges describe dependencies between distinct native containers.
// Rules: rules/compiler/linking.md — §§18,26-29,63-64.
type ArchiveDependencyEdge struct {
	From, To     StaticArchiveIdentity
	ReferencedBy LinkUnitIdentity
	DefinedBy    LinkUnitIdentity
	Symbol       ArchiveSymbol
}

// ArchiveCycleError explains why canonical fixed-point resolution cannot be
// materialized under the selected capability. Cycle is one deterministic closed
// witness, not a claim that every strongly connected component is listed.
// Rules: rules/compiler/linking.md — §§29,52,63-64.2.
type ArchiveCycleError struct {
	Environment string
	Toolchain   string
	Capability  NativeCycleCapability
	Cycle       []ArchiveDependencyEdge
}

// Error reports exact scope, unresolved/unsupported capability and member-level
// cycle evidence without proposing dependency declaration order as a repair.
// Rules: rules/compiler/linking.md — §§28-29,63-64.2.
func (err *ArchiveCycleError) Error() string {
	var message strings.Builder
	fmt.Fprintf(&message, "native archive cycle requires fixed-point support in environment %q, toolchain %q (capability %q)", err.Environment, err.Toolchain, err.Capability)
	for _, edge := range err.Cycle {
		fmt.Fprintf(&message, "; %q member %q references %s defined by %q member %q", edge.From, edge.ReferencedBy, archiveSymbolDescription(edge.Symbol), edge.To, edge.DefinedBy)
	}
	return message.String()
}

// DiagnosticID preserves the canonical link-resolution failure class.
// Rules: rules/compiler/linking.md — §64.2.
func (err *ArchiveCycleError) DiagnosticID() string { return diagnostics.LinkResolution }

// Help identifies the missing target/toolchain capability, rather than allowing
// external linker success or host defaults to establish target semantics.
// Rules: rules/compiler/linking.md — §§4,29,52-53,63.
func (err *ArchiveCycleError) Help() string {
	return "Select an environment/toolchain with explicit native dependency fixed-point support, or remove the cyclic dependency; reordering declarations does not grant that capability."
}

// selectedArchiveCycle derives edges only from canonically selected providers
// and members, then finds one closed witness with iterative DFS. Unused archives
// and within-container references cannot introduce cross-archive requirements.
// Sorting nodes and exact evidence before traversal makes the witness independent
// of producer/map order; iterative traversal avoids recursive stack growth.
// Rules: rules/compiler/linking.md — §§26-29,59,63-64.
func selectedArchiveCycle(selection ArchiveSelection) []ArchiveDependencyEdge {
	providers := map[ArchiveSymbol][]SelectedArchiveMember{}
	known := map[StaticArchiveIdentity]bool{}
	for _, member := range selection.Members {
		known[member.Archive] = true
		for _, symbol := range member.Unit.Definitions {
			providers[symbol] = append(providers[symbol], member)
		}
	}
	adjacency := map[StaticArchiveIdentity][]ArchiveDependencyEdge{}
	seen := map[ArchiveDependencyEdge]bool{}
	for _, member := range selection.Members {
		for _, symbol := range member.Unit.References {
			for _, provider := range providers[symbol] {
				if member.Archive == provider.Archive {
					continue
				}
				edge := ArchiveDependencyEdge{From: member.Archive, To: provider.Archive, ReferencedBy: member.Unit.ID, DefinedBy: provider.Unit.ID, Symbol: symbol}
				if !seen[edge] {
					seen[edge] = true
					adjacency[edge.From] = append(adjacency[edge.From], edge)
				}
			}
		}
	}
	var nodes []StaticArchiveIdentity
	for node := range known {
		nodes = append(nodes, node)
		edges := adjacency[node]
		sort.Slice(edges, func(i, j int) bool {
			a, b := edges[i], edges[j]
			if a.To != b.To {
				return a.To < b.To
			}
			if a.ReferencedBy != b.ReferencedBy {
				return a.ReferencedBy < b.ReferencedBy
			}
			if a.DefinedBy != b.DefinedBy {
				return a.DefinedBy < b.DefinedBy
			}
			return archiveSymbolDescription(a.Symbol) < archiveSymbolDescription(b.Symbol)
		})
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i] < nodes[j] })
	return findDependencyCycle(nodes, adjacency, func(edge ArchiveDependencyEdge) StaticArchiveIdentity { return edge.To })
}
