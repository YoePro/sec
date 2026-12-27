package governance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func blockerRegisters(t *testing.T, archivePresent bool) *DecisionRegisters {
	t.Helper()
	active := strings.Replace(decisionRegisterFixture, "status: decided-implementation-pending", "status: closed", 1)
	archive := strings.Replace(decisionRegisterFixture, "MD-010", "MD-020", 1)
	archive = strings.Replace(archive, "status: decided-implementation-pending", "status: open", 1)
	pair, err := parseDecisionRegisters([]byte(active), []byte(archive), archivePresent)
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

func blockerDiscovery(t *testing.T) *WorkspaceDiscovery {
	t.Helper()
	a := `schema_version: 2
area: example
purpose: Blocker resolution
integrations:
  - id: a.integration
    design_decisions:
      references:
        - id: MD-010
          subject: Prior assertion
          recorded_status: decided-implementation-pending
        - id: legacy-design-label
          recorded_status: applied
    implemented:
      - id: A-000001
        description: Historical completed work
        blocked_by_decisions: [MD-010]
    partial:
      - id: A-000002
        description: Partially completed
        blocked_by_decisions: [MD-020]
    remaining:
      - id: A-000003
        description: More work
        blocked_by_decisions: [MD-010, MD-999]
`
	b := `schema_version: 2
area: library
purpose: Library blockers
integrations:
  - id: b.integration
    implemented: []
    partial: []
    remaining:
      - id: B-000001
        description: Library work
        blocked_by_decisions: [MD-020]
`
	return originDiscovery(t, originRegistration("a.yaml", "A", "10", "")+originRegistration("b.yaml", "B", "10", "library"), map[string]string{"a.yaml": a, "b.yaml": b})
}

func TestDecisionLookupUsesMembershipAndDetachedFullRecord(t *testing.T) {
	pair := blockerRegisters(t, true)
	for _, tc := range []struct {
		id           DecisionID
		membership   DecisionMembership
		file, status string
	}{
		{"MD-010", DecisionActive, ActiveDecisionsPath, "closed"},
		{"MD-020", DecisionArchived, ArchivedDecisionsPath, "open"},
		{"MD-999", DecisionUnknown, "", ""},
	} {
		result, err := pair.Lookup(tc.id)
		if err != nil || result.ID != tc.id || result.Membership != tc.membership || result.File != tc.file {
			t.Fatal(result, err)
		}
		if tc.membership == DecisionUnknown {
			if result.Record != nil || result.Line != 0 {
				t.Fatal(result)
			}
			continue
		}
		if result.Line != 9 || result.Field != "decisions[1].id" || result.Record.Status != tc.status {
			t.Fatal(result)
		}
		result.Record.Rulebooks[0] = "changed"
		again, err := pair.Lookup(tc.id)
		if err != nil || again.Record.Rulebooks[0] != "rules/one.md" {
			t.Fatal(again, err)
		}
	}
	unknown, err := blockerRegisters(t, false).Lookup("MD-020")
	if err != nil || unknown.Membership != DecisionUnknown || unknown.Record != nil {
		t.Fatal(unknown, err)
	}
	for _, pair := range []*DecisionRegisters{nil, {}} {
		if result, err := pair.Lookup("MD-010"); err == nil || result.Membership != "" {
			t.Fatal(result, err)
		}
	}
	if result, err := pair.Lookup("not-an-md"); err == nil || result.Membership != "" {
		t.Fatal(result, err)
	}
}

func TestDecisionBlockersCanonicalListsAndSeparateHistory(t *testing.T) {
	discovery := blockerDiscovery(t)
	pair := blockerRegisters(t, true)
	before := discovery.Snapshot()
	registerBefore := pair.Snapshot()
	report, err := CheckWorkspaceDecisionBlockers(lockTestContext(t), discovery, pair)
	if err != nil {
		t.Fatal(err)
	}
	if report.Coverage != WorkspaceDecisionBlockersOnly || report.SchemaVersion != 1 || report.GovernanceSchemaVersion != 2 || report.ReadinessEvaluated || !report.ArchivePresent || report.ReferencesValid || report.AllBlockersResolved || report.ActiveReferences != 2 || report.ArchivedReferences != 2 || report.UnknownReferences != 1 || report.UnresolvedReferences != 3 || report.PointsWithUnresolvedReferences != 2 || len(report.Blockers) != 5 || len(report.HistoricalReferences) != 2 {
		t.Fatal(report)
	}
	wantStates := []string{"implemented", "partial", "remaining", "remaining", "remaining"}
	wantMembership := []DecisionMembership{DecisionActive, DecisionArchived, DecisionActive, DecisionUnknown, DecisionArchived}
	wantLines := []int{16, 20, 24, 24, 11}
	for i, blocker := range report.Blockers {
		if blocker.PointState != wantStates[i] || blocker.Decision.Membership != wantMembership[i] || blocker.Line != wantLines[i] || blocker.Unresolved != (wantMembership[i] != DecisionArchived) {
			t.Fatal(blocker)
		}
	}
	if report.Blockers[4].Scope != LibraryScope || report.Blockers[0].Scope != CompilerScope || report.Blockers[3].Field != "integrations[1].remaining[1].blocked_by_decisions[2]" {
		t.Fatal(report.Blockers)
	}
	history := report.HistoricalReferences[0]
	if history.ID != "MD-010" || history.Subject == nil || *history.Subject != "Prior assertion" || history.RecordedStatus == nil || *history.RecordedStatus != "decided-implementation-pending" || history.Line != 8 {
		t.Fatal(history)
	}
	if report.HistoricalReferences[1].ID != "legacy-design-label" {
		t.Fatal(report.HistoricalReferences)
	}
	if !reflect.DeepEqual(before, discovery.Snapshot()) || !reflect.DeepEqual(registerBefore, pair.Snapshot()) {
		t.Fatal("resolution changed authored state/history")
	}
	report.Blockers[0].Decision.Record.Rulebooks[0] = "changed"
	*report.HistoricalReferences[0].RecordedStatus = "changed"
	again, err := CheckWorkspaceDecisionBlockers(lockTestContext(t), discovery, pair)
	if err != nil || again.Blockers[0].Decision.Record.Rulebooks[0] != "rules/one.md" || *again.HistoricalReferences[0].RecordedStatus != "decided-implementation-pending" {
		t.Fatal(again, err)
	}
	encoded, _ := json.Marshal(again)
	fresh, err := CheckWorkspaceDecisionBlockers(lockTestContext(t), discovery, pair)
	if err != nil {
		t.Fatal(err)
	}
	next, _ := json.Marshal(fresh)
	if string(encoded) != string(next) || !strings.Contains(string(encoded), `"readiness_evaluated":false`) {
		t.Fatal(string(encoded))
	}
}

func TestDecisionBlockerMissingHistoryAndArchivedResolution(t *testing.T) {
	discovery := blockerDiscovery(t)
	report, err := CheckWorkspaceDecisionBlockers(lockTestContext(t), discovery, blockerRegisters(t, false))
	if err != nil || report.ArchivePresent || report.ArchivedReferences != 0 || report.UnknownReferences != 3 || report.UnresolvedReferences != 5 || report.PointsWithUnresolvedReferences != 4 {
		t.Fatal(report, err)
	}
	// Only references to the known archived record resolve, irrespective of its
	// retained stored status. Historical non-MD labels remain context only.
	selected := &WorkspaceDiscovery{data: cloneRecord(discovery.data)}
	for i := range selected.data.Fragments {
		text := string(selected.data.Fragments[i].Source)
		text = strings.ReplaceAll(text, "[MD-010, MD-999]", "[MD-020]")
		text = strings.ReplaceAll(text, "[MD-010]", "[MD-020]")
		selected.data.Fragments[i].Source = []byte(text)
	}
	report, err = CheckWorkspaceDecisionBlockers(lockTestContext(t), selected, blockerRegisters(t, true))
	if err != nil || !report.ReferencesValid || !report.AllBlockersResolved || report.UnresolvedReferences != 0 || report.ArchivedReferences != 4 || report.ReadinessEvaluated {
		t.Fatal(report, err)
	}
}

func blockerDiskFixture(t *testing.T) string {
	t.Helper()
	source := blockerDiscovery(t).Snapshot()
	ledger := filepath.Join(t.TempDir(), "governance")
	writeDiscoveryFile(t, ledger, "index.yaml", string(source.IndexSource))
	for _, fragment := range source.Fragments {
		writeDiscoveryFile(t, ledger, fragment.Registration.Path, string(fragment.Source))
	}
	pair := blockerRegisters(t, true).Snapshot()
	writeDiscoveryFile(t, filepath.Dir(ledger), ActiveDecisionsPath, string(pair.Active.Source))
	writeDiscoveryFile(t, filepath.Dir(ledger), ArchivedDecisionsPath, string(pair.Archive.Source))
	return ledger
}

func TestDecisionBlockerCoherentReadLeaseAndFailureBoundaries(t *testing.T) {
	ledger := blockerDiskFixture(t)
	root := filepath.Dir(ledger)
	before := map[string]string{}
	for _, file := range []string{ActiveDecisionsPath, ArchivedDecisionsPath, "governance/index.yaml", "governance/a.yaml", "governance/b.yaml"} {
		data, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			t.Fatal(err)
		}
		before[file] = string(data)
	}
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "pair-and-workspace-change", []string{ArchivedDecisionsPath, "governance/a.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if report, err := CheckV2WorkspaceDecisionBlockers(ctx, ledger); !errors.Is(err, context.DeadlineExceeded) || report.Coverage != "" {
		t.Fatal(report, err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if report, err := CheckV2WorkspaceDecisionBlockers(lockTestContext(t), ledger); err != nil || report.UnknownReferences != 1 {
		t.Fatal(report, err)
	}
	for file, want := range before {
		data, err := os.ReadFile(filepath.Join(root, file))
		if err != nil || string(data) != want {
			t.Fatal("read modified source", file, err)
		}
	}
	for _, invalid := range []string{"", before[ActiveDecisionsPath], "schema_version: 99\ndecisions: []\n"} {
		writeDiscoveryFile(t, root, ArchivedDecisionsPath, invalid)
		if report, err := CheckV2WorkspaceDecisionBlockers(lockTestContext(t), ledger); err == nil || report.Coverage != "" {
			t.Fatal("invalid archive yielded a report", report, err)
		}
	}
	writeDiscoveryFile(t, root, ArchivedDecisionsPath, before[ArchivedDecisionsPath])
	writeDiscoveryFile(t, ledger, "b.yaml", "schema_version: 1\n")
	if report, err := CheckV2WorkspaceDecisionBlockers(lockTestContext(t), ledger); err == nil || report.Coverage != "" {
		t.Fatal("mixed workspace yielded a report", report, err)
	}
}

func TestDecisionBlockerZeroContextsCancellationAndConcurrentDetachment(t *testing.T) {
	discovery := blockerDiscovery(t)
	pair := blockerRegisters(t, true)
	for _, registers := range []*DecisionRegisters{nil, {}} {
		if report, err := CheckWorkspaceDecisionBlockers(lockTestContext(t), discovery, registers); err == nil || report.Coverage != "" {
			t.Fatal(report, err)
		}
	}
	if report, err := CheckWorkspaceDecisionBlockers(lockTestContext(t), nil, pair); err == nil || report.Coverage != "" {
		t.Fatal(report, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if report, err := CheckWorkspaceDecisionBlockers(ctx, discovery, pair); !errors.Is(err, context.Canceled) || report.Coverage != "" {
		t.Fatal(report, err)
	}
	var group sync.WaitGroup
	for range 4 {
		group.Add(1)
		go func() {
			defer group.Done()
			for range 3 {
				report, err := CheckWorkspaceDecisionBlockers(context.Background(), discovery, pair)
				if err != nil {
					t.Error(err)
					return
				}
				report.Blockers[0].Decision.Record.Rulebooks[0] = "changed"
				*report.HistoricalReferences[0].RecordedStatus = "changed"
			}
		}()
	}
	group.Wait()
}

func TestDecisionBlockerHistoryAloneAndEmptyWorkspace(t *testing.T) {
	original := blockerDiscovery(t)
	discovery := &WorkspaceDiscovery{data: cloneRecord(original.data)}
	for i := range discovery.data.Fragments {
		lines := []string{}
		for _, line := range strings.Split(string(discovery.data.Fragments[i].Source), "\n") {
			if !strings.Contains(line, "blocked_by_decisions:") {
				lines = append(lines, line)
			}
		}
		discovery.data.Fragments[i].Source = []byte(strings.Join(lines, "\n"))
	}
	report, err := CheckWorkspaceDecisionBlockers(lockTestContext(t), discovery, blockerRegisters(t, false))
	if err != nil || !report.ReferencesValid || !report.AllBlockersResolved || report.ArchivePresent || report.ReadinessEvaluated || len(report.Blockers) != 0 || len(report.HistoricalReferences) != 2 || report.UnknownReferences != 0 {
		t.Fatal(report, err)
	}
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: []\n")
	empty, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	report, err = CheckWorkspaceDecisionBlockers(lockTestContext(t), empty, blockerRegisters(t, true))
	if err != nil || !report.ReferencesValid || !report.AllBlockersResolved || report.ReadinessEvaluated || report.Blockers == nil || report.HistoricalReferences == nil || len(report.Blockers) != 0 || len(report.HistoricalReferences) != 0 {
		t.Fatal(report, err)
	}
}
