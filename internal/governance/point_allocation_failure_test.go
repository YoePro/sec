package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPointAllocationRejectsInvalidWorkspaceWithoutRepair(t *testing.T) {
	for _, tc := range []struct{ name, message string }{
		{"counter-behind", "strictly greater"},
		{"unknown-origin", "unregistered origin"},
		{"duplicate", "point ID repeats"},
		{"legacy-collision", "permanent legacy alias"},
		{"missing-dependency", "existing canonical point"},
		{"cycle", "hard dependency cycle"},
		{"mixed", "mixed-schema"},
		{"unsupported", "not supported"},
		{"unregistered", "not registered"},
		{"missing", "missing"},
		{"malformed-index", "index.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledger, index, source := allocationFixture(t, "1", "")
			other := discoverySource("2")
			switch tc.name {
			case "counter-behind":
				source = identityFragment("work.integration", "remaining", "X9-000001", "")
			case "unknown-origin":
				source = identityFragment("work.integration", "remaining", "UNKNOWN-000001", "")
			case "duplicate":
				source = identityFragment("work.integration", "remaining", "B-000001", "")
				other = identityFragment("other.integration", "remaining", "B-000001", "")
			case "legacy-collision":
				source = identityFragment("work.integration", "remaining", "B-000001", "X9-000001")
			case "missing-dependency":
				source = dependencyFragment("work.integration", "remaining", "B-000001", "B-000002")
			case "cycle":
				source = dependencyFragment("work.integration", "remaining", "B-000001", "B-000002")
				other = dependencyFragment("other.integration", "remaining", "B-000002", "B-000001")
			case "mixed":
				other = discoverySource("1")
			case "unsupported":
				other = discoverySource("99")
			case "unregistered":
				writeDiscoveryFile(t, ledger, "unregistered.yaml", discoverySource("2"))
			case "malformed-index":
				index = "schema_version: [broken\n"
			}
			writeDiscoveryFile(t, ledger, "index.yaml", index)
			writeDiscoveryFile(t, ledger, "work.yaml", source)
			writeDiscoveryFile(t, ledger, "other.yaml", other)
			if tc.name == "missing" {
				if err := os.Remove(filepath.Join(ledger, "other.yaml")); err != nil {
					t.Fatal(err)
				}
			}
			lease := allocationLease(t, ledger)
			stage, preview, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
			if stage != nil || preview.ID.String() != "" || err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatal(stage, preview, err)
			}
			assertAllocationSources(t, ledger, index, source)
			if lease.Owner().Phase != "owned" {
				t.Fatal("invalid allocation started publication")
			}
		})
	}
}

func TestPointAllocationRejectsStaleInputsAndUnexpectedFiles(t *testing.T) {
	for _, external := range []bool{false, true} {
		t.Run(map[bool]string{false: "existing-input", true: "new-unregistered"}[external], func(t *testing.T) {
			ledger, index, source := allocationFixture(t, "1", "")
			lease := allocationLease(t, ledger)
			stage, _, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
			if err != nil {
				t.Fatal(err)
			}
			file := "other.yaml"
			if external {
				file = "unexpected.yaml"
			}
			writeDiscoveryFile(t, ledger, file, "schema_version: [malformed\n")
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if err == nil || result.Committed || result.CommitUncertain {
				t.Fatal(result, err)
			}
			if external && !strings.Contains(err.Error(), "unregistered fragment appeared") {
				t.Fatal(err)
			}
			if !external && !errors.Is(err, ErrInputChanged) {
				t.Fatal(err)
			}
			assertAllocationSources(t, ledger, index, source)
			if err := stage.Abort(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPointAllocationRetainsStaleBackup(t *testing.T) {
	ledger, index, source := allocationFixture(t, "1", "")
	writeDiscoveryFile(t, ledger, "work.yaml.bak", "foreign backup")
	lease := allocationLease(t, ledger)
	stage, _, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
	if stage != nil || !errors.Is(err, ErrRecoveryRequired) {
		t.Fatal(stage, err)
	}
	assertAllocationSources(t, ledger, index, source)
	assertStageOriginal(t, ledger, "work.yaml.bak", "foreign backup")
}

func TestPointAllocationTransactionalRollbackAndCommitCleanup(t *testing.T) {
	for _, phase := range []string{"rename:install", "validate:installed", "after:commit"} {
		t.Run(phase, func(t *testing.T) {
			ledger, index, source := allocationFixture(t, "1", "")
			lease := allocationLease(t, ledger)
			stage, _, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
			if err != nil {
				t.Fatal(err)
			}
			injected := errors.New("injected allocator publication failure")
			stage.fault = func(point, file string) error {
				if point == phase && (phase != "rename:install" || file == "governance/work.yaml") {
					return injected
				}
				return nil
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if !errors.Is(err, injected) {
				t.Fatal(result, err)
			}
			if phase == "after:commit" {
				if !result.Committed || !result.CleanupPending || !result.RecoveryRequired {
					t.Fatal(result)
				}
				stage.fault = nil
				if result, err := stage.FinishCleanup(); err != nil || !result.Committed {
					t.Fatal(result, err)
				}
			} else {
				if !result.RolledBack || result.Committed || result.RecoveryRequired {
					t.Fatal(result)
				}
				assertAllocationSources(t, ledger, index, source)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			lease = allocationLease(t, ledger)
			next, preview, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
			if err != nil {
				t.Fatal(err)
			}
			expected := "X9-000001"
			if phase == "after:commit" {
				expected = "X9-000002"
			}
			if preview.ID.String() != expected {
				t.Fatal("issued ID reused or rollback consumed ID", preview.ID, expected)
			}
			if err := next.Abort(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPointAllocationReaderCannotObserveHalfPublication(t *testing.T) {
	ledger, _, _ := allocationFixture(t, "1", "")
	lease := allocationLease(t, ledger)
	stage, _, err := lease.StagePointAllocation(lockTestContext(t), allocationRequest())
	if err != nil {
		t.Fatal(err)
	}
	probed := false
	stage.fault = func(point, file string) error {
		if point != "after:install" || file != "governance/index.yaml" {
			return nil
		}
		probed = true
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
		defer cancel()
		reader, err := AcquireWorkspaceRead(ctx, ledger)
		if reader != nil {
			_ = reader.Close()
			t.Error("reader entered half-published allocation")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Error(err)
		}
		return nil
	}
	result, err := stage.Publish(lockTestContext(t), PublishOptions{})
	if err != nil || !result.Committed || !probed {
		t.Fatal(result, err, probed)
	}
}

func TestPointAllocationDetectsChangesBetweenDiscoveryAndStaging(t *testing.T) {
	for _, file := range []string{"index.yaml", "work.yaml", "other.yaml"} {
		t.Run(file, func(t *testing.T) {
			ledger, _, _ := allocationFixture(t, "1", "")
			lease := allocationLease(t, ledger)
			plan, err := lease.planPointAllocation(lockTestContext(t), allocationRequest())
			if err != nil {
				t.Fatal(err)
			}
			original, err := os.ReadFile(filepath.Join(ledger, file))
			if err != nil {
				t.Fatal(err)
			}
			changed := string(original) + "# external edit after discovery\n"
			writeDiscoveryFile(t, ledger, file, changed)
			stage, err := lease.beginStaging(lockTestContext(t), plan.inputs, plan.preview.Changes, plan.validate)
			if err != nil {
				t.Fatal(err)
			}
			if err := plan.checkOriginalSnapshots(stage); !errors.Is(err, ErrInputChanged) {
				t.Fatal("would overwrite intervening edit", err)
			}
			if err := stage.Abort(); err != nil {
				t.Fatal(err)
			}
			assertStageOriginal(t, ledger, file, changed)
		})
	}
}
