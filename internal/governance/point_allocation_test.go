package governance

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func allocationFixture(t *testing.T, counter, scope string) (string, string, string) {
	t.Helper()
	ledger := filepath.Join(t.TempDir(), "governance")
	index := discoveryIndex(originRegistration("work.yaml", "X9", counter, scope) + originRegistration("other.yaml", "B", strings.Repeat("9", 400), ""))
	source := identityFragment("work.integration", "", "", "")
	writeDiscoveryFile(t, ledger, "index.yaml", index)
	writeDiscoveryFile(t, ledger, "work.yaml", source)
	writeDiscoveryFile(t, ledger, "other.yaml", discoverySource("2"))
	return ledger, index, source
}

func allocationLease(t *testing.T, ledger string) *WorkspaceLease {
	t.Helper()
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "allocate-point", []string{"governance/index.yaml", "governance/work.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if lease.staging != nil && lease.staging.tx == nil {
			_ = lease.staging.Abort()
		}
		if err := lease.Close(); err != nil {
			_ = lease.guard.Close()
		}
	})
	return lease
}

func allocationRequest() PointAllocationRequest {
	return PointAllocationRequest{Fragment: "work.yaml", IntegrationID: "work.integration", Description: "New obligation: retain exact text\nand its second line\n"}
}

func assertAllocationSources(t *testing.T, ledger, index, source string) {
	t.Helper()
	assertStageOriginal(t, ledger, "index.yaml", index)
	assertStageOriginal(t, ledger, "work.yaml", source)
}

func TestPointAllocationPreviewAbortAndCommit(t *testing.T) {
	for _, scope := range []string{"compiler", "library"} {
		t.Run(scope, func(t *testing.T) {
			ledger, index, source := allocationFixture(t, "1", scope)
			lease := allocationLease(t, ledger)
			dateBefore := time.Now().UTC().Format("2006-01-02")
			stage, preview, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
			if err != nil || preview.ID.String() != "X9-000001" || preview.PreviousCounter.String() != "1" || preview.NextCounter.String() != "2" || len(preview.Changes) != 2 {
				t.Fatal(stage, preview, err)
			}
			if preview.Created.String() != dateBefore && preview.Created.String() != time.Now().UTC().Format("2006-01-02") {
				t.Fatal("fabricated creation date", preview.Created)
			}
			assertAllocationSources(t, ledger, index, source)
			preview.Changes[0].Data[0] = '!'
			if err := stage.Validate(lockTestContext(t)); err != nil {
				t.Fatal("preview aliases staged bytes", err)
			}
			if err := stage.Abort(); err != nil {
				t.Fatal(err)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			assertAllocationSources(t, ledger, index, source)
			lease = allocationLease(t, ledger)
			stage, preview, err = lease.StagePointAllocation(lockTestContext(t), allocationRequest())
			if err != nil || preview.ID.String() != "X9-000001" {
				t.Fatal(preview, err)
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if err != nil || !result.Committed || result.RecoveryRequired {
				t.Fatal(result, err)
			}
			discovery, err := DiscoverV2Workspace(lockTestContext(t), ledger)
			if err != nil {
				t.Fatal(err)
			}
			origins, err := ValidateWorkspaceOrigins(lockTestContext(t), discovery)
			if err != nil || origins.Snapshot().Origins[0].Fragment.NextPointID.String() != "2" {
				t.Fatal(origins, err)
			}
			fragment, err := ParseV2Fragment("work.yaml", discovery.data.Fragments[1].Source, &Index{data: discovery.data.Index})
			if err != nil {
				t.Fatal(err)
			}
			point := fragment.Snapshot().Integrations[0].Remaining[0]
			if point.ID.String() != "X9-000001" || point.Description != allocationRequest().Description || point.Created == nil || point.Created.String() != preview.Created.String() || point.Completed != nil || point.ImplementedIn != nil || len(point.Verifications) != 0 {
				t.Fatal(point)
			}
			lease = allocationLease(t, ledger)
			stage, preview, err = lease.StagePointAllocation(lockTestContext(t), allocationRequest())
			if err != nil || preview.ID.String() != "X9-000002" {
				t.Fatal(preview, err)
			}
			if result, err := stage.Publish(lockTestContext(t), PublishOptions{}); err != nil || !result.Committed {
				t.Fatal(result, err)
			}
		})
	}
}

func TestPointAllocationExactCounterBoundaries(t *testing.T) {
	for _, counter := range []string{"999999", "1000000", "18446744073709551616", strings.Repeat("9", 400)} {
		t.Run(counter[:6], func(t *testing.T) {
			ledger, _, _ := allocationFixture(t, counter, "")
			lease := allocationLease(t, ledger)
			stage, preview, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
			n, _ := new(big.Int).SetString(counter, 10)
			next := n.Add(n, big.NewInt(1)).String()
			if err != nil || preview.ID.String() != "X9-"+counter || preview.NextCounter.String() != next {
				t.Fatal(preview, err)
			}
			if result, err := stage.Publish(lockTestContext(t), PublishOptions{}); err != nil || !result.Committed {
				t.Fatal(result, err)
			}
		})
	}
}

func TestPointAllocationWriterLeaseAndRequestChecks(t *testing.T) {
	ledger, index, source := allocationFixture(t, "1", "")
	reader, err := AcquireWorkspaceRead(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	if stage, _, err := reader.StagePointAllocation(lockTestContext(t), allocationRequest()); stage != nil || err == nil {
		t.Fatal(stage, err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	lease := allocationLease(t, ledger)
	for _, request := range []PointAllocationRequest{
		{Fragment: "../work.yaml", IntegrationID: "work.integration", Description: "text"},
		{Fragment: "work.yaml", IntegrationID: "", Description: "text"},
		{Fragment: "work.yaml", IntegrationID: "work.integration", Description: " \n"},
		{Fragment: "work.yaml", IntegrationID: "not.found", Description: "text"},
	} {
		stage, preview, err := lease.StagePointAllocation(lockTestContext(t), request)
		if stage != nil || preview.ID.String() != "" || err == nil {
			t.Fatal(stage, preview, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if stage, _, err := lease.StagePointAllocation(ctx, allocationRequest()); stage != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(stage, err)
	}
	assertAllocationSources(t, ledger, index, source)
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if stage, _, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest()); stage != nil || err == nil {
		t.Fatal(stage, err)
	}
	wrong, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "wrong-affected", []string{"governance/index.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	defer wrong.Close()
	if stage, _, err := wrong.StagePointAllocation(lockTestContext(t), allocationRequest()); stage != nil || err == nil {
		t.Fatal(stage, err)
	}
}

func TestPointAllocationConcurrentWriters(t *testing.T) {
	ledger, _, _ := allocationFixture(t, "1", "")
	results := make(chan string, 2)
	problems := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "allocate-point", []string{"governance/index.yaml", "governance/work.yaml"})
			if err != nil {
				problems <- err
				return
			}
			defer lease.Close()
			stage, preview, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
			if err != nil {
				problems <- err
				return
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if err != nil || !result.Committed {
				problems <- fmt.Errorf("publication %+v: %v", result, err)
				return
			}
			results <- preview.ID.String()
		}()
	}
	wg.Wait()
	close(results)
	close(problems)
	for err := range problems {
		t.Error(err)
	}
	seen := map[string]bool{}
	for id := range results {
		if seen[id] {
			t.Error("duplicate allocation", id)
		}
		seen[id] = true
	}
	if !seen["X9-000001"] || !seen["X9-000002"] {
		t.Fatal(seen)
	}
}

func TestPointAllocationPreservesExistingRecords(t *testing.T) {
	ledger, index, _ := allocationFixture(t, "10", "")
	source := identityFragment("work.integration", "partial", "X9-000001", "old.permanent")
	source += "    notes:\n      - kind: general\n        text: Historical information\n    verifications:\n      - result: Historical evidence with no invented date\n"
	writeDiscoveryFile(t, ledger, "work.yaml", source)
	// The highest issued origin number has moved into an arbitrary other module.
	writeDiscoveryFile(t, ledger, "other.yaml", identityFragment("other.integration", "implemented", "X9-000009", ""))
	lease := allocationLease(t, ledger)
	stage, preview, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
	if err != nil || preview.ID.String() != "X9-000010" {
		t.Fatal(preview, err)
	}
	assertAllocationSources(t, ledger, index, source)
	if result, err := stage.Publish(lockTestContext(t), PublishOptions{KeepBackups: true}); err != nil || !result.Committed {
		t.Fatal(result, err)
	}
	data, err := os.ReadFile(filepath.Join(ledger, "work.yaml"))
	if err != nil || !strings.Contains(string(data), "old.permanent") || !strings.Contains(string(data), "Historical evidence with no invented date") {
		t.Fatal(string(data), err)
	}
	assertStageOriginal(t, ledger, "index.yaml.bak", index)
	assertStageOriginal(t, ledger, "work.yaml.bak", source)
}
