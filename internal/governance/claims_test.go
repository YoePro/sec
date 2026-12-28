package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

var claimTestNow = time.Date(2026, 12, 28, 10, 0, 0, 123, time.UTC)

func claimTestStore(t *testing.T, records ...Claim) *ClaimState {
	t.Helper()
	data, err := encodeClaims(append([]Claim{}, records...))
	if err != nil {
		t.Fatal(err)
	}
	state, err := ParseClaims("claims.yaml", data, true)
	if err != nil {
		t.Fatal(err)
	}
	return state
}
func testReservation(id, by string, start time.Time) Claim {
	return Claim{id, by, start.UTC().Format(time.RFC3339Nano), start.Add(DefaultClaimLease).UTC().Format(time.RFC3339Nano)}
}
func TestClaimsStrictStoreAndDetachedSnapshot(t *testing.T) {
	valid, err := encodeClaims([]Claim{testReservation("A-000002", "Codex", claimTestNow)})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, source string }{
		{"version", strings.Replace(string(valid), "schema_version: 1", "schema_version: 2", 1)},
		{"extra", string(valid) + "extra: no\n"},
		{"wrong field", strings.Replace(string(valid), "claimant:", "owner:", 1)},
		{"invalid ID", strings.Replace(string(valid), "A-000002", "MD-010", 1)},
		{"empty owner", strings.Replace(string(valid), "claimant: Codex", "claimant: ' '", 1)},
		{"local time", strings.Replace(string(valid), "Z", "+01:00", 1)},
		{"unknown offset", strings.Replace(string(valid), "Z", "-00:00", 1)},
		{"bad time", strings.Replace(string(valid), "2026-12-28T10:00:00.000000123Z", "yesterday", 1)},
		{"reversed", strings.Replace(string(valid), "2026-12-28T12:00:00.000000123Z", "2026-12-28T09:00:00Z", 1)},
		{"null list", "schema_version: 1\nclaims: null\n"},
		{"alias", "schema_version: 1\nclaims: &x [*x]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseClaims("claims.yaml", []byte(tc.source), true); err == nil {
				t.Fatal("accepted", tc.source)
			}
		})
	}
	c := testReservation("A-000002", "Codex", claimTestNow)
	data, _ := encodeClaims([]Claim{c, c})
	if _, err := ParseClaims("claims.yaml", data, true); err == nil {
		t.Fatal("duplicate accepted")
	}
	state := claimTestStore(t, c)
	rows := state.Records()
	rows[0].Claimant = "changed"
	if state.Records()[0].Claimant != "Codex" {
		t.Fatal("mutable")
	}
	empty, err := ParseClaims("claims.yaml", nil, false)
	if err != nil || len(empty.Records()) != 0 {
		t.Fatal(empty, err)
	}
	if _, err := ParseClaims("claims.yaml", valid, false); err == nil {
		t.Fatal("absent data accepted")
	}
	// Unquoted YAML timestamps retain the exact UTC spelling; no local fallback.
	source := strings.ReplaceAll(string(valid), "\"", "")
	if _, err := ParseClaims("claims.yaml", []byte(source), true); err != nil {
		t.Fatal(err)
	}
}
func TestClaimTransitionMatrix(t *testing.T) {
	points := map[string]readinessPoint{"A-000002": {state: "partial"}, "A-000001": {state: "implemented"}}
	empty := claimTestStore(t)
	request := ClaimChangeRequest{Operation: "claim", PointID: "A-000002", Claimant: "Codex", Now: claimTestNow}
	initial, err := previewClaimChange(empty, points, request)
	if err != nil || len(initial.After) != 1 {
		t.Fatal(initial, err)
	}
	c := initial.After[0]
	end, _ := claimTime(c.ExpiresAt)
	if end.Sub(claimTestNow) != 2*time.Hour {
		t.Fatal(c)
	}
	live := claimTestStore(t, c)
	for _, tc := range []struct {
		name   string
		change func(*ClaimChangeRequest)
	}{
		{"steal", func(r *ClaimChangeRequest) { r.Claimant = "Claude" }},
		{"same owner must renew", func(r *ClaimChangeRequest) {}},
		{"implemented", func(r *ClaimChangeRequest) { r.PointID = "A-000001" }},
		{"removed", func(r *ClaimChangeRequest) { r.PointID = "A-000003" }},
		{"no identity", func(r *ClaimChangeRequest) { r.Claimant = "" }},
		{"negative lease", func(r *ClaimChangeRequest) { r.Lease = -time.Second }},
		{"zero clock", func(r *ClaimChangeRequest) { r.Now = time.Time{} }},
		{"renew nonowner", func(r *ClaimChangeRequest) { r.Operation = "renew"; r.Claimant = "Claude" }},
		{"release nonowner", func(r *ClaimChangeRequest) { r.Operation = "release"; r.Claimant = "Claude" }},
		{"renew shortened", func(r *ClaimChangeRequest) { r.Operation = "renew"; r.Lease = time.Minute }},
		{"renew rollback", func(r *ClaimChangeRequest) { r.Operation = "renew"; r.Now = claimTestNow.Add(-time.Minute) }},
		{"renew expired", func(r *ClaimChangeRequest) { r.Operation = "renew"; r.Now = end }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := request
			tc.change(&r)
			if _, err := previewClaimChange(live, points, r); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	r := request
	r.Operation = "renew"
	r.Now = claimTestNow.Add(30 * time.Minute)
	renewed, err := previewClaimChange(live, points, r)
	if err != nil || renewed.After[0].ClaimedAt != c.ClaimedAt || renewed.After[0].ExpiresAt == c.ExpiresAt {
		t.Fatal(renewed, err)
	}
	r = request
	r.Claimant = "Claude"
	r.Force = true
	forced, err := previewClaimChange(live, points, r)
	if err != nil || forced.After[0].Claimant != "Claude" {
		t.Fatal(forced, err)
	}
	r = request
	r.Claimant = "Claude"
	r.Now = end
	reclaimed, err := previewClaimChange(live, points, r)
	if err != nil || reclaimed.After[0].ClaimedAt != end.Format(time.RFC3339Nano) {
		t.Fatal(reclaimed, err)
	}
	for _, tc := range []struct {
		now       time.Time
		remaining int
	}{{end.Add(-time.Nanosecond), 1}, {end, 0}, {end.Add(time.Second), 0}, {claimTestNow.Add(-time.Hour), 1}} {
		recovered, err := previewClaimChange(live, points, ClaimChangeRequest{Operation: "recover-expired", Now: tc.now})
		if err != nil || len(recovered.After) != tc.remaining {
			t.Fatal(recovered, err)
		}
	}
	// Completed/removed claims remain owner-releasable, never renewed/recreated.
	r = request
	r.Operation = "release"
	released, err := previewClaimChange(live, map[string]readinessPoint{}, r)
	if err != nil || len(released.After) != 0 {
		t.Fatal(released, err)
	}
	if _, err := previewClaimChange(&ClaimState{}, points, request); err == nil {
		t.Fatal("zero store accepted")
	}
}
func claimWriter(t *testing.T, ledger string) *WorkspaceLease {
	t.Helper()
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "claims-test", []string{filepath.ToSlash(filepath.Join(filepath.Base(ledger), ClaimsRelativePath))})
	if err != nil {
		t.Fatal(err)
	}
	return lease
}
func publishTestClaim(t *testing.T, ledger string, request ClaimChangeRequest) {
	t.Helper()
	lease := claimWriter(t, ledger)
	stage, _, err := lease.StageClaimChange(lockTestContext(t), request)
	if err == nil && stage != nil {
		_, err = stage.Publish(lockTestContext(t), PublishOptions{})
	}
	if closeErr := lease.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
}
func TestClaimsDiskPreviewLifecycleAndExcludedState(t *testing.T) {
	ledger := blockerDiskFixture(t)
	ctx := lockTestContext(t)
	name := filepath.Join(ledger, ClaimsRelativePath)
	before, err := DiscoverV2Workspace(ctx, ledger)
	if err != nil {
		t.Fatal(err)
	}
	request := ClaimChangeRequest{Operation: "claim", PointID: "A-000002", Claimant: "Codex", Now: claimTestNow}
	preview, err := PreviewWorkspaceClaim(ctx, ledger, request)
	if err != nil || len(preview.Changes) != 1 {
		t.Fatal(preview, err)
	}
	if _, err := os.Stat(filepath.Dir(name)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview created operational directory", err)
	}
	publishTestClaim(t, ledger, request)
	report, err := ListWorkspaceClaims(ctx, ledger, claimTestNow, true)
	if err != nil || len(report.Claims) != 1 || report.Claims[0].TargetState != "partial" {
		t.Fatal(report, err)
	}
	after, err := DiscoverV2Workspace(ctx, ledger)
	if err != nil || !reflect.DeepEqual(before.Snapshot(), after.Snapshot()) {
		t.Fatal("claim leaked into discovery", err)
	}
	ended := claimTestNow.Add(DefaultClaimLease)
	report, err = ListWorkspaceClaims(ctx, ledger, ended, true)
	if err != nil || len(report.Claims) != 0 {
		t.Fatal(report, err)
	}
	report, err = ListWorkspaceClaims(ctx, ledger, ended, false)
	if err != nil || !report.Claims[0].Expired {
		t.Fatal(report, err)
	}
	original := report.Claims[0].ClaimedAt
	publishTestClaim(t, ledger, ClaimChangeRequest{Operation: "recover-expired", Now: ended})
	report, err = ListWorkspaceClaims(ctx, ledger, ended, false)
	if err != nil || len(report.Claims) != 0 {
		t.Fatal(report, err)
	}
	if original != claimTestNow.Format(time.RFC3339Nano) {
		t.Fatal(original)
	}
	// A no-op recovery publishes nothing; corrupt operational state fails closed.
	lease := claimWriter(t, ledger)
	stage, preview, err := lease.StageClaimChange(ctx, ClaimChangeRequest{Operation: "recover-expired", Now: ended})
	if err != nil || stage != nil || !preview.Unchanged {
		t.Fatal(preview, err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("broken: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ListWorkspaceClaims(ctx, ledger, ended, false); err == nil {
		t.Fatal("corruption ignored")
	}
	if _, err := ReadWorkspaceReadiness(ctx, ledger, VersionFilter{}, AllStatistics, ended); err == nil {
		t.Fatal("corrupt claims became ready")
	}
}
func TestClaimsCompetingWritersAndCoherentReader(t *testing.T) {
	ledger := blockerDiskFixture(t)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, by := range []string{"Codex", "Claude"} {
		wg.Add(1)
		go func(by string) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			lease, err := AcquireWorkspaceWrite(ctx, ledger, "claim-race", []string{"governance/" + ClaimsRelativePath})
			if err != nil {
				results <- err
				return
			}
			stage, _, err := lease.StageClaimChange(ctx, ClaimChangeRequest{Operation: "claim", PointID: "A-000002", Claimant: by, Now: claimTestNow})
			if err == nil {
				_, err = stage.Publish(ctx, PublishOptions{})
			}
			err = errors.Join(err, lease.Close())
			results <- err
		}(by)
	}
	wg.Wait()
	close(results)
	wins, losses := 0, 0
	for err := range results {
		if err == nil {
			wins++
		} else if strings.Contains(err.Error(), "reserved by") {
			losses++
		} else {
			t.Fatal(err)
		}
	}
	if wins != 1 || losses != 1 {
		t.Fatal(wins, losses)
	}
	lease := claimWriter(t, ledger)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := ListWorkspaceClaims(ctx, ledger, claimTestNow, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}
func TestClaimPublicationGuardsAndRollback(t *testing.T) {
	for _, tc := range []string{"input changed", "inventory added", "install fault"} {
		t.Run(tc, func(t *testing.T) {
			ledger := blockerDiskFixture(t)
			lease := claimWriter(t, ledger)
			ctx := lockTestContext(t)
			stage, _, err := lease.StageClaimChange(ctx, ClaimChangeRequest{Operation: "claim", PointID: "A-000002", Claimant: "Codex", Now: claimTestNow})
			if err != nil {
				t.Fatal(err)
			}
			switch tc {
			case "input changed":
				file := filepath.Join(filepath.Dir(ledger), ActiveDecisionsPath)
				data, _ := os.ReadFile(file)
				if err := os.WriteFile(file, append(data, []byte("\n# external edit\n")...), 0600); err != nil {
					t.Fatal(err)
				}
			case "inventory added":
				writeDiscoveryFile(t, ledger, "unregistered.yaml", "schema_version: 2\n")
			case "install fault":
				stage.fault = func(event, file string) error {
					if event == "after:install" {
						return errors.New("claim installation fault")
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
			if _, err := os.Stat(filepath.Join(ledger, ClaimsRelativePath)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("uncommitted claim survived", err)
			}
		})
	}
}

func TestClaimsStaleTargetsAndStorageSafety(t *testing.T) {
	ledger := blockerDiskFixture(t)
	ctx := lockTestContext(t)
	records := []Claim{testReservation("A-000001", "Codex", claimTestNow), testReservation("A-000009", "Claude", claimTestNow)}
	data, err := encodeClaims(records)
	if err != nil {
		t.Fatal(err)
	}
	writeDiscoveryFile(t, ledger, ClaimsRelativePath, string(data))
	report, err := ListWorkspaceClaims(ctx, ledger, claimTestNow, true)
	if err != nil || len(report.Claims) != 2 || report.Claims[0].TargetState != "implemented" || report.Claims[1].TargetState != "missing" {
		t.Fatal(report, err)
	}
	beforeClock, err := ListWorkspaceClaims(ctx, ledger, claimTestNow.Add(-time.Hour), false)
	if err != nil || !beforeClock.Claims[0].Active || !beforeClock.Claims[0].ClockBeforeClaim {
		t.Fatal(beforeClock, err)
	}
	publishTestClaim(t, ledger, ClaimChangeRequest{Operation: "release", PointID: "A-000009", Claimant: "Operator", Force: true, Now: claimTestNow})
	publishTestClaim(t, ledger, ClaimChangeRequest{Operation: "release", PointID: "A-000001", Claimant: "Codex", Now: claimTestNow})
	// The authorizing write set is exact, even though the workspace/MDs are inputs.
	lease, err := AcquireWorkspaceWrite(ctx, ledger, "wrong-write-set", []string{ActiveDecisionsPath})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := lease.StageClaimChange(ctx, ClaimChangeRequest{Operation: "claim", PointID: "A-000002", Claimant: "Codex", Now: claimTestNow}); err == nil {
		t.Fatal("wrong write set accepted")
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(ledger, ClaimsRelativePath)); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "claims.yaml")
	if err := os.WriteFile(outside, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ledger, ClaimsRelativePath)); err != nil {
		t.Skip("symlink unavailable", err)
	}
	if _, err := ListWorkspaceClaims(ctx, ledger, claimTestNow, false); err == nil {
		t.Fatal("symlink claims accepted")
	}
	if _, err := PreviewWorkspaceClaim(ctx, ledger, ClaimChangeRequest{Operation: "recover-expired", Now: claimTestNow}); err == nil {
		t.Fatal("symlink preview accepted")
	}
}
