package governance_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sec/internal/governance"
)

// This external-package contract deliberately uses no CLI package, flag parser,
// private engine helpers or replacement writer. A future adapter must be able to
// validate, query, inspect decisions and transact through this same public API.
// Contract: governance/yamlstatus-v2-implementation-plan.md — V2-11.
func TestExternalAdapterUsesSharedEngine(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	ledger := filepath.Join(root, "governance")
	if err := os.Mkdir(ledger, 0700); err != nil {
		t.Fatal(err)
	}
	index := "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments:\n  - path: work.yaml\n    owns: Adapter contract fixture\n    point_prefix: WORK\n    next_point_id: 1\n  - path: library.yaml\n    owns: Synthetic library\n    point_prefix: LIB\n    next_point_id: 1\n    implementation_scope: library\n"
	fragment := "schema_version: 2\narea: example\npurpose: Adapter contract fixture\nintegrations:\n  - id: fixture.work\n    implemented: []\n    partial: []\n    remaining: []\n"
	for path, source := range map[string]string{
		filepath.Join(ledger, "index.yaml"):           index,
		filepath.Join(ledger, "work.yaml"):            fragment,
		filepath.Join(ledger, "library.yaml"):         "schema_version: 2\narea: example\npurpose: Synthetic library\nintegrations: []\n",
		filepath.Join(root, "missing-decisions.yaml"): "schema_version: 1\ndecisions: []\n",
	} {
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if integrity, err := governance.CheckV2Workspace(ctx, ledger); err != nil || integrity.Coverage() != governance.WorkspaceIntegrityOnly {
		t.Fatal(integrity, err)
	}
	registers, err := governance.ReadDecisionRegisters(ctx, ledger)
	if err != nil {
		t.Fatal(err)
	}
	lookup, err := registers.Lookup(governance.DecisionID("MD-001"))
	if err != nil || lookup.Membership != governance.DecisionUnknown {
		t.Fatal(lookup, err)
	}
	if _, err := registers.List(true); err == nil {
		t.Fatal("missing archive became authoritative empty history")
	}
	request := governance.PointAllocationRequest{Fragment: "work.yaml", IntegrationID: "fixture.work", Description: "Exercise the shared adapter contract"}
	preview, err := governance.PreviewWorkspacePointAllocation(ctx, ledger, request)
	if err != nil || preview.ID.String() != "WORK-000001" {
		t.Fatal(preview, err)
	}
	assertSource := func(want string) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(ledger, "work.yaml"))
		if err != nil || string(got) != want {
			t.Fatal("preview changed persisted state", err)
		}
	}
	assertSource(fragment)
	lease, err := governance.AcquireWorkspaceWrite(ctx, ledger, "external-adapter-test", []string{"governance/index.yaml", "governance/work.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	stage, allocated, err := lease.StagePointAllocation(ctx, request)
	if err != nil || allocated.ID != preview.ID {
		t.Fatal(allocated, err)
	}
	publication, err := stage.Publish(ctx, governance.PublishOptions{})
	if err != nil || !publication.Committed || publication.RecoveryRequired {
		t.Fatal(publication, err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	readCounts := func() (int, int) {
		t.Helper()
		discovery, err := governance.DiscoverV2Workspace(ctx, ledger)
		if err != nil {
			t.Fatal(err)
		}
		query, err := governance.FilterWorkspaceVersions(ctx, discovery, governance.VersionFilter{})
		if err != nil {
			t.Fatal(err)
		}
		statistics, err := query.DetailedStatistics(ctx, governance.AllStatistics)
		if err != nil {
			t.Fatal(err)
		}
		report := statistics.Snapshot()
		if !report.LibraryExcludedFromCompilerTotals || report.Totals.Library.Points.Total != 0 || report.Totals.Compiler.Points.Total != 1 {
			t.Fatal(report)
		}
		return report.Totals.Compiler.Points.Remaining.Count, report.Totals.Compiler.Points.Implemented.Count
	}
	if remaining, implemented := readCounts(); remaining != 1 || implemented != 0 {
		t.Fatal(remaining, implemented)
	}
	change := governance.PointChangeRequest{Operation: "mark-done", Target: allocated.ID.String(), Now: time.Now().UTC(), Successful: true, Evidence: &governance.VerificationInput{Result: "Synthetic external adapter check passed"}}
	changePreview, err := governance.PreviewWorkspacePointChange(ctx, ledger, change)
	if err != nil || changePreview.From != "remaining" || changePreview.To != "implemented" {
		t.Fatal(changePreview, err)
	}
	if remaining, _ := readCounts(); remaining != 1 {
		t.Fatal("change preview published data")
	}
	writer, err := governance.AcquireWorkspaceWrite(ctx, ledger, "external-adapter-complete", []string{"governance/work.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	completion, _, err := writer.StagePointChange(ctx, change)
	if err != nil {
		t.Fatal(err)
	}
	publication, err = completion.Publish(ctx, governance.PublishOptions{})
	if err != nil || !publication.Committed {
		t.Fatal(publication, err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if remaining, implemented := readCounts(); remaining != 0 || implemented != 1 {
		t.Fatal(remaining, implemented)
	}
	if _, err := governance.CheckV2Workspace(ctx, ledger); err != nil {
		t.Fatal(err)
	}
}

func TestExternalAdapterGetsStructuredDiagnosticsAndCancellation(t *testing.T) {
	_, err := governance.ParseV2Fragment("fixture.yaml", []byte("schema_version: 2\nunknown_adapter_field: true\n"), nil)
	var diagnostic *governance.Diagnostic
	if err == nil || !errors.As(err, &diagnostic) || diagnostic.File != "fixture.yaml" || diagnostic.Line == 0 || diagnostic.Field == "" {
		t.Fatal("adapter requires a structured location, not CLI output parsing", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := governance.DiscoverV2Workspace(ctx, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatal("adapter cancellation lost", err)
	}
}
