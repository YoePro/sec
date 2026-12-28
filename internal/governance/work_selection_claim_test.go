package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func selectedClaimRequest(by string) SelectionClaimRequest {
	return SelectionClaimRequest{Selection: SelectionRequest{Clock: selectionClock, Sequential: true}, Claimant: by}
}
func publishSelection(t *testing.T, ledger string, request SelectionClaimRequest) SelectionClaimPreview {
	t.Helper()
	lease := claimWriter(t, ledger)
	stage, preview, err := lease.StageSelectionClaim(lockTestContext(t), request)
	if err == nil && stage != nil {
		_, err = stage.Publish(lockTestContext(t), PublishOptions{})
	}
	if closeErr := lease.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	return preview
}
func TestSelectionClaimPreviewExpiryRenewalAndExhaustion(t *testing.T) {
	ledger := selectionFixture(t)
	ctx := lockTestContext(t)
	request := selectedClaimRequest("Codex")
	original := readTestClaimBytes(t, ledger)
	preview, err := PreviewWorkspaceSelectionClaim(ctx, ledger, request)
	if err != nil || preview.Selection.Point.ID != "A-000002" || preview.Claim == nil {
		t.Fatal(preview, err)
	}
	if readTestClaimBytes(t, ledger) != original {
		t.Fatal("preview reserved work")
	}
	got := publishSelection(t, ledger, request)
	if got.Selection.Point.ID != "A-000002" || got.Claim.After[len(got.Claim.After)-1].ClaimedAt != claimTestNow.Format(time.RFC3339Nano) {
		t.Fatal(got)
	}
	// A previously shown choice is recomputed; a second writer gets another point.
	request.Claimant = "Claude"
	got = publishSelection(t, ledger, request)
	if got.Selection.Point.ID != "A-000008" {
		t.Fatal(got)
	}
	request.Claimant = "Third"
	got = publishSelection(t, ledger, request)
	if got.Selection.Point.ID != "A-000006" {
		t.Fatal(got)
	}
	original = readTestClaimBytes(t, ledger)
	got = publishSelection(t, ledger, request)
	if !got.Selection.Empty || got.Claim != nil || readTestClaimBytes(t, ledger) != original {
		t.Fatal("empty fallback", got)
	}
	// Renew the earliest selected point beyond the original expiry. At the exact
	// old boundary it remains unavailable while all other expired work is eligible.
	publishTestClaim(t, ledger, ClaimChangeRequest{Operation: "renew", PointID: "A-000002", Claimant: "Codex", Now: claimTestNow.Add(time.Hour), Lease: 3 * time.Hour})
	request.Selection.Clock = func() time.Time { return claimTestNow.Add(2 * time.Hour) }
	got = publishSelection(t, ledger, request)
	if got.Selection.Point.ID != "A-000007" {
		t.Fatal(got)
	}
	request.Selection.Clock = func() time.Time { return claimTestNow.Add(4 * time.Hour) }
	got = publishSelection(t, ledger, request)
	if got.Selection.Point.ID != "A-000007" {
		t.Fatal("exact expiry should re-enable critical point", got)
	}
	// Nonowner renewal/release and live-claim protection are shared with explicit claims.
	if _, err := PreviewWorkspaceClaim(ctx, ledger, ClaimChangeRequest{Operation: "release", PointID: "A-000002", Claimant: "Other", Now: claimTestNow}); err == nil {
		t.Fatal("stole reservation")
	}
	for _, invalid := range []SelectionClaimRequest{{Selection: request.Selection}, {Selection: request.Selection, Claimant: " ", Lease: 0}, {Selection: request.Selection, Claimant: "Codex", Lease: -time.Second}} {
		if _, err := PreviewWorkspaceSelectionClaim(ctx, ledger, invalid); err == nil {
			t.Fatal("invalid claim accepted")
		}
	}
}
func TestSelectionClaimConcurrentWritersNeverSharePoint(t *testing.T) {
	ledger := selectionFixture(t)
	type outcome struct {
		result SelectionClaimPreview
		err    error
	}
	results := make(chan outcome, 4)
	var wg sync.WaitGroup
	for _, by := range []string{"One", "Two", "Three", "Four"} {
		wg.Add(1)
		go func(by string) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			lease, err := AcquireWorkspaceWrite(ctx, ledger, "atomic-selection", []string{"governance/" + ClaimsRelativePath})
			if err != nil {
				results <- outcome{err: err}
				return
			}
			stage, result, err := lease.StageSelectionClaim(ctx, selectedClaimRequest(by))
			if err == nil && stage != nil {
				_, err = stage.Publish(ctx, PublishOptions{})
			}
			err = errors.Join(err, lease.Close())
			results <- outcome{result, err}
		}(by)
	}
	wg.Wait()
	close(results)
	seen := map[string]bool{}
	empty := 0
	for got := range results {
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.result.Selection.Empty {
			empty++
			continue
		}
		id := got.result.Selection.Point.ID
		if seen[id] {
			t.Fatal("duplicate reservation", id)
		}
		seen[id] = true
	}
	if len(seen) != 3 || empty != 1 {
		t.Fatal(seen, empty)
	}
}
func TestSelectionClaimStateChangesAndPublicationFailure(t *testing.T) {
	for _, mode := range []string{"completed before select", "removed before select", "completed after stage", "MD changed after stage", "claim changed after stage", "publication rollback"} {
		t.Run(mode, func(t *testing.T) {
			ledger := selectionFixture(t)
			ctx := lockTestContext(t)
			request := selectedClaimRequest("Codex")
			earlier, err := SelectWorkspaceWork(ctx, ledger, request.Selection)
			if err != nil || earlier.Point.ID != "A-000002" {
				t.Fatal(earlier, err)
			}
			file := filepath.Join(ledger, "a.yaml")
			source := readTestFile(t, file)
			block := "    partial:\n      - id: A-000002\n        description: Ready partial\n        priority: high\n        blocked_by_decisions: [MD-020]\n"
			changed := strings.Replace(source, block, "    partial: []\n", 1)
			if mode == "completed before select" || mode == "completed after stage" {
				changed = strings.Replace(changed, "    implemented:\n", "    implemented:\n      - id: A-000002\n        description: Completed now\n", 1)
			}
			if mode == "completed before select" || mode == "removed before select" {
				if err := os.WriteFile(file, []byte(changed), 0600); err != nil {
					t.Fatal(err)
				}
				got := publishSelection(t, ledger, request)
				if got.Selection.Point.ID != "A-000008" {
					t.Fatal("selected stale target", got)
				}
				return
			}
			original := readTestClaimBytes(t, ledger)
			lease := claimWriter(t, ledger)
			stage, _, err := lease.StageSelectionClaim(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "completed after stage":
				if err := os.WriteFile(file, []byte(changed), 0600); err != nil {
					t.Fatal(err)
				}
			case "MD changed after stage":
				writeDiscoveryFile(t, filepath.Dir(ledger), ArchivedDecisionsPath, "schema_version: 1\ndecisions: []\n")
			case "claim changed after stage":
				writeDiscoveryFile(t, ledger, ClaimsRelativePath, original+"\n# external event\n")
			case "publication rollback":
				stage.fault = func(event, file string) error {
					if event == "after:install" {
						return errors.New("selection publish failure")
					}
					return nil
				}
			}
			result, err := stage.Publish(ctx, PublishOptions{})
			if err == nil || result.Committed {
				t.Fatal(result, err)
			}
			if !result.RolledBack && !result.RecoveryRequired {
				if err := stage.Abort(); err != nil {
					t.Fatal(err)
				}
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			want := original
			if mode == "claim changed after stage" {
				want += "\n# external event\n"
			}
			if readTestClaimBytes(t, ledger) != want {
				t.Fatal("failed selection altered claims")
			}
		})
	}
}

func TestSelectionClaimReturnedPreviewIsDetached(t *testing.T) {
	ledger := selectionFixture(t)
	ctx := lockTestContext(t)
	lease := claimWriter(t, ledger)
	stage, preview, err := lease.StageSelectionClaim(ctx, selectedClaimRequest("Codex"))
	if err != nil {
		t.Fatal(err)
	}
	preview.Selection.Point.ID = "changed"
	for i := range preview.Claim.After {
		preview.Claim.After[i].Claimant = "changed"
	}
	preview.Claim.Changes[0].Data[0] = '!'
	if _, err := stage.Publish(ctx, PublishOptions{}); err != nil {
		t.Fatal("returned preview altered the staged plan", err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	listing, err := ListWorkspaceClaims(ctx, ledger, claimTestNow, true)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, claim := range listing.Claims {
		if claim.PointID == "A-000002" {
			found = claim.Claimant == "Codex"
		}
	}
	if !found {
		t.Fatal(listing)
	}
}
