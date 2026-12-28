//go:build linux

package governance

import (
	"errors"
	"os"
	"testing"
	"time"
)

func TestSelectionClaimInterruptedAgentRecovery(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(map[bool]string{false: "staged", true: "committed"}[committed], func(t *testing.T) {
			ledger := selectionFixture(t)
			ctx := lockTestContext(t)
			original := readTestClaimBytes(t, ledger)
			lease := claimWriter(t, ledger)
			stage, preview, err := lease.StageSelectionClaim(ctx, selectedClaimRequest("Interrupted agent"))
			if err != nil {
				t.Fatal(err)
			}
			if committed {
				if _, err := stage.Publish(ctx, PublishOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			// Model process exit: release descriptors but leave durable owner/journal.
			if err := stage.root.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
				t.Fatal(err)
			}
			abandonTestLease(t, lease)
			_, readErr := SelectWorkspaceWork(ctx, ledger, SelectionRequest{Clock: selectionClock})
			if !committed && !errors.Is(readErr, ErrRecoveryRequired) {
				t.Fatal("abandoned staging ignored", readErr)
			}
			if committed && readErr != nil {
				t.Fatal("clean committed publication needs no journal recovery", readErr)
			}

			if _, err := RecoverWorkspace(ctx, ledger); err != nil {
				t.Fatal(err)
			}
			if !committed {
				if readTestClaimBytes(t, ledger) != original {
					t.Fatal("staged crash published a reservation")
				}
				return
			}
			listing, err := ListWorkspaceClaims(ctx, ledger, claimTestNow, true)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, claim := range listing.Claims {
				if claim.PointID == preview.Selection.Point.ID {
					found = claim.Claimant == "Interrupted agent" && claim.ClaimedAt == claimTestNow.Format(time.RFC3339Nano)
				}
			}
			if !found {
				t.Fatal(listing)
			}
			publishTestClaim(t, ledger, ClaimChangeRequest{Operation: "recover-expired", Now: claimTestNow.Add(DefaultClaimLease)})
			got, err := SelectWorkspaceWork(ctx, ledger, SelectionRequest{Sequential: true, Clock: func() time.Time { return claimTestNow.Add(DefaultClaimLease) }})
			if err != nil || got.Point.ID != "A-000007" {
				t.Fatal(got, err)
			}
		})
	}
}
