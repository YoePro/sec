package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestWorkspaceIntegrityCompositionAndDetachedSnapshot(t *testing.T) {
	ledger := filepath.Join(t.TempDir(), "governance")
	index := discoveryIndex(originRegistration("a.yaml", "A", "3", "") + originRegistration("b.yaml", "B", "1", "library"))
	a := dependencyFragment("a.integration", "remaining", "A-000001", "A-000002")
	b := identityFragment("b.integration", "implemented", "A-000002", "historical.second")
	writeDiscoveryFile(t, ledger, "index.yaml", index)
	writeDiscoveryFile(t, ledger, "a.yaml", a)
	writeDiscoveryFile(t, ledger, "b.yaml", b)
	workspace, err := CheckV2Workspace(lockTestContext(t), ledger)
	if err != nil || workspace.Coverage() != WorkspaceIntegrityOnly {
		t.Fatal(workspace, err)
	}
	if workspace.origins.identities != workspace.dependencies.identities {
		t.Fatal("composed parallel identity indexes")
	}
	snapshot := workspace.Snapshot()
	if len(snapshot.Identities.Points) != 2 || snapshot.Origins.Origins[0].CurrentPoints != 2 || len(snapshot.Dependencies.Edges) != 1 || snapshot.Index.Fragments[1].ImplementationScope != LibraryScope {
		t.Fatal(snapshot)
	}
	if snapshot.Origins.Origins[0].HighestIssued.Location.File != "b.yaml" || snapshot.Index.Fragments[0].NextPointID.String() != "3" {
		t.Fatal("lost moved origin", snapshot)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			data := workspace.Snapshot()
			data.Index.Fragments[0].Path = "changed.yaml"
			data.Identities.Points[0].Location.File = "changed.yaml"
			data.Origins.Origins[0].HighestIssued.ID = PointID{}
			data.Dependencies.Edges[0].To = PointID{}
		}()
	}
	wg.Wait()
	if workspace.Snapshot().Origins.Origins[0].HighestIssued.ID.String() != "A-000002" || workspace.Snapshot().Index.Fragments[0].Path != "a.yaml" || workspace.Snapshot().Dependencies.Edges[0].To.String() != "A-000002" {
		t.Fatal("composite snapshot aliases validated facts")
	}
	assertStageOriginal(t, ledger, "index.yaml", index)
	assertStageOriginal(t, ledger, "a.yaml", a)
	assertStageOriginal(t, ledger, "b.yaml", b)
}

func TestWorkspaceIntegrityDoesNotUpgradeNarrowCoverage(t *testing.T) {
	for _, issue := range []string{"counter", "dependency"} {
		t.Run(issue, func(t *testing.T) {
			registrations := originRegistration("a.yaml", "A", "1", "")
			source := identityFragment("a.integration", "remaining", "A-000001", "")
			if issue == "dependency" {
				registrations = originRegistration("a.yaml", "A", "2", "")
				source = dependencyFragment("a.integration", "remaining", "A-000001", "A-000002")
			}
			discovery := originDiscovery(t, registrations, map[string]string{"a.yaml": source})
			identities, err := ValidateWorkspaceIdentities(lockTestContext(t), discovery)
			if err != nil || identities.Coverage() != WorkspaceIdentitiesOnly {
				t.Fatal(identities, err)
			}
			workspace, err := ValidateWorkspaceIntegrity(lockTestContext(t), discovery)
			if workspace != nil || err == nil {
				t.Fatal("narrow validation became global success", workspace, err)
			}
			if identities.Coverage() != WorkspaceIdentitiesOnly || discovery.Coverage() != RegistryDiscoveryOnly {
				t.Fatal("mutated a narrower certificate")
			}
		})
	}
}

func TestWorkspaceIntegrityRefusesIncompleteAndUnsupportedSources(t *testing.T) {
	for _, tc := range []struct{ name, message string }{
		{"missing-index", "missing"},
		{"malformed-index", "index.yaml"},
		{"wrong-index-type", "must be a sequence"},
		{"v1-index", "schema version 2"},
		{"unsupported-index", "not supported"},
		{"unsupported-fragment", "not supported"},
		{"mixed", "mixed-schema"},
		{"missing-fragment", "missing"},
		{"unregistered", "not registered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledger, index, source := allocationFixture(t, "1", "")
			switch tc.name {
			case "malformed-index":
				index = "schema_version: [broken\n"
				writeDiscoveryFile(t, ledger, "index.yaml", index)
			case "wrong-index-type":
				index = "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: wrong\n"
				writeDiscoveryFile(t, ledger, "index.yaml", index)
			case "v1-index":
				index = strings.Replace(index, "schema_version: 2", "schema_version: 1", 1)
				writeDiscoveryFile(t, ledger, "index.yaml", index)
			case "unsupported-index":
				index = strings.Replace(index, "schema_version: 2", "schema_version: 99", 1)
				writeDiscoveryFile(t, ledger, "index.yaml", index)
			case "unsupported-fragment":
				writeDiscoveryFile(t, ledger, "other.yaml", discoverySource("99"))
			case "mixed":
				writeDiscoveryFile(t, ledger, "other.yaml", discoverySource("1"))
			case "missing-fragment":
				if err := os.Remove(filepath.Join(ledger, "other.yaml")); err != nil {
					t.Fatal(err)
				}
			case "unregistered":
				writeDiscoveryFile(t, ledger, "unexpected.yaml", discoverySource("2"))
			case "missing-index":
				if err := os.Remove(filepath.Join(ledger, "index.yaml")); err != nil {
					t.Fatal(err)
				}
			}
			workspace, err := CheckV2Workspace(lockTestContext(t), ledger)
			if workspace != nil || err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatal(workspace, err)
			}
			// Explicit standalone inspection remains local, never a global fallback.
			standalone, err := ParseV2Fragment("work.yaml", []byte(source), nil)
			if err != nil || standalone.Coverage() != FragmentLocal {
				t.Fatal(standalone, err)
			}
			lease := allocationLease(t, ledger)
			stage, preview, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
			if stage != nil || preview.ID.String() != "" || err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatal(stage, preview, err)
			}
			if lease.Owner().Phase != "owned" {
				t.Fatal("failed global check started a transaction")
			}
			if tc.name != "missing-index" {
				assertStageOriginal(t, ledger, "index.yaml", index)
			} else if _, err := os.Stat(filepath.Join(ledger, "index.yaml")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("recreated missing registry", err)
			}
			assertStageOriginal(t, ledger, "work.yaml", source)
		})
	}
}

func TestWorkspaceIntegrityEmptyAndCancelled(t *testing.T) {
	ledger := t.TempDir()
	writeDiscoveryFile(t, ledger, "index.yaml", "schema_version: 2\ndefault_target_version: \"0.1.1\"\nfragments: []\n")
	workspace, err := CheckV2Workspace(lockTestContext(t), ledger)
	if err != nil || workspace.Coverage() != WorkspaceIntegrityOnly || len(workspace.Snapshot().Identities.Points) != 0 || workspace.Snapshot().Dependencies.Edges == nil {
		t.Fatal(workspace, err)
	}
	for _, discovery := range []*WorkspaceDiscovery{nil, {}} {
		if workspace, err := ValidateWorkspaceIntegrity(lockTestContext(t), discovery); workspace != nil || !errors.Is(err, ErrIdentityCoverage) {
			t.Fatal(workspace, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if workspace, err := CheckV2Workspace(ctx, ledger); workspace != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(workspace, err)
	}
	if workspace, err := ValidateWorkspaceIntegrity(ctx, nil); workspace != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(workspace, err)
	}
}
