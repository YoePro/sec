package governance

import (
	"context"
	"fmt"
	"strings"
)

const WorkspaceDependenciesOnly Coverage = "workspace-dependencies-only"

// DependencyEdge represents only an authored hard point dependency. Location
// identifies the depends_on member, not the target's declaration. Historical
// integration relationships, requirements and decision/bug IDs are separate.
// Contract: governance/governance-schema-v2.md §§4.2,5,6.3.
type DependencyEdge struct {
	From     PointID
	To       PointID
	Location IdentityLocation
}

type DependencySnapshot struct {
	Points []PointIdentity
	Edges  []DependencyEdge
}

// WorkspaceDependencyGraph certifies the discovered snapshot's local records,
// global identities and hard dependency integrity. It does not certify origin
// counters, versions, allocation, decision blockers, claims or readiness.
// Contract: governance/governance-schema-v2.md §§2.2,6.3,9.
type WorkspaceDependencyGraph struct {
	identities *WorkspaceIdentityIndex
	edges      map[PointID][]DependencyEdge
}

func (graph *WorkspaceDependencyGraph) Coverage() Coverage {
	if graph == nil || graph.identities == nil {
		return ""
	}
	return WorkspaceDependenciesOnly
}

func (graph *WorkspaceDependencyGraph) Snapshot() DependencySnapshot {
	return DependencySnapshot{Points: cloneRecord(graph.identities.index.data.Points), Edges: append([]DependencyEdge{}, graph.identities.dependencies...)}
}

// Dependencies returns detached outgoing edges in authored order. A known point
// with no dependencies is distinct from an unknown point; neither means ready.
func (graph *WorkspaceDependencyGraph) Dependencies(id PointID) ([]DependencyEdge, bool) {
	if _, known := graph.identities.Point(id); !known {
		return nil, false
	}
	return append([]DependencyEdge{}, graph.edges[id]...), true
}

// ValidateWorkspaceDependencies composes the complete identity/local validation
// stage with canonical-only target existence and cycle checks. The local reader
// already rejects self and duplicate edges. No partial graph is returned on
// failure, and mixed/standalone contexts retain the identity stage's refusal.
// Contract: governance/governance-schema-v2.md §§2.2,4.3,6.3,9.
func ValidateWorkspaceDependencies(ctx context.Context, discovery *WorkspaceDiscovery) (*WorkspaceDependencyGraph, error) {
	identities, err := ValidateWorkspaceIdentities(ctx, discovery)
	if err != nil {
		return nil, err
	}
	return validateWorkspaceDependencies(ctx, identities)
}

// validateWorkspaceDependencies shares validated identity facts with composed
// checks; it never broadens the public identity-only coverage certificate.
// Contract: governance/governance-schema-v2.md §§6.3,9.
func validateWorkspaceDependencies(ctx context.Context, identities *WorkspaceIdentityIndex) (*WorkspaceDependencyGraph, error) {
	graph := &WorkspaceDependencyGraph{identities: identities, edges: map[PointID][]DependencyEdge{}}
	for _, edge := range identities.dependencies {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, exists := identities.Point(edge.To); !exists {
			return nil, dependencyError(edge, fmt.Sprintf("hard dependency %s does not name an existing canonical point; integration, legacy and metadata IDs are not dependency targets", edge.To))
		}
		graph.edges[edge.From] = append(graph.edges[edge.From], edge)
	}
	if err := graph.checkCycles(ctx); err != nil {
		return nil, err
	}
	return graph, nil
}

func dependencyError(edge DependencyEdge, message string) error {
	return &Diagnostic{File: edge.Location.File, Line: edge.Location.Line, Field: edge.Location.Field, Message: message}
}

// checkCycles uses an explicit DFS stack to keep long dependency chains off the
// call stack. Roots and edges follow deterministic source order, never maps.
// The closing edge is diagnosed with the canonical cycle and declaration sites.
// Contract: governance/governance-schema-v2.md §6.3.
func (graph *WorkspaceDependencyGraph) checkCycles(ctx context.Context) error {
	type frame struct {
		id   PointID
		next int
	}
	state := map[PointID]uint8{}
	positions := map[PointID]int{}
	for _, point := range graph.identities.index.data.Points {
		if err := ctx.Err(); err != nil {
			return err
		}
		if state[point.ID] != 0 {
			continue
		}
		stack := []frame{{id: point.ID}}
		state[point.ID], positions[point.ID] = 1, 0
		for len(stack) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			top := &stack[len(stack)-1]
			edges := graph.edges[top.id]
			if top.next == len(edges) {
				state[top.id] = 2
				delete(positions, top.id)
				stack = stack[:len(stack)-1]
				continue
			}
			edge := edges[top.next]
			top.next++
			switch state[edge.To] {
			case 0:
				state[edge.To], positions[edge.To] = 1, len(stack)
				stack = append(stack, frame{id: edge.To})
			case 1:
				var cycle []string
				for _, member := range stack[positions[edge.To]:] {
					location, _ := graph.identities.Point(member.id)
					cycle = append(cycle, fmt.Sprintf("%s (%s:%d)", member.id, location.File, location.Line))
				}
				cycle = append(cycle, edge.To.String())
				return dependencyError(edge, "hard dependency cycle: "+strings.Join(cycle, " -> "))
			}
		}
	}
	return ctx.Err()
}
