package governance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func dependencyFragment(integration, state, id string, targets ...string) string {
	source := identityFragment(integration, state, id, "")
	if len(targets) > 0 {
		source = strings.Replace(source, "        description: Synthetic obligation\n", "        description: Synthetic obligation\n        depends_on: ["+strings.Join(targets, ", ")+"]\n", 1)
	}
	return source
}

func TestWorkspaceDependencyGraph(t *testing.T) {
	a := dependencyFragment("a.integration", "remaining", "A-000001", "B-000001", "A-000002")
	// Historical integration dependencies and contextual requirement IDs are not
	// hard edges or targets, even when they spell real canonical point IDs.
	a = strings.Replace(a, "        description: Synthetic obligation\n", "        description: Synthetic obligation\n        blocked_by_decisions: [MD-999]\n", 1)
	a += "    relationships:\n      dependencies: [historical.integration, A-000001]\n    specification:\n      required_tests:\n        - id: B-000003\n          description: A contextual requirement\n"
	b := dependencyFragment("b.integration", "implemented", "B-000001")
	b = strings.Replace(b, "    partial: []", "    partial:\n      - id: A-000002\n        description: A partial prerequisite\n        target_version: \"0.5.0\"\n        depends_on: [B-000001]", 1)
	discovery := identityDiscovery(t, a, b)
	graph, err := ValidateWorkspaceDependencies(lockTestContext(t), discovery)
	if err != nil || graph.Coverage() != WorkspaceDependenciesOnly {
		t.Fatal(graph, err)
	}
	snapshot := graph.Snapshot()
	if len(snapshot.Points) != 3 || len(snapshot.Edges) != 3 {
		t.Fatalf("counted non-point relationships: %+v", snapshot)
	}
	edges, known := graph.Dependencies(mustIdentity(t, "A-000001"))
	if !known || len(edges) != 2 || edges[0].To.String() != "B-000001" || edges[1].To.String() != "A-000002" {
		t.Fatal(edges, known)
	}
	location := edges[1].Location
	if location.File != "a.yaml" || location.Line < 1 || location.Field != "integrations[1].remaining[1].depends_on[2]" || location.IntegrationID != "a.integration" {
		t.Fatal(location)
	}
	empty, known := graph.Dependencies(mustIdentity(t, "B-000001"))
	if !known || empty == nil || len(empty) != 0 {
		t.Fatal(empty, known)
	}
	if _, known := graph.Dependencies(mustIdentity(t, "B-000003")); known {
		t.Fatal("metadata became a graph vertex")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data := graph.Snapshot()
			data.Points[0].Location.File = "changed.yaml"
			data.Edges[0].To = PointID{}
			detached, _ := graph.Dependencies(mustIdentity(t, "A-000001"))
			detached[0].Location.File = "changed.yaml"
		}()
	}
	wg.Wait()
	if graph.Snapshot().Edges[0].To.String() != "B-000001" || graph.Snapshot().Points[0].Location.File != "a.yaml" {
		t.Fatal("graph snapshot aliases internal facts")
	}
	// Identity-only validation deliberately does not claim graph coverage.
	identities, err := ValidateWorkspaceIdentities(lockTestContext(t), discovery)
	if err != nil || identities.Coverage() != WorkspaceIdentitiesOnly {
		t.Fatal(identities, err)
	}
}

func TestWorkspaceDependencyCyclesAcrossStatesAndScopes(t *testing.T) {
	for _, aState := range []string{"implemented", "partial", "remaining"} {
		for _, bState := range []string{"implemented", "partial", "remaining"} {
			t.Run(aState+"/"+bState, func(t *testing.T) {
				discovery := identityDiscovery(t, dependencyFragment("a.integration", aState, "A-000001", "B-000001"), dependencyFragment("b.integration", bState, "B-000001", "A-000001"))
				var previous string
				for range 3 {
					graph, err := ValidateWorkspaceDependencies(lockTestContext(t), discovery)
					var diagnostic *Diagnostic
					if graph != nil || !errors.As(err, &diagnostic) || diagnostic.File != "b.yaml" || diagnostic.Line < 1 || diagnostic.Field != "integrations[1]."+bState+"[1].depends_on[1]" {
						t.Fatal(graph, err)
					}
					for _, text := range []string{"hard dependency cycle", "A-000001", "B-000001", "a.yaml:", "b.yaml:"} {
						if !strings.Contains(err.Error(), text) {
							t.Fatalf("missing %s in %v", text, err)
						}
					}
					if previous != "" && previous != err.Error() {
						t.Fatal("nondeterministic cycle diagnostic")
					}
					previous = err.Error()
				}
			})
		}
	}
}

func TestWorkspaceDependencyTargetNamespaces(t *testing.T) {
	for _, tc := range []struct{ name, metadata string }{
		{"missing", ""},
		{"integration", "integration"},
		{"legacy", "legacy"},
		{"requirement", "requirement"},
		{"audit", "audit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := dependencyFragment("a.integration", "remaining", "A-000001", "B-000099")
			b := identityFragment("b.integration", "implemented", "B-000001", "")
			switch tc.metadata {
			case "integration":
				b = identityFragment("B-000099", "implemented", "B-000001", "")
			case "legacy":
				b = identityFragment("b.integration", "implemented", "B-000001", "B-000099")
			case "requirement":
				b += "    specification:\n      required_tests:\n        - id: B-000099\n          description: Historical requirement\n"
			case "audit":
				b += "    audit:\n      findings:\n        - id: B-000099\n          severity: low\n          description: Historical finding\n"
			}
			discovery := identityDiscovery(t, a, b)
			identities, err := ValidateWorkspaceIdentities(lockTestContext(t), discovery)
			if err != nil || identities == nil {
				t.Fatal(err)
			}
			graph, err := ValidateWorkspaceDependencies(lockTestContext(t), discovery)
			var diagnostic *Diagnostic
			if graph != nil || !errors.As(err, &diagnostic) || diagnostic.Field != "integrations[1].remaining[1].depends_on[1]" || diagnostic.File != "a.yaml" || !strings.Contains(err.Error(), "existing canonical point") {
				t.Fatal(graph, err)
			}
		})
	}
}

func TestWorkspaceDependenciesRetainLocalAndCoverageChecks(t *testing.T) {
	for _, targets := range [][]string{{"A-000001"}, {"B-000001", "B-000001"}, {"historical.legacy"}} {
		discovery := identityDiscovery(t, dependencyFragment("a.integration", "remaining", "A-000001", targets...), dependencyFragment("b.integration", "remaining", "B-000001"))
		graph, err := ValidateWorkspaceDependencies(lockTestContext(t), discovery)
		var diagnostic *Diagnostic
		if graph != nil || !errors.As(err, &diagnostic) || diagnostic.File != "a.yaml" || !strings.Contains(diagnostic.Field, "depends_on[") {
			t.Fatal(graph, err)
		}
	}
	mixed := identityDiscovery(t, dependencyFragment("a.integration", "remaining", "A-000001"), discoverySource("1"))
	for _, discovery := range []*WorkspaceDiscovery{nil, {}, mixed} {
		if graph, err := ValidateWorkspaceDependencies(lockTestContext(t), discovery); graph != nil || !errors.Is(err, ErrIdentityCoverage) {
			t.Fatal(graph, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if graph, err := ValidateWorkspaceDependencies(ctx, mixed); graph != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(graph, err)
	}
}

func TestWorkspaceDependenciesLongChainAndNonRootCycle(t *testing.T) {
	const count = 1400
	var points strings.Builder
	for i := 1; i <= count; i++ {
		fmt.Fprintf(&points, "      - id: A-%06d\n        description: Chain member\n", i)
		if i < count {
			fmt.Fprintf(&points, "        depends_on: [A-%06d]\n", i+1)
		}
	}
	a := strings.Replace(identityFragment("a.integration", "", "", ""), "    remaining: []\n", "    remaining:\n"+points.String(), 1)
	b := dependencyFragment("b.integration", "remaining", "B-000001")
	discovery := identityDiscovery(t, a, b)
	if graph, err := ValidateWorkspaceDependencies(lockTestContext(t), discovery); err != nil || len(graph.Snapshot().Edges) != count-1 {
		t.Fatal(graph, err)
	}
	// The cycle starts far below the DFS root, avoiding a false cycle including
	// its acyclic prefix.
	a += fmt.Sprintf("        depends_on: [A-%06d]\n", count-1)
	discovery = identityDiscovery(t, a, b)
	graph, err := ValidateWorkspaceDependencies(lockTestContext(t), discovery)
	if graph != nil || err == nil || !strings.Contains(err.Error(), "A-001399") || strings.Contains(err.Error(), "A-000001 (") {
		t.Fatal(graph, err)
	}
}

func TestWorkspaceDependencyEmptyGraphAndIdentityFailure(t *testing.T) {
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: []\n")
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := ValidateWorkspaceDependencies(lockTestContext(t), discovery)
	if err != nil || graph.Coverage() != WorkspaceDependenciesOnly || graph.Snapshot().Edges == nil || len(graph.Snapshot().Points) != 0 {
		t.Fatal(graph, err)
	}
	if _, known := graph.Dependencies(PointID{}); known {
		t.Fatal("fabricated zero graph vertex")
	}
	duplicate := identityDiscovery(t, dependencyFragment("a.integration", "remaining", "A-000001"), dependencyFragment("b.integration", "implemented", "A-000001"))
	if graph, err := ValidateWorkspaceDependencies(lockTestContext(t), duplicate); graph != nil || err == nil || !strings.Contains(err.Error(), "point ID repeats") {
		t.Fatal(graph, err)
	}
}
