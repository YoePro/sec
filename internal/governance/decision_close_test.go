package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func closureRequest() DecisionClosureRequest {
	return DecisionClosureRequest{ID: "MD-010", NormativeResolutionReviewed: true, DocumentationSynchronized: true}
}
func closureFixture(t *testing.T, archivePresent bool) (string, string, string) {
	t.Helper()
	ledger := decisionArchiveFixture(t)
	root := filepath.Dir(ledger)
	active := strings.Replace(decisionRegisterFixture, "  - id: MD-010", "  # retain with full decision\n  - id: MD-010", 1)
	active += `  - id: MD-030
    area: unrelated
    rulebooks: [rules/other.md]
    description: Unrelated normative work
    classification: localized
    status: open
`
	archive := ""
	if archivePresent {
		archive = strings.Replace(decisionRegisterFixture, "MD-010", "MD-020", 1)
		writeDiscoveryFile(t, root, ArchivedDecisionsPath, archive)
	}
	writeDiscoveryFile(t, root, ActiveDecisionsPath, active)
	return ledger, active, archive
}
func closureLease(t *testing.T, ledger string) *WorkspaceLease {
	t.Helper()
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "close-decision", []string{ActiveDecisionsPath, ArchivedDecisionsPath})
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
func assertClosureSources(t *testing.T, ledger, active, archive string) {
	t.Helper()
	root := filepath.Dir(ledger)
	assertStageOriginal(t, root, ActiveDecisionsPath, active)
	if archive != "" {
		assertStageOriginal(t, root, ArchivedDecisionsPath, archive)
	} else if _, err := os.Stat(filepath.Join(root, ArchivedDecisionsPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("archive unexpectedly created", err)
	}
}

func TestDecisionClosureConfirmationsUnknownAndAlreadyArchived(t *testing.T) {
	ledger, active, archive := closureFixture(t, true)
	registers, err := ReadDecisionRegisters(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []DecisionClosureRequest{{ID: "MD-010"}, {ID: "MD-010", NormativeResolutionReviewed: true}, {ID: "MD-010", DocumentationSynchronized: true}, {ID: "MD-999", NormativeResolutionReviewed: true, DocumentationSynchronized: true}, {ID: "wrong", NormativeResolutionReviewed: true, DocumentationSynchronized: true}} {
		if preview, err := registers.PreviewDecisionClosure(request); err == nil || preview.ID != "" {
			t.Fatal(preview, err)
		}
	}
	request := closureRequest()
	request.ID = "MD-020"
	preview, err := registers.PreviewDecisionClosure(request)
	if err != nil || !preview.AlreadyArchived || len(preview.Changes) != 0 {
		t.Fatal(preview, err)
	}
	assertClosureSources(t, ledger, active, archive)
}

func TestDecisionClosurePreviewAbortCommitPayloadAndIdempotence(t *testing.T) {
	for _, archivePresent := range []bool{false, true} {
		t.Run(map[bool]string{false: "new-archive", true: "populated-archive"}[archivePresent], func(t *testing.T) {
			ledger, active, archive := closureFixture(t, archivePresent)
			registers, err := ReadDecisionRegisters(lockTestContext(t), ledger)
			if err != nil {
				t.Fatal(err)
			}
			original, err := registers.Lookup("MD-010")
			if err != nil {
				t.Fatal(err)
			}
			preview, err := registers.PreviewDecisionClosure(closureRequest())
			if err != nil || len(preview.Changes) != 2 || len(preview.Originals) != 2 || preview.AlreadyArchived || !reflect.DeepEqual(preview.Record, *original.Record) {
				t.Fatal(preview, err)
			}
			assertClosureSources(t, ledger, active, archive)
			preview.Originals[0].Data[0] = '!'
			preview.Record.Rulebooks[0] = "changed caller view"
			if registers.Snapshot().Active.Decisions[0].Rulebooks[0] != "rules/one.md" {
				t.Fatal("preview aliases authoritative record")
			}
			lease := closureLease(t, ledger)
			stage, preview, err := lease.StageDecisionClosure(lockTestContext(t), closureRequest())
			if err != nil {
				t.Fatal(err)
			}
			preview.Changes[0].Data[0] = '!'
			if err := stage.Validate(lockTestContext(t)); err != nil {
				t.Fatal("caller preview aliases stage", err)
			}
			if err := stage.Abort(); err != nil {
				t.Fatal(err)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			assertClosureSources(t, ledger, active, archive)
			lease = closureLease(t, ledger)
			stage, _, err = lease.StageDecisionClosure(lockTestContext(t), closureRequest())
			if err != nil {
				t.Fatal(err)
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if err != nil || !result.Committed {
				t.Fatal(result, err)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			current, err := ReadDecisionRegisters(lockTestContext(t), ledger)
			if err != nil {
				t.Fatal(err)
			}
			moved, err := current.Lookup("MD-010")
			if err != nil || moved.Membership != DecisionArchived || !reflect.DeepEqual(*moved.Record, *original.Record) {
				t.Fatal(moved, err)
			}
			data := current.Snapshot()
			if len(data.Active.Decisions) != 1 || data.Active.Decisions[0].ID != "MD-030" || *data.Active.LastID != "MD-900" || *data.Active.Updated != "2026-12-27" || len(data.Archive.Decisions) != 1+map[bool]int{false: 0, true: 1}[archivePresent] {
				t.Fatal(data)
			}
			if !strings.Contains(string(data.Archive.Source), "# retain with full decision") || strings.Contains(string(data.Active.Source), "# retain with full decision") {
				t.Fatal("comment detached from moved record")
			}
			beforeActive, beforeArchive := string(data.Active.Source), string(data.Archive.Source)
			lease = closureLease(t, ledger)
			stage, preview, err = lease.StageDecisionClosure(lockTestContext(t), closureRequest())
			if err != nil || stage != nil || !preview.AlreadyArchived {
				t.Fatal(stage, preview, err)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			assertClosureSources(t, ledger, beforeActive, beforeArchive)
		})
	}
}

func TestDecisionClosureRollbackBetweenRegistersAndInstalledValidation(t *testing.T) {
	for _, mode := range []string{"first-install", "last-install", "installed-validation"} {
		t.Run(mode, func(t *testing.T) {
			ledger, active, archive := closureFixture(t, true)
			lease := closureLease(t, ledger)
			stage, _, err := lease.StageDecisionClosure(lockTestContext(t), closureRequest())
			if err != nil {
				t.Fatal(err)
			}
			injected := errors.New("injected closure failure")
			fired := false
			stage.fault = func(event, file string) error {
				matches := mode == "first-install" && event == "after:install" && file == ActiveDecisionsPath || mode == "last-install" && event == "after:install" && file == ArchivedDecisionsPath || mode == "installed-validation" && event == "validate:installed"
				if matches && !fired {
					fired = true
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
					defer cancel()
					if registers, err := ReadDecisionRegisters(ctx, ledger); !errors.Is(err, context.DeadlineExceeded) || registers != nil {
						t.Fatal("reader observed partial publication", registers, err)
					}
					return injected
				}
				return nil
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if !fired || !errors.Is(err, injected) || !result.RolledBack || result.Committed {
				t.Fatal(result, err, fired)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			assertClosureSources(t, ledger, active, archive)
			registers, err := ReadDecisionRegisters(lockTestContext(t), ledger)
			if err != nil {
				t.Fatal(err)
			}
			lookup, err := registers.Lookup("MD-010")
			if err != nil || lookup.Membership != DecisionActive {
				t.Fatal(lookup, err)
			}
		})
	}
}

func TestDecisionClosureConflictingEditAndMissingArchiveDestination(t *testing.T) {
	for _, mode := range []string{"changed-active", "late-archive"} {
		t.Run(mode, func(t *testing.T) {
			ledger, active, archive := closureFixture(t, false)
			lease := closureLease(t, ledger)
			stage, _, err := lease.StageDecisionClosure(lockTestContext(t), closureRequest())
			if err != nil {
				t.Fatal(err)
			}
			if mode == "changed-active" {
				active += "# later editor\n"
				writeDiscoveryFile(t, filepath.Dir(ledger), ActiveDecisionsPath, active)
			} else {
				archive = "foreign destination"
				writeDiscoveryFile(t, filepath.Dir(ledger), ArchivedDecisionsPath, archive)
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if err == nil || result.Committed {
				t.Fatal(result, err)
			}
			if err := stage.Abort(); err != nil {
				t.Fatal(err)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			assertClosureSources(t, ledger, active, archive)
		})
	}
}

func TestDecisionClosureRejectsPartialPayloadAndWrongLease(t *testing.T) {
	ledger, active, archive := closureFixture(t, true)
	registers, err := ReadDecisionRegisters(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := registers.PreviewDecisionClosure(closureRequest())
	if err != nil {
		t.Fatal(err)
	}
	after, err := parseDecisionRegisters(preview.Changes[0].Data, preview.Changes[1].Data, true)
	if err != nil {
		t.Fatal(err)
	}
	after.archive.data.Decisions[len(after.archive.data.Decisions)-1].Description = "lost full payload"
	if err := registers.validateDecisionClosure(after, "MD-010"); err == nil {
		t.Fatal("partial record transfer passed preservation")
	}
	reader, err := AcquireWorkspaceRead(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	if stage, _, err := reader.StageDecisionClosure(lockTestContext(t), closureRequest()); err == nil || stage != nil {
		t.Fatal(stage, err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	wrong, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "wrong", []string{ActiveDecisionsPath})
	if err != nil {
		t.Fatal(err)
	}
	if stage, _, err := wrong.StageDecisionClosure(lockTestContext(t), closureRequest()); err == nil || stage != nil {
		t.Fatal(stage, err)
	}
	if err := wrong.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if stage, _, err := wrong.StageDecisionClosure(ctx, closureRequest()); !errors.Is(err, context.Canceled) || stage != nil {
		t.Fatal(stage, err)
	}
	assertClosureSources(t, ledger, active, archive)
}

func TestDecisionClosureResolvesDecisionWithoutCompletingWork(t *testing.T) {
	ledger := blockerDiskFixture(t)
	before, err := CheckV2WorkspaceDecisionBlockers(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	fragments := map[string]string{}
	for _, name := range []string{"index.yaml", "a.yaml", "b.yaml"} {
		data, err := os.ReadFile(filepath.Join(ledger, name))
		if err != nil {
			t.Fatal(err)
		}
		fragments[name] = string(data)
	}
	lease := closureLease(t, ledger)
	stage, _, err := lease.StageDecisionClosure(lockTestContext(t), closureRequest())
	if err != nil {
		t.Fatal(err)
	}
	result, err := stage.Publish(lockTestContext(t), PublishOptions{})
	if err != nil || !result.Committed {
		t.Fatal(result, err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	after, err := CheckV2WorkspaceDecisionBlockers(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	if before.ActiveReferences != 2 || after.ActiveReferences != 0 || after.ArchivedReferences != 4 || after.UnknownReferences != 1 || after.AllBlockersResolved || after.ReadinessEvaluated {
		t.Fatal(before, after)
	}
	for i, blocker := range after.Blockers {
		if blocker.PointState != before.Blockers[i].PointState {
			t.Fatal("MD closure changed point completion", blocker)
		}
	}
	for name, want := range fragments {
		data, err := os.ReadFile(filepath.Join(ledger, name))
		if err != nil || string(data) != want {
			t.Fatal("MD closure rewrote governance", name, err)
		}
	}
}
