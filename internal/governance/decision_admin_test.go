package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func adminRecord(id DecisionID) DecisionRecord {
	return DecisionRecord{ID: id, Area: "example", Rulebooks: []string{"rules/one.md"}, Description: "A new normative gap\nwith exact text\n", Classification: "architectural", Status: "open"}
}

func TestDecisionListShowDefaultActiveAndExplicitArchive(t *testing.T) {
	pair := blockerRegisters(t, true)
	active, err := pair.List(false)
	if err != nil || len(active) != 1 || active[0].ID != "MD-010" || active[0].Membership != DecisionActive {
		t.Fatal(active, err)
	}
	archived, err := pair.List(true)
	if err != nil || len(archived) != 1 || archived[0].ID != "MD-020" || archived[0].Membership != DecisionArchived {
		t.Fatal(archived, err)
	}
	if _, err := pair.Show("MD-020", false); err == nil || !strings.Contains(err.Error(), "-archive") {
		t.Fatal(err)
	}
	if _, err := pair.Show("MD-010", true); err == nil {
		t.Fatal("active record shown as archive")
	}
	if _, err := pair.Show("MD-999", false); err == nil {
		t.Fatal("unknown record shown as active")
	}
	if _, err := blockerRegisters(t, false).List(true); err == nil {
		t.Fatal("missing archive became empty history")
	}
	active[0].Record.Rulebooks[0] = "changed"
	again, err := pair.Show("MD-010", false)
	if err != nil || again.Record.Rulebooks[0] != "rules/one.md" {
		t.Fatal(again, err)
	}
}

func TestDecisionAddHighWaterPreservationAndNoGapReuse(t *testing.T) {
	ledger := decisionArchiveFixture(t)
	registers, err := ReadDecisionRegisters(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []DecisionID{"MD-010", "MD-020", "MD-899", "MD-0900"} {
		if _, err := registers.PreviewDecisionChange(DecisionChangeRequest{Operation: "add", ID: id, Record: adminRecord(id)}); err == nil {
			t.Fatal("reused high-water history/gap", id)
		}
	}
	for _, id := range []DecisionID{"MD-901", DecisionID("MD-" + strings.Repeat("9", 120))} {
		request := DecisionChangeRequest{Operation: "add", ID: id, Record: adminRecord(id)}
		preview, err := registers.PreviewDecisionChange(request)
		if err != nil || len(preview.Changes) != 1 || preview.Unchanged {
			t.Fatal(preview, err)
		}
		after, err := parseDecisionRegisters(preview.Changes[0].Data, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		data := after.Snapshot()
		if *data.Active.LastID != id || len(data.Active.Decisions) != 2 || !reflect.DeepEqual(data.Active.Decisions[0], registers.Snapshot().Active.Decisions[0]) || !reflect.DeepEqual(data.Active.Decisions[1], request.Record) || data.ArchivePresent || *data.Active.Updated != "2026-12-27" {
			t.Fatal(data)
		}
	}
	without := strings.Replace(decisionRegisterFixture, "last_id: MD-900\n", "", 1)
	pair, err := parseDecisionRegisters([]byte(without), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pair.PreviewDecisionChange(DecisionChangeRequest{Operation: "add", ID: "MD-901", Record: adminRecord("MD-901")}); err == nil {
		t.Fatal("inferred missing high-water mark")
	}
}

func TestDecisionEditIdentityActiveMembershipCommentsAndUnchanged(t *testing.T) {
	ledger, _, _ := closureFixture(t, true)
	pair, err := ReadDecisionRegisters(lockTestContext(t), ledger)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := pair.Lookup("MD-010")
	record := cloneRecord(*old.Record)
	record.Description = "New exact description\n"
	record.Status = "closed"
	request := DecisionChangeRequest{Operation: "edit", ID: "MD-010", Record: record}
	preview, err := pair.PreviewDecisionChange(request)
	if err != nil {
		t.Fatal(err)
	}
	after, err := parseDecisionRegisters(preview.Changes[0].Data, pair.Snapshot().Archive.Source, true)
	if err != nil {
		t.Fatal(err)
	}
	found, err := after.Lookup("MD-010")
	if err != nil || found.Membership != DecisionActive || found.Record.Status != "closed" || !reflect.DeepEqual(*found.Record, record) || !strings.Contains(string(after.active.data.Source), "# retain with full decision") {
		t.Fatal(found, err)
	}
	if !reflect.DeepEqual(pair.archive.Snapshot(), after.archive.Snapshot()) || *after.active.data.LastID != "MD-900" {
		t.Fatal("edit changed unrelated history")
	}
	request.Record.ID = "MD-011"
	if _, err := pair.PreviewDecisionChange(request); err == nil {
		t.Fatal("ID renamed")
	}
	archived, _ := pair.Lookup("MD-020")
	if _, err := pair.PreviewDecisionChange(DecisionChangeRequest{Operation: "edit", ID: "MD-020", Record: *archived.Record}); err == nil {
		t.Fatal("archived record edited")
	}
	same, err := pair.PreviewDecisionChange(DecisionChangeRequest{Operation: "edit", ID: "MD-010", Record: *old.Record})
	if err != nil || !same.Unchanged || len(same.Changes) != 0 {
		t.Fatal(same, err)
	}
	if _, err := ParseDecisionRecord("record.yaml", []byte("id: MD-901\n")); err == nil {
		t.Fatal("incomplete authoring record accepted")
	}
}

func TestDecisionChangeStageCommitAbortConflictAndRollback(t *testing.T) {
	for _, mode := range []string{"commit", "abort", "conflict", "archive-conflict", "rollback"} {
		t.Run(mode, func(t *testing.T) {
			ledger := decisionArchiveFixture(t)
			root := filepath.Dir(ledger)
			lease := adminLease(t, ledger)
			request := DecisionChangeRequest{Operation: "add", ID: "MD-901", Record: adminRecord("MD-901")}
			stage, preview, err := lease.StageDecisionChange(lockTestContext(t), request)
			if err != nil {
				t.Fatal(err)
			}
			preview.Changes[0].Data[0] = '!'
			if err := stage.Validate(lockTestContext(t)); err != nil {
				t.Fatal("preview aliases staged data", err)
			}
			active := decisionRegisterFixture
			archive := ""
			switch mode {
			case "abort":
				if err := stage.Abort(); err != nil {
					t.Fatal(err)
				}
			case "conflict":
				active += "# later edit\n"
				writeDiscoveryFile(t, root, ActiveDecisionsPath, active)
				if result, err := stage.Publish(lockTestContext(t), PublishOptions{}); err == nil || result.Committed {
					t.Fatal(result, err)
				}
				if err := stage.Abort(); err != nil {
					t.Fatal(err)
				}
			case "archive-conflict":
				archive = "foreign archive destination"
				writeDiscoveryFile(t, root, ArchivedDecisionsPath, archive)
				if result, err := stage.Publish(lockTestContext(t), PublishOptions{}); err == nil || result.Committed {
					t.Fatal(result, err)
				}
				if err := stage.Abort(); err != nil {
					t.Fatal(err)
				}
			case "rollback":
				stage.fault = func(event, file string) error {
					if event == "after:install" && file == ActiveDecisionsPath {
						return errors.New("injected mutation failure")
					}
					return nil
				}
				result, err := stage.Publish(lockTestContext(t), PublishOptions{})
				if err == nil || !result.RolledBack {
					t.Fatal(result, err)
				}
			case "commit":
				result, err := stage.Publish(lockTestContext(t), PublishOptions{})
				if err != nil || !result.Committed {
					t.Fatal(result, err)
				}
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			if mode != "commit" {
				assertStageOriginal(t, root, ActiveDecisionsPath, active)
			} else {
				pair, err := ReadDecisionRegisters(lockTestContext(t), ledger)
				if err != nil {
					t.Fatal(err)
				}
				added, err := pair.Lookup("MD-901")
				if err != nil || !reflect.DeepEqual(*added.Record, request.Record) || *pair.active.data.LastID != "MD-901" {
					t.Fatal(added, err)
				}
			}
			if archive != "" {
				assertStageOriginal(t, root, ArchivedDecisionsPath, archive)
			} else if _, err := os.Stat(filepath.Join(root, ArchivedDecisionsPath)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("add created or altered archive", err)
			}
		})
	}
}

func TestSharedDecisionTextScannerCancellationAndExactScope(t *testing.T) {
	root := t.TempDir()
	ledger := filepath.Join(root, "governance")
	writeDiscoveryFile(t, ledger, "one.yaml", "remaining: [blocked on MD-020, blocked on MD-010]\n")
	writeDiscoveryFile(t, root, "rules/book.md", "å MD-010 and MD-0100\n")
	report, err := FindDecisionTextReferences(lockTestContext(t), root, ledger, "MD-010", nil)
	if err != nil || len(report.Files) != 2 || report.Files[1].References[0].Column != 3 || len(report.Files[1].References) != 1 {
		t.Fatal(report, err)
	}
	report, err = FindDecisionTextReferences(lockTestContext(t), root, ledger, "closed", []DecisionID{"MD-010"})
	if err != nil || !report.PossibleStaleBlockers || len(report.Files) != 1 || report.Files[0].References[0].ID != "MD-020" {
		t.Fatal(report, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := FindDecisionTextReferences(ctx, root, ledger, "MD-010", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func adminLease(t *testing.T, ledger string) *WorkspaceLease {
	t.Helper()
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), ledger, "md-authoring", []string{ActiveDecisionsPath})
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
