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

const decisionRegisterFixture = `schema_version: 1
updated: "2026-12-27"
last_id: MD-900
purpose: Normative gaps
classification_scale:
  blocking: Cannot proceed
  localized: Narrow gap
decisions:
  - id: MD-010
    area: example
    rulebooks: [rules/one.md, "dedicated book (not yet written)"]
    description: |
      Preserve exact text: and punctuation.
      including this line.
    classification: architectural
    status: decided-implementation-pending
`

func decisionArchiveFixture(t *testing.T) string {
	t.Helper()
	ledger := filepath.Join(t.TempDir(), "governance")
	if err := os.MkdirAll(ledger, 0700); err != nil {
		t.Fatal(err)
	}
	writeDiscoveryFile(t, filepath.Dir(ledger), ActiveDecisionsPath, decisionRegisterFixture)
	return ledger
}

func TestDecisionRegisterActualSchemaAndSourcePreservation(t *testing.T) {
	register, err := ParseDecisionRegister(ActiveDecisionsPath, []byte(decisionRegisterFixture))
	if err != nil {
		t.Fatal(err)
	}
	data := register.Snapshot()
	if data.LastID == nil || *data.LastID != "MD-900" || data.Updated == nil || *data.Updated != "2026-12-27" || data.Decisions[0].Classification != "architectural" || data.Decisions[0].Status != "decided-implementation-pending" || len(data.ClassificationScale) != 2 || string(data.Source) != decisionRegisterFixture || data.Decisions[0].Description != "Preserve exact text: and punctuation.\nincluding this line.\n" {
		t.Fatal(data)
	}
	data.Decisions[0].Rulebooks[0] = "changed"
	data.Source[0] = '!'
	*data.LastID = "MD-999"
	data.ClassificationScale[0].Description = "changed"
	again := register.Snapshot()
	if again.Decisions[0].Rulebooks[0] != "rules/one.md" || string(again.Source) != decisionRegisterFixture || *again.LastID != "MD-900" || again.ClassificationScale[0].Description != "Cannot proceed" {
		t.Fatal("snapshot aliases model", again)
	}
	for _, source := range []string{
		strings.Replace(decisionRegisterFixture, "schema_version: 1", "schema_version: 2", 1),
		strings.Replace(decisionRegisterFixture, "classification: architectural", "classification: false", 1),
		strings.Replace(decisionRegisterFixture, "    area: example\n", "", 1),
		strings.Replace(decisionRegisterFixture, "status: decided-implementation-pending", "status: open\n    new_field: must not be dropped", 1),
		strings.Replace(decisionRegisterFixture, "last_id: MD-900", "last_id: wrong", 1),
		strings.Replace(decisionRegisterFixture, "updated: \"2026-12-27\"", "updated: false", 1),
		strings.Replace(decisionRegisterFixture, "id: MD-010", "id: A-000001", 1),
		decisionRegisterFixture + "---\nother: document\n",
	} {
		if result, err := ParseDecisionRegister(ActiveDecisionsPath, []byte(source)); err == nil || result != nil {
			t.Fatal("invalid model accepted", source, result, err)
		}
	}
}

func TestDecisionRegisterPairMembershipAndUniqueness(t *testing.T) {
	registers, err := parseDecisionRegisters([]byte(decisionRegisterFixture), nil, false)
	if err != nil || registers.Coverage() != DecisionRegistersOnly || registers.Snapshot().ArchivePresent || registers.Snapshot().Archive != nil {
		t.Fatal(registers, err)
	}
	archived := strings.Replace(decisionRegisterFixture, "MD-010", "MD-020", 1)
	registers, err = parseDecisionRegisters([]byte(decisionRegisterFixture), []byte(archived), true)
	if err != nil || !registers.Snapshot().ArchivePresent || len(registers.Snapshot().Archive.Decisions) != 1 {
		t.Fatal(registers, err)
	}
	// Location, not a stored open/pending word, distinguishes active/archive.
	if registers.Snapshot().Archive.Decisions[0].Status != "decided-implementation-pending" {
		t.Fatal(registers.Snapshot())
	}
	if result, err := parseDecisionRegisters([]byte(decisionRegisterFixture), []byte(decisionRegisterFixture), true); err == nil || result != nil || !strings.Contains(err.Error(), "MD-010") {
		t.Fatal(result, err)
	}
	if result, err := parseDecisionRegisters([]byte(decisionRegisterFixture), []byte(""), true); err == nil || result != nil {
		t.Fatal(result, err)
	}
}

func TestDecisionIdentityCompatibilityProjection(t *testing.T) {
	source := []byte("decisions:\n - id: MD-010\n   status: decided-implementation-pending\n - id: MD-099\n   todo: [historical, metadata]\n")
	actual, err := DecisionIdentities(ActiveDecisionsPath, source)
	if err != nil || !reflect.DeepEqual(actual, []DecisionID{"MD-010", "MD-099"}) {
		t.Fatal(actual, err)
	}
	if _, err := ParseDecisionRegister(ActiveDecisionsPath, source); err == nil {
		t.Fatal("minimal compatibility projection certified a full schema")
	}
	for _, source := range []string{"decisions: [wrong]", "decisions: [{id: MD-010}, {id: MD-010}]", "decisions: [{id: wrong}]", "decisions: {}"} {
		if _, err := DecisionIdentities(ActiveDecisionsPath, []byte(source)); err == nil {
			t.Fatal(source)
		}
	}
}

func TestDecisionArchivePreviewAbortCommitAndExistingNoop(t *testing.T) {
	ledger := decisionArchiveFixture(t)
	root := filepath.Dir(ledger)
	registers, err := ReadDecisionRegisters(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := registers.DecisionArchiveInitialization()
	if err != nil || preview.AlreadyExists || !strings.Contains(preview.Content, "decisions: []") {
		t.Fatal(preview, err)
	}
	if _, err := os.Stat(filepath.Join(root, ArchivedDecisionsPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preview created archive", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "init-archive", []string{ArchivedDecisionsPath})
		if err != nil {
			t.Fatal(err)
		}
		stage, preview, err := lease.StageDecisionArchiveInitialization(lockTestContext(t))
		if err != nil || stage == nil || preview.AlreadyExists {
			t.Fatal(stage, preview, err)
		}
		if attempt == 0 {
			if err := stage.Abort(); err != nil {
				t.Fatal(err)
			}
		} else {
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if err != nil || !result.Committed {
				t.Fatal(result, err)
			}
		}
		if err := lease.Close(); err != nil {
			t.Fatal(err)
		}
		assertStageOriginal(t, root, ActiveDecisionsPath, decisionRegisterFixture)
	}
	registers, err = ReadDecisionRegisters(lockTestContext(t), ledger)
	if err != nil || !registers.Snapshot().ArchivePresent || len(registers.Snapshot().Archive.Decisions) != 0 || registers.Snapshot().Archive.Updated != nil || registers.Snapshot().Archive.LastID != nil {
		t.Fatal(registers, err)
	}
	archived := strings.Replace(decisionRegisterFixture, "MD-010", "MD-020", 1)
	writeDiscoveryFile(t, root, ArchivedDecisionsPath, archived)
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "init-archive", []string{ArchivedDecisionsPath})
	if err != nil {
		t.Fatal(err)
	}
	stage, preview, err := lease.StageDecisionArchiveInitialization(lockTestContext(t))
	if err != nil || stage != nil || !preview.AlreadyExists {
		t.Fatal(stage, preview, err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	assertStageOriginal(t, root, ArchivedDecisionsPath, archived)
}

func TestDecisionArchiveConflictAndRollbackPreserveActive(t *testing.T) {
	for _, mode := range []string{"changed-active", "late-archive", "after-install"} {
		t.Run(mode, func(t *testing.T) {
			ledger := decisionArchiveFixture(t)
			root := filepath.Dir(ledger)
			lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "init-archive", []string{ArchivedDecisionsPath})
			if err != nil {
				t.Fatal(err)
			}
			stage, _, err := lease.StageDecisionArchiveInitialization(lockTestContext(t))
			if err != nil {
				t.Fatal(err)
			}
			wantActive := decisionRegisterFixture
			wantArchive := ""
			switch mode {
			case "changed-active":
				wantActive = decisionRegisterFixture + "# later editor\n"
				writeDiscoveryFile(t, root, ActiveDecisionsPath, wantActive)
			case "late-archive":
				wantArchive = "foreign file"
				writeDiscoveryFile(t, root, ArchivedDecisionsPath, wantArchive)
			case "after-install":
				stage.fault = func(event, file string) error {
					if event == "after:install" && file == ArchivedDecisionsPath {
						return errors.New("injected installed failure")
					}
					return nil
				}
			}
			result, err := stage.Publish(lockTestContext(t), PublishOptions{})
			if err == nil || result.Committed {
				t.Fatal(result, err)
			}
			if mode == "after-install" {
				if !result.RolledBack {
					t.Fatal(result)
				}
			} else if err := stage.Abort(); err != nil {
				t.Fatal(err)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			assertStageOriginal(t, root, ActiveDecisionsPath, wantActive)
			if wantArchive != "" {
				assertStageOriginal(t, root, ArchivedDecisionsPath, wantArchive)
			} else if _, err := os.Stat(filepath.Join(root, ArchivedDecisionsPath)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed init left archive", err)
			}
		})
	}
}

func TestDecisionRegisterReadLockAndConcurrentSnapshots(t *testing.T) {
	ledger := decisionArchiveFixture(t)
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "hold", []string{ArchivedDecisionsPath})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if result, err := ReadDecisionRegisters(ctx, ledger); result != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(result, err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	registers, err := ReadDecisionRegisters(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for range 4 {
		group.Add(1)
		go func() {
			defer group.Done()
			for range 3 {
				copy := registers.Snapshot()
				copy.Active.Decisions[0].Rulebooks[0] = "changed"
				copy.Active.Source[0] = '!'
			}
		}()
	}
	group.Wait()
	if registers.Snapshot().Active.Decisions[0].Rulebooks[0] != "rules/one.md" {
		t.Fatal("concurrent snapshots mutated register")
	}
}

func TestDecisionArchiveRequiresValidExclusiveLease(t *testing.T) {
	ledger := decisionArchiveFixture(t)
	reader, err := AcquireWorkspaceRead(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	if stage, _, err := reader.StageDecisionArchiveInitialization(lockTestContext(t)); err == nil || stage != nil {
		t.Fatal(stage, err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	wrong, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "wrong", []string{ActiveDecisionsPath})
	if err != nil {
		t.Fatal(err)
	}
	if stage, _, err := wrong.StageDecisionArchiveInitialization(lockTestContext(t)); err == nil || stage != nil {
		t.Fatal(stage, err)
	}
	if err := wrong.Close(); err != nil {
		t.Fatal(err)
	}
	if stage, _, err := wrong.StageDecisionArchiveInitialization(lockTestContext(t)); err == nil || stage != nil {
		t.Fatal(stage, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if stage, _, err := wrong.StageDecisionArchiveInitialization(ctx); !errors.Is(err, context.Canceled) || stage != nil {
		t.Fatal(stage, err)
	}
}
