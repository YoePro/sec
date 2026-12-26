package governance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func allocateBranchPoint(t *testing.T, description string) (string, PointID) {
	t.Helper()
	ledger, _, _ := allocationFixture(t, "1", "")
	lease := allocationLease(t, ledger)
	request := allocationRequest()
	request.Description = description
	stage, preview, err := lease.StagePointAllocation(lockTestContext(t), request)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := stage.Publish(lockTestContext(t), PublishOptions{}); err != nil || !result.Committed {
		t.Fatal(result, err)
	}
	if workspace, err := CheckV2Workspace(lockTestContext(t), ledger); err != nil || workspace.Coverage() != WorkspaceIntegrityOnly {
		t.Fatal(workspace, err)
	}
	return ledger, preview.ID
}

// TestV2IndependentCheckoutMergeConflicts performs actual committed allocations
// under different lock roots. The simulated merge must reject their collision;
// neither a lock nor a local counter can coordinate unseen branch issuance.
func TestV2IndependentCheckoutMergeConflicts(t *testing.T) {
	left, leftID := allocateBranchPoint(t, "Left branch obligation")
	right, rightID := allocateBranchPoint(t, "Right branch obligation")
	if left == right || leftID != rightID || leftID.String() != "X9-000001" {
		t.Fatal("local checkout behavior changed", leftID, rightID)
	}
	leftSource, err := os.ReadFile(filepath.Join(left, "work.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	rightSource, err := os.ReadFile(filepath.Join(right, "work.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// Distinct integrations and containers retain both legitimately issued IDs.
	// Giving the right container library scope must not hide its collision.
	rightText := strings.Replace(string(rightSource), "work.integration", "right.integration", 1)
	ledger, _, _ := allocationFixture(t, "2", "")
	index := discoveryIndex(originRegistration("work.yaml", "X9", "2", "") + originRegistration("other.yaml", "B", "1", "library"))
	writeDiscoveryFile(t, ledger, "index.yaml", index)
	writeDiscoveryFile(t, ledger, "work.yaml", string(leftSource))
	writeDiscoveryFile(t, ledger, "other.yaml", rightText)
	discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range []struct {
		name  string
		check func(context.Context, *WorkspaceDiscovery) error
	}{
		{"identities", func(ctx context.Context, d *WorkspaceDiscovery) error {
			value, err := ValidateWorkspaceIdentities(ctx, d)
			if value != nil {
				t.Error("partial identity index")
			}
			return err
		}},
		{"origins", func(ctx context.Context, d *WorkspaceDiscovery) error {
			value, err := ValidateWorkspaceOrigins(ctx, d)
			if value != nil {
				t.Error("partial origin index")
			}
			return err
		}},
		{"dependencies", func(ctx context.Context, d *WorkspaceDiscovery) error {
			value, err := ValidateWorkspaceDependencies(ctx, d)
			if value != nil {
				t.Error("partial dependency graph")
			}
			return err
		}},
		{"integrity", func(ctx context.Context, d *WorkspaceDiscovery) error {
			value, err := ValidateWorkspaceIntegrity(ctx, d)
			if value != nil {
				t.Error("partial integrity certificate")
			}
			return err
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			err := operation.check(lockTestContext(t), discovery)
			if err == nil || !strings.Contains(err.Error(), "point ID repeats") || !strings.Contains(err.Error(), "work.yaml:") || !strings.Contains(err.Error(), "other.yaml:") {
				t.Fatal(err)
			}
		})
	}
	if workspace, err := CheckV2Workspace(lockTestContext(t), ledger); workspace != nil || err == nil {
		t.Fatal(workspace, err)
	}
	lease := allocationLease(t, ledger)
	if stage, preview, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest()); stage != nil || preview.ID.String() != "" || err == nil || !strings.Contains(err.Error(), "point ID repeats") {
		t.Fatal(stage, preview, err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	assertStageOriginal(t, ledger, "index.yaml", index)
	assertStageOriginal(t, ledger, "work.yaml", string(leftSource))
	assertStageOriginal(t, ledger, "other.yaml", rightText)
	// A manually changed ID with an unchanged branch counter is still invalid;
	// validation must report the counter rather than silently fixing it to three.
	renumbered := strings.Replace(rightText, rightID.String(), "X9-000002", 1)
	writeDiscoveryFile(t, ledger, "other.yaml", renumbered)
	if workspace, err := CheckV2Workspace(lockTestContext(t), ledger); workspace != nil || err == nil || !strings.Contains(err.Error(), "strictly greater than issued X9-000002") {
		t.Fatal(workspace, err)
	}
	assertStageOriginal(t, ledger, "index.yaml", index)
	assertStageOriginal(t, ledger, "other.yaml", renumbered)
}
