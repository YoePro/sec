package governance

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func migrationUpdatePaths(preview MigrationUpdatePreview) []string {
	names := make([]string, len(preview.Changes))
	for i, change := range preview.Changes {
		names[i] = change.Path
	}
	return names
}
func stageMigrationFixture(t *testing.T, ledger string) (*WorkspaceLease, *StagedWorkspace, MigrationUpdatePreview) {
	t.Helper()
	ctx := lockTestContext(t)
	preview, err := PreviewWorkspaceMigration(ctx, ledger, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	lease, err := AcquireWorkspaceWrite(ctx, ledger, "migration-test", migrationUpdatePaths(preview))
	if err != nil {
		t.Fatal(err)
	}
	stage, current, err := lease.StageMigration(ctx, "fixture", preview.SnapshotID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(preview, current) {
		t.Fatal("writer changed reviewed plan")
	}
	return lease, stage, preview
}
func TestMigrationUpdatePreviewCommitAndNoOp(t *testing.T) {
	for _, keep := range []bool{false, true} {
		t.Run(map[bool]string{false: "cleanup", true: "keep backups"}[keep], func(t *testing.T) {
			ledger := migrationReportDiskFixture(t)
			ctx := lockTestContext(t)
			original := map[string]string{}
			for _, name := range []string{"index.yaml", "core.yaml", "stdlib.yaml"} {
				original[name] = readTestFile(t, filepath.Join(ledger, name))
			}
			first, err := PreviewWorkspaceMigration(ctx, ledger, "fixture")
			if err != nil || len(first.Changes) != 3 || !first.Report.Coverage.PhysicalInventoryChecked || first.Report.Coverage.InstalledCheck {
				t.Fatal(first, err)
			}
			second, err := PreviewWorkspaceMigration(ctx, ledger, "fixture")
			if err != nil || !reflect.DeepEqual(first, second) {
				t.Fatal("nondeterministic preview", err)
			}
			for name, value := range original {
				if readTestFile(t, filepath.Join(ledger, name)) != value {
					t.Fatal("preview wrote source")
				}
			}
			lease, stage, preview := stageMigrationFixture(t, ledger)
			// Public preview edits cannot alter fixed staging expectations.
			preview.Changes[0].Data[0] = '!'
			result, err := stage.Publish(ctx, PublishOptions{KeepBackups: keep})
			if err != nil || !result.Committed {
				t.Fatal(result, err)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			for name, value := range original {
				current := readTestFile(t, filepath.Join(ledger, name))
				if current == value || !strings.Contains(current, "schema_version: 2") {
					t.Fatal("not fully migrated", name)
				}
				backup, err := os.ReadFile(filepath.Join(ledger, name+".bak"))
				if keep && (err != nil || string(backup) != value) {
					t.Fatal("original backup lost", err)
				}
				if !keep && !os.IsNotExist(err) {
					t.Fatal("backup left behind", err)
				}
			}
			again, err := PreviewWorkspaceMigration(ctx, ledger, "fixture")
			if err != nil || !again.Unchanged || len(again.Changes) != 0 || again.Report != nil {
				t.Fatal(again, err)
			}
			lease, err = AcquireWorkspaceWrite(ctx, ledger, "noop-test", nil)
			if err != nil {
				t.Fatal(err)
			}
			stage, again, err = lease.StageMigration(ctx, "fixture", again.SnapshotID)
			if err != nil || stage != nil || !again.Unchanged {
				t.Fatal(again, err)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestMigrationUpdateGuardsAndRollback(t *testing.T) {
	for _, mode := range []string{"stale preview", "same bytes replaced", "permissions changed", "wrong affected set", "source edit", "authority creation", "authority edit", "new source", "backup collision", "abort", "installed validator", "install core", "install index", "install library"} {
		t.Run(mode, func(t *testing.T) {
			ledger := migrationReportDiskFixture(t)
			ctx := lockTestContext(t)
			if mode == "authority edit" {
				writeDiscoveryFile(t, filepath.Dir(ledger), BugRegistryPath, "schema_version: 1\nreports: []\n")
			}
			original := map[string]string{}
			for _, name := range []string{"index.yaml", "core.yaml", "stdlib.yaml"} {
				original[name] = readTestFile(t, filepath.Join(ledger, name))
			}
			preview, err := PreviewWorkspaceMigration(ctx, ledger, "fixture")
			if err != nil {
				t.Fatal(err)
			}
			paths := migrationUpdatePaths(preview)
			if mode == "wrong affected set" {
				paths = paths[:1]
			}
			lease, err := AcquireWorkspaceWrite(ctx, ledger, "migration-test", paths)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "stale preview" {
				writeDiscoveryFile(t, ledger, "core.yaml", original["core.yaml"]+"\n# external edit\n")
			}
			if mode == "same bytes replaced" {
				if err := os.Rename(filepath.Join(ledger, "core.yaml"), filepath.Join(ledger, "original.saved")); err != nil {
					t.Fatal(err)
				}
				writeDiscoveryFile(t, ledger, "core.yaml", original["core.yaml"])
			}
			if mode == "permissions changed" {
				info, err := os.Stat(filepath.Join(ledger, "core.yaml"))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(filepath.Join(ledger, "core.yaml"), info.Mode().Perm()^0100); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "backup collision" {
				writeDiscoveryFile(t, ledger, "core.yaml.bak", "foreign backup")
			}
			stage, _, err := lease.StageMigration(ctx, "fixture", preview.SnapshotID)
			if mode == "stale preview" || mode == "same bytes replaced" || mode == "permissions changed" || mode == "wrong affected set" || mode == "backup collision" {
				if err == nil || stage != nil {
					t.Fatal("invalid plan staged", mode, err)
				}
				if (mode == "stale preview" || mode == "same bytes replaced" || mode == "permissions changed") && !errors.Is(err, ErrInputChanged) {
					t.Fatal(err)
				}
				if err := lease.Close(); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if mode == "abort" {
				if err := stage.Abort(); err != nil {
					t.Fatal(err)
				}
			} else {
				switch mode {
				case "source edit":
					writeDiscoveryFile(t, ledger, "core.yaml", original["core.yaml"]+"\n# external edit\n")
				case "authority creation", "authority edit":
					writeDiscoveryFile(t, filepath.Dir(ledger), BugRegistryPath, "schema_version: 1\nreports: [{id: BUG-000001}]\n")
				case "new source":
					writeDiscoveryFile(t, ledger, "unexpected.yaml", "schema_version: 1\n")
				case "installed validator":
					originalValidator := stage.validate
					stage.validate = func(ctx context.Context, candidate CandidateWorkspace) error {
						if stage.tx != nil {
							return errors.New("independent installed validation failed")
						}
						return originalValidator(ctx, candidate)
					}
				default:
					target := map[string]string{"install core": "governance/core.yaml", "install index": "governance/index.yaml", "install library": "governance/stdlib.yaml"}[mode]
					stage.fault = func(event, file string) error {
						if event == "after:install" && file == target {
							return errors.New("injected publication failure")
						}
						return nil
					}
				}
				result, err := stage.Publish(ctx, PublishOptions{})
				if err == nil || result.Committed {
					t.Fatal("unsafe commit", mode, result, err)
				}
				if !result.RolledBack && !result.RecoveryRequired {
					if err := stage.Abort(); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			for name, value := range original {
				if mode == "source edit" && name == "core.yaml" {
					value += "\n# external edit\n"
				}
				if readTestFile(t, filepath.Join(ledger, name)) != value {
					t.Fatal("original not restored", mode, name)
				}
			}
		})
	}
}
func TestMigrationUpdateNoOpDoesNotHideInvalidOrMixedV2(t *testing.T) {
	for _, mode := range []string{"mixed", "inherited", "duplicate", "extra", "missing"} {
		t.Run(mode, func(t *testing.T) {
			ledger := migrationReportDiskFixture(t)
			lease, stage, _ := stageMigrationFixture(t, ledger)
			if result, err := stage.Publish(lockTestContext(t), PublishOptions{}); err != nil || !result.Committed {
				t.Fatal(result, err)
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
			source := readTestFile(t, filepath.Join(ledger, "core.yaml"))
			switch mode {
			case "mixed":
				source = strings.Replace(source, "schema_version: 2", "schema_version: 1", 1)
			case "inherited":
				source = strings.Replace(source, "schema_version: 2\n", "", 1)
			case "duplicate":
				source = strings.Replace(source, "CORE-000001", "STDLIB-000001", 1)
			case "extra":
				writeDiscoveryFile(t, ledger, "extra.yaml", "schema_version: 2\n")
			case "missing":
				if err := os.Remove(filepath.Join(ledger, "stdlib.yaml")); err != nil {
					t.Fatal(err)
				}
			}
			writeDiscoveryFile(t, ledger, "core.yaml", source)
			if _, err := PreviewWorkspaceMigration(lockTestContext(t), ledger, "fixture"); err == nil {
				t.Fatal("invalid v2 accepted", mode)
			}
		})
	}
}
func TestMigrationUpdateBlockedAndCandidateConservation(t *testing.T) {
	ledger := migrationReportDiskFixture(t)
	source := readTestFile(t, filepath.Join(ledger, "core.yaml"))
	writeDiscoveryFile(t, ledger, "core.yaml", strings.Replace(source, "status: planned", "status: implemented", 1))
	preview, err := PreviewWorkspaceMigration(lockTestContext(t), ledger, "fixture")
	if !errors.Is(err, ErrMigrationReportBlocked) || preview.Report == nil || len(preview.Changes) != 0 {
		t.Fatal(preview, err)
	}
	writeDiscoveryFile(t, ledger, "core.yaml", source)
	lease, stage, _ := stageMigrationFixture(t, ledger)
	candidate, err := stage.checkUnchanged(lockTestContext(t))
	if err != nil {
		t.Fatal(err)
	}
	candidate.files["governance/core.yaml"] = bytes.ReplaceAll(candidate.files["governance/core.yaml"], []byte("Task"), []byte("Changed task"))
	if err := stage.validate(lockTestContext(t), candidate); !errors.Is(err, ErrInputChanged) {
		t.Fatal("valid schema with changed task accepted", err)
	}
	if err := stage.Abort(); err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationUpdateRejectsMalformedIncompleteAndUnsafeSources(t *testing.T) {
	for _, mode := range []string{"unknown field", "duplicate key", "alias", "invalid list", "missing fragment", "unregistered", "mixed v1 registry", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			ledger := migrationReportDiskFixture(t)
			source := readTestFile(t, filepath.Join(ledger, "core.yaml"))
			ctx := lockTestContext(t)
			switch mode {
			case "unknown field":
				source = strings.Replace(source, "status: planned", "status: planned, invented: true", 1)
			case "duplicate key":
				source += "\npurpose: duplicate\n"
			case "alias":
				source = strings.Replace(source, "remaining: [Task]", "remaining: &tasks [Task], implemented: *tasks", 1)
			case "invalid list":
				source = strings.Replace(source, "remaining: [Task]", "remaining: null", 1)
			case "missing fragment":
				if err := os.Remove(filepath.Join(ledger, "stdlib.yaml")); err != nil {
					t.Fatal(err)
				}
			case "unregistered":
				writeDiscoveryFile(t, ledger, "unknown.yaml", "schema_version: 1\n")
			case "mixed v1 registry":
				source = strings.Replace(source, "schema_version: 1", "schema_version: 2", 1)
			case "cancelled":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			writeDiscoveryFile(t, ledger, "core.yaml", source)
			if preview, err := PreviewWorkspaceMigration(ctx, ledger, "fixture"); err == nil || len(preview.Changes) > 0 {
				t.Fatal("invalid source produced candidate", mode, err)
			}
			if readTestFile(t, filepath.Join(ledger, "core.yaml")) != source {
				t.Fatal("invalid source rewritten")
			}
		})
	}
}
