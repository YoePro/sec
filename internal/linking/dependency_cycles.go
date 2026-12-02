package linking

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/diagnostics"
)

// NativeCycleCapability is an explicit selected-environment/toolchain fact.
// Recognizing group argument syntax alone does not establish cycle support.
// Rules: rules/compiler/linking.md — §§4,29,52-53.
type NativeCycleCapability string

const (
	NativeCyclesUnknown     NativeCycleCapability = ""
	NativeCyclesSupported   NativeCycleCapability = "supported"
	NativeCyclesUnsupported NativeCycleCapability = "unsupported"
)

// String makes an unresolved capability explicit in diagnostics while retaining
// its zero-value representation as an unknown producer fact.
// Rules: rules/compiler/linking.md — §§4,29,63.
func (capability NativeCycleCapability) String() string {
	if capability == NativeCyclesUnknown {
		return "unknown"
	}
	return string(capability)
}

// NativeDependencyEdge is an owning plan's resolved logical dependency, whether
// its realization is a shared library, archive, import library or framework.
// Reason identifies the requirement; physical filenames do not create edges.
// Rules: rules/compiler/linking.md — §§6-7,28-31,63.
type NativeDependencyEdge struct {
	From, To LogicalNativeDependencyIdentity
	Reason   string
}

// NativeDependencyGraph belongs to one concrete LinkEnvironment. Nodes and
// edges are selected required dependency facts, not a catalog of unused
// candidates; this is not the Sec source ModuleGraph.
// Rules: rules/compiler/linking.md — §§4,6,29-31,66-67.
type NativeDependencyGraph struct {
	Environment  string
	Nodes        []LogicalNativeDependencyIdentity
	Dependencies []NativeDependencyEdge
}

// NativeDependencyCyclePolicy snapshots the selected environment/toolchain's
// explicit fixed-point capability. No host probe or driver option grants it.
// Rules: rules/compiler/linking.md — §§4,29,52-53.
type NativeDependencyCyclePolicy struct {
	environment string
	toolchain   string
	capability  NativeCycleCapability
}

// NewNativeDependencyCyclePolicy requires explicit scope and a recognized
// capability fact. Unknown is retained and cannot authorize a cyclic plan.
// Rules: rules/compiler/linking.md — §§4,29,52-53.
func NewNativeDependencyCyclePolicy(environment, toolchain string, capability NativeCycleCapability) (NativeDependencyCyclePolicy, error) {
	if environment == "" || toolchain == "" || capability != NativeCyclesUnknown && capability != NativeCyclesUnsupported && capability != NativeCyclesSupported {
		return NativeDependencyCyclePolicy{}, fmt.Errorf("native dependency cycle policy requires resolved environment/toolchain and explicit recognized capability")
	}
	return NativeDependencyCyclePolicy{environment: environment, toolchain: toolchain, capability: capability}, nil
}

// NativeDependencyCycleAnalysis records one detached canonical closed witness.
// An empty Cycle proves acyclicity of the supplied graph, not its completeness.
// Rules: rules/compiler/linking.md — §§29,59,63-64.
type NativeDependencyCycleAnalysis struct {
	Environment string
	Toolchain   string
	Capability  NativeCycleCapability
	Cycle       []NativeDependencyEdge
}

// NativeDependencyCycleError retains the selected scope and actual dependency
// reasons when cycle support is unsupported or unproved.
// Rules: rules/compiler/linking.md — §§29,63-64.2.
type NativeDependencyCycleError struct {
	Analysis NativeDependencyCycleAnalysis
}

// Error explains the logical cycle independently of its physical realization.
// Rules: rules/compiler/linking.md — §§28-31,63-64.2.
func (err *NativeDependencyCycleError) Error() string {
	var message strings.Builder
	fmt.Fprintf(&message, "native dependency cycle is not supported by environment %q, toolchain %q (capability %q)", err.Analysis.Environment, err.Analysis.Toolchain, err.Analysis.Capability)
	for _, edge := range err.Analysis.Cycle {
		fmt.Fprintf(&message, "; %q -> %q required by %q", edge.From, edge.To, edge.Reason)
	}
	return message.String()
}

// DiagnosticID preserves the canonical link-resolution failure class.
// Rules: rules/compiler/linking.md — §64.2.
func (err *NativeDependencyCycleError) DiagnosticID() string { return diagnostics.LinkResolution }

// Help points to the environment owner instead of declaration-order changes.
// Rules: rules/compiler/linking.md — §§28-29,52-53,63.
func (err *NativeDependencyCycleError) Help() string {
	return "Select an environment/toolchain with explicit native dependency fixed-point support, or remove the cyclic dependency; declaration order does not define resolution."
}

// Validate checks a concrete resolved dependency graph against the selected
// environment's capability. It accepts logical cycles only with explicit
// support, including shared/import-library/framework relationships that are not
// archive extraction. Concrete realization must still implement the fixed point.
// Rules: rules/compiler/linking.md — §§4,26-31,52-53,59,63-64.
func (policy NativeDependencyCyclePolicy) Validate(graph NativeDependencyGraph) (NativeDependencyCycleAnalysis, error) {
	if policy.environment == "" || policy.toolchain == "" || graph.Environment != policy.environment {
		return NativeDependencyCycleAnalysis{}, fmt.Errorf("native dependency graph requires matching resolved environment and toolchain")
	}
	nodes := append([]LogicalNativeDependencyIdentity(nil), graph.Nodes...)
	sort.Slice(nodes, func(i, j int) bool { return nodes[i] < nodes[j] })
	known := map[LogicalNativeDependencyIdentity]bool{}
	for _, node := range nodes {
		if node == "" || known[node] {
			return NativeDependencyCycleAnalysis{}, fmt.Errorf("invalid or duplicate native dependency node")
		}
		known[node] = true
	}
	adjacency := map[LogicalNativeDependencyIdentity][]NativeDependencyEdge{}
	seen := map[NativeDependencyEdge]bool{}
	for _, edge := range graph.Dependencies {
		if !known[edge.From] || !known[edge.To] || edge.Reason == "" {
			return NativeDependencyCycleAnalysis{}, fmt.Errorf("dangling or unexplained native dependency edge")
		}
		if !seen[edge] {
			seen[edge] = true
			adjacency[edge.From] = append(adjacency[edge.From], edge)
		}
	}
	for _, edges := range adjacency {
		sort.Slice(edges, func(i, j int) bool {
			if edges[i].To != edges[j].To {
				return edges[i].To < edges[j].To
			}
			return edges[i].Reason < edges[j].Reason
		})
	}
	analysis := NativeDependencyCycleAnalysis{Environment: policy.environment, Toolchain: policy.toolchain, Capability: policy.capability,
		Cycle: findDependencyCycle(nodes, adjacency, func(edge NativeDependencyEdge) LogicalNativeDependencyIdentity { return edge.To })}
	if len(analysis.Cycle) > 0 && policy.capability != NativeCyclesSupported {
		return NativeDependencyCycleAnalysis{}, &NativeDependencyCycleError{Analysis: analysis}
	}
	return analysis, nil
}

// findDependencyCycle uses iterative DFS over caller-canonicalized nodes and
// adjacency to return one detached closed path. Logical library graphs and
// selected archive-member graphs share traversal without conflating identities.
// Rules: rules/compiler/linking.md — §§26-31,59,63.
func findDependencyCycle[Node comparable, Edge any](nodes []Node, adjacency map[Node][]Edge, target func(Edge) Node) []Edge {
	type frame struct {
		node Node
		next int
	}
	state := map[Node]uint8{}
	position := map[Node]int{}
	for _, node := range nodes {
		if state[node] != 0 {
			continue
		}
		stack := []frame{{node: node}}
		var path []Edge
		state[node], position[node] = 1, 0
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.next == len(adjacency[top.node]) {
				state[top.node] = 2
				delete(position, top.node)
				stack = stack[:len(stack)-1]
				if len(path) > 0 {
					path = path[:len(path)-1]
				}
				continue
			}
			edge := adjacency[top.node][top.next]
			top.next++
			next := target(edge)
			switch state[next] {
			case 0:
				position[next] = len(stack)
				state[next] = 1
				stack = append(stack, frame{node: next})
				path = append(path, edge)
			case 1:
				return append(append([]Edge(nil), path[position[next]:]...), edge)
			}
		}
	}
	return nil
}
