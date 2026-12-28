package governance

import (
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

type selectionIndex struct{ index, calls, n int }

func (r *selectionIndex) IntN(n int) int { r.calls++; r.n = n; return r.index }
func selectionClock() time.Time          { return claimTestNow }
func selectionFixture(t *testing.T) string {
	t.Helper()
	ledger := blockerDiskFixture(t)
	a := `schema_version: 2
area: example
purpose: Selection eligibility
integrations:
  - id: a.integration
    implemented:
      - id: A-000001
        description: Complete
    partial:
      - id: A-000002
        description: Ready partial
        priority: high
        blocked_by_decisions: [MD-020]
    remaining:
      - id: A-000003
        description: Future library dependency
        depends_on: [B-000001]
      - id: A-000004
        description: Active decision
        blocked_by_decisions: [MD-010]
      - id: A-000005
        description: Unknown decision
        blocked_by_decisions: [MD-999]
      - id: A-000006
        description: Future ready
        target_version: "0.2.0"
        priority: critical
      - id: A-000007
        description: Reserved
        priority: critical
      - id: A-000008
        description: Expired reservation
`
	b := `schema_version: 2
area: library
purpose: Library selection
integrations:
  - id: b.integration
    implemented: []
    partial: []
    remaining:
      - id: B-000001
        description: Unfinished library dependency
        target_version: "0.3.0"
      - id: B-000002
        description: Ready library
`
	writeDiscoveryFile(t, ledger, "a.yaml", a)
	writeDiscoveryFile(t, ledger, "b.yaml", b)
	records := []Claim{testReservation("A-000007", "Claude", claimTestNow), testReservation("A-000008", "Crashed agent", claimTestNow.Add(-DefaultClaimLease))}
	data, err := encodeClaims(records)
	if err != nil {
		t.Fatal(err)
	}
	writeDiscoveryFile(t, ledger, ClaimsRelativePath, string(data))
	return ledger
}
func TestWorkSelectionEligibilityRandomAndSequential(t *testing.T) {
	ledger := selectionFixture(t)
	ctx := lockTestContext(t)
	allowed := []string{"A-000002", "A-000008", "A-000006"}
	for i, want := range allowed {
		rng := &selectionIndex{index: i}
		got, err := SelectWorkspaceWork(ctx, ledger, SelectionRequest{Clock: selectionClock, Random: rng})
		if err != nil || got.Empty || got.Point.ID != want || got.Eligible != 3 || rng.calls != 1 || rng.n != 3 || got.Mode != "random" {
			t.Fatal(got, rng, err)
		}
		if got.Point.Description == "" || got.Point.Scope != CompilerScope || got.ObservedAt != claimTestNow.Format(time.RFC3339Nano) {
			t.Fatal(got)
		}
	}
	// An injected seeded source reproduces choices without relying on unseeded order.
	left, right := rand.New(rand.NewPCG(4, 9)), rand.New(rand.NewPCG(4, 9))
	for i := 0; i < 30; i++ {
		a, err := SelectWorkspaceWork(ctx, ledger, SelectionRequest{Clock: selectionClock, Random: left})
		if err != nil {
			t.Fatal(err)
		}
		b, err := SelectWorkspaceWork(ctx, ledger, SelectionRequest{Clock: selectionClock, Random: right})
		if err != nil || a.Point.ID != b.Point.ID {
			t.Fatal(a, b, err)
		}
	}
	rng := &selectionIndex{index: -1}
	got, err := SelectWorkspaceWork(ctx, ledger, SelectionRequest{Clock: selectionClock, Random: rng, Sequential: true})
	if err != nil || got.Point.ID != allowed[0] || rng.calls != 0 || got.Mode != "sequential" {
		t.Fatal(got, rng, err)
	}
	if _, err := SelectWorkspaceWork(ctx, ledger, SelectionRequest{Clock: selectionClock, Random: rng}); err == nil {
		t.Fatal("bad RNG accepted")
	}
	got, err = SelectWorkspaceWork(ctx, ledger, SelectionRequest{Clock: selectionClock, Random: &selectionIndex{index: 2}, Scope: LibraryStatistics})
	if err == nil || !reflect.DeepEqual(got, WorkSelection{}) {
		t.Fatal("out-of-range RNG", got, err)
	}
	// Real randomness is tested for eligibility, never a particular sequence.
	for i := 0; i < 20; i++ {
		got, err := SelectWorkspaceWork(ctx, ledger, SelectionRequest{Clock: selectionClock})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, id := range allowed {
			found = found || got.Point.ID == id
		}
		if !found {
			t.Fatal(got)
		}
	}
}
func TestWorkSelectionOrdering(t *testing.T) {
	points := []ReadyPoint{
		{ID: "A-1000000", EffectiveTarget: "0.2.0", Priority: PriorityHigh},
		{ID: "A-999999", EffectiveTarget: "0.2.0+z", Priority: PriorityHigh},
		{ID: "Z-000001", EffectiveTarget: "0.2.0+a", Priority: PriorityHigh},
		{ID: "B-000001", EffectiveTarget: "0.2.0", Priority: PriorityCritical},
		{ID: "C-000001", EffectiveTarget: "0.2.0", Priority: PriorityLow},
		{ID: "A-000001", EffectiveTarget: "0.2.0", Priority: PriorityNormal},
		{ID: "A-000002", EffectiveTarget: "0.2.0-rc.10", Priority: PriorityCritical},
		{ID: "A-000003", EffectiveTarget: "0.2.0-rc.2", Priority: PriorityLow},
		{ID: "A-000004", EffectiveTarget: "0.1.9", Priority: PriorityLow},
		{ID: "A-100000000000000000000001", EffectiveTarget: "0.2.0", Priority: PriorityHigh},
		{ID: "A-000005", EffectiveTarget: "100000000000000000000.0.0", Priority: PriorityCritical},
	}
	sort.Slice(points, func(i, j int) bool { return readyWorkLess(points[i], points[j]) })
	want := []string{"A-000004", "A-000003", "A-000002", "B-000001", "A-999999", "A-1000000", "A-100000000000000000000001", "Z-000001", "A-000001", "C-000001", "A-000005"}
	for i, point := range points {
		if point.ID != want[i] {
			t.Fatal(i, point, want)
		}
	}
}
func TestWorkSelectionFiltersEmptyAndFailClosed(t *testing.T) {
	ledger := selectionFixture(t)
	ctx := lockTestContext(t)
	current, _ := ParseVersion("0.1.1")
	future, _ := ParseVersion("0.2.0")
	none, _ := ParseVersion("9.0.0")
	for _, tc := range []struct {
		request SelectionRequest
		count   int
		id      string
	}{
		{SelectionRequest{Filter: VersionFilter{Mode: ExactVersion, Version: &current}}, 2, "A-000002"},
		{SelectionRequest{Filter: VersionFilter{Mode: CumulativeVersions, Version: &future}}, 3, "A-000002"},
		{SelectionRequest{Filter: VersionFilter{Mode: ExactVersion, Version: &future}}, 1, "A-000006"},
		{SelectionRequest{Scope: AllStatistics}, 5, "A-000002"},
		{SelectionRequest{Scope: LibraryStatistics}, 2, "B-000002"},
		{SelectionRequest{File: "b.yaml"}, 0, ""},
		{SelectionRequest{File: "b.yaml", Scope: AllStatistics, IntegrationID: "b.integration"}, 2, "B-000002"},
		{SelectionRequest{File: "a.yaml", IntegrationID: "b.integration", Scope: AllStatistics}, 0, ""},
		{SelectionRequest{Filter: VersionFilter{Mode: ExactVersion, Version: &none}}, 0, ""},
	} {
		rng := &selectionIndex{}
		request := tc.request
		request.Random = rng
		request.Clock = selectionClock
		got, err := SelectWorkspaceWork(ctx, ledger, request)
		if err != nil || got.Eligible != tc.count || got.Empty != (tc.count == 0) {
			t.Fatal(got, err)
		}
		if tc.count == 0 {
			if got.Point != nil || rng.calls != 0 {
				t.Fatal(got, rng)
			}
		} else if got.Point.ID != tc.id {
			t.Fatal(got)
		}
	}
	for _, request := range []SelectionRequest{{File: "missing.yaml"}, {File: "../a.yaml"}, {File: ".yamlstatus/claims.yaml"}, {IntegrationID: "missing"}, {Scope: "bad"}, {Clock: func() time.Time { return time.Time{} }}, {Filter: VersionFilter{Mode: ExactVersion}}} {
		if _, err := SelectWorkspaceWork(ctx, ledger, request); err == nil {
			t.Fatal("invalid request accepted", request)
		}
	}
	before := readTestClaimBytes(t, ledger)
	if _, err := SelectWorkspaceWork(ctx, ledger, SelectionRequest{Clock: selectionClock}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, readTestClaimBytes(t, ledger)) {
		t.Fatal("selection changed local claims")
	}
	// Filtered-out malformed workspace data still invalidates readiness/selection.
	writeDiscoveryFile(t, ledger, "b.yaml", strings.Replace(readTestFile(t, filepath.Join(ledger, "b.yaml")), "id: B-000002", "id: A-000002", 1))
	if got, err := SelectWorkspaceWork(ctx, ledger, SelectionRequest{File: "a.yaml", Clock: selectionClock}); err == nil || got.Point != nil {
		t.Fatal(got, err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SelectWorkspaceWork(cancelled, ledger, SelectionRequest{}); err == nil {
		t.Fatal("cancelled selection accepted")
	}
}
func readTestFile(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
func readTestClaimBytes(t *testing.T, ledger string) string {
	t.Helper()
	return readTestFile(t, filepath.Join(ledger, ClaimsRelativePath))
}
