package governance

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestReadinessDecisionClaimsAndScope(t *testing.T) {
	ctx := lockTestContext(t)
	query, err := FilterWorkspaceVersions(ctx, blockerDiscovery(t), VersionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	registers := blockerRegisters(t, true)
	empty := claimTestStore(t)
	result, err := ComputeReadiness(ctx, query, registers, empty, claimTestNow, AllStatistics)
	if err != nil {
		t.Fatal(err)
	}
	if result.Ready != 2 || result.Blocked != 2 || len(result.Points) != 4 || !result.ArchivePresent {
		t.Fatal(result)
	}
	if result.Points[0].Ready || !result.Points[1].Ready || result.Points[2].Ready || !result.Points[3].Ready {
		t.Fatal(result.Points)
	}
	if got := result.Points[2].Reasons; len(got) != 2 || got[0].State != "active" || got[1].State != "unknown" {
		t.Fatal(got)
	}
	c := testReservation("A-000002", "Codex", claimTestNow)
	for _, tc := range []struct {
		now   time.Time
		ready int
	}{{claimTestNow, 1}, {claimTestNow.Add(2*time.Hour - time.Nanosecond), 1}, {claimTestNow.Add(2 * time.Hour), 2}} {
		got, err := ComputeReadiness(ctx, query, registers, claimTestStore(t, c), tc.now, AllStatistics)
		if err != nil || got.Ready != tc.ready {
			t.Fatal(got, err)
		}
	}
	compiler, err := ComputeReadiness(ctx, query, registers, empty, claimTestNow, "")
	if err != nil || len(compiler.Points) != 3 || compiler.Scope != CompilerStatistics {
		t.Fatal(compiler, err)
	}
	library, err := ComputeReadiness(ctx, query, registers, empty, claimTestNow, LibraryStatistics)
	if err != nil || len(library.Points) != 1 {
		t.Fatal(library, err)
	}
	noArchive, err := ComputeReadiness(ctx, query, blockerRegisters(t, false), empty, claimTestNow, AllStatistics)
	if err != nil || noArchive.Ready != 0 || noArchive.ArchivePresent {
		t.Fatal(noArchive, err)
	}
	// Snapshots are detached; read-only queries never alter source state.
	original := query.Snapshot()
	result.Points[0].Reasons[0].Kind = "changed"
	if !reflect.DeepEqual(original, query.Snapshot()) {
		t.Fatal("mutated query")
	}
	for _, tc := range []struct {
		query     *WorkspaceVersionQuery
		registers *DecisionRegisters
		claims    *ClaimState
		scope     StatisticsScope
	}{{nil, registers, empty, AllStatistics}, {&WorkspaceVersionQuery{}, registers, empty, AllStatistics}, {query, nil, empty, AllStatistics}, {query, registers, nil, AllStatistics}, {query, registers, &ClaimState{}, AllStatistics}, {query, registers, empty, "bad"}} {
		if _, err := ComputeReadiness(ctx, tc.query, tc.registers, tc.claims, claimTestNow, tc.scope); err == nil {
			t.Fatal("incomplete authority accepted")
		}
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ComputeReadiness(cancelled, query, registers, empty, claimTestNow, AllStatistics); err == nil {
		t.Fatal("cancelled query accepted")
	}
}
func TestReadinessFutureFilteredDependenciesAndReopening(t *testing.T) {
	source := `schema_version: 2
area: example
purpose: Future dependencies
integrations:
  - id: a.integration
    implemented: []
    partial:
      - id: A-000001
        description: Earlier work
        depends_on: [B-000001]
    remaining: []
`
	future := `schema_version: 2
area: library
purpose: Later dependency
integrations:
  - id: b.integration
    implemented: []
    partial: []
    remaining:
      - id: B-000001
        target_version: "0.2.0"
        description: Future library work
`
	ctx := lockTestContext(t)
	version, _ := ParseVersion("0.1.1")
	filter := VersionFilter{Mode: ExactVersion, Version: &version}
	for _, complete := range []bool{false, true} {
		b := future
		if complete {
			b = strings.Replace(b, "    implemented: []", "    remaining: []", 1)
			b = strings.Replace(b, "    remaining:\n      -", "    implemented:\n      -", 1)
		}
		discovery := originDiscovery(t, originRegistration("a.yaml", "A", "2", "")+originRegistration("b.yaml", "B", "2", "library"), map[string]string{"a.yaml": source, "b.yaml": b})
		query, err := FilterWorkspaceVersions(ctx, discovery, filter)
		if err != nil {
			t.Fatal(err)
		}
		got, err := ComputeReadiness(ctx, query, blockerRegisters(t, true), claimTestStore(t), claimTestNow, CompilerStatistics)
		if err != nil || len(got.Points) != 1 {
			t.Fatal(got, err)
		}
		row := got.Points[0]
		if row.Ready != complete || len(row.FutureDependencies) != 1 {
			t.Fatal(row)
		}
		if !complete && (row.Reasons[0].EffectiveTarget != "0.2.0" || !row.Reasons[0].FutureTarget || row.Reasons[0].State != "remaining") {
			t.Fatal(row)
		}
	}
}
