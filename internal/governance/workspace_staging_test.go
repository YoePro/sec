package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func stagingFixture(t *testing.T, affected []string) (string, *WorkspaceLease) {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "governance"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"first.yaml": "old first", "second.yaml": "old second", "stable.yaml": "unchanged", "gone.yaml": "remove me"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0640); err != nil {
			t.Fatal(err)
		}
	}
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), filepath.Join(root, "governance"), "candidate-test", affected)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// In tests deliberately leaving damaged recovery evidence, release only
		// the kernel handle, simulating process exit in this disposable root.
		if err := lease.Close(); err != nil {
			_ = lease.guard.Close()
		}
	})
	return root, lease
}

func assertStageOriginal(t *testing.T, root, name, expected string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil || string(data) != expected {
		t.Fatalf("original %s: %q %v", name, data, err)
	}
}

func TestWorkspaceCompleteCandidateStaging(t *testing.T) {
	root, lease := stagingFixture(t, []string{"first.yaml", "second.yaml", "new.yaml", "gone.yaml"})
	changes := []WorkspaceChange{
		{Path: "first.yaml", Data: []byte("new first")},
		{Path: "second.yaml", Data: []byte("new second")},
		{Path: "new.yaml", Data: []byte{}},
		{Path: "gone.yaml", Delete: true},
	}
	validated := 0
	stage, err := lease.StageWorkspace(lockTestContext(t), []string{"stable.yaml", "first.yaml", "second.yaml", "new.yaml", "gone.yaml"}, changes,
		func(ctx context.Context, candidate CandidateWorkspace) error {
			validated++
			if !reflect.DeepEqual(candidate.Files(), []string{"first.yaml", "new.yaml", "second.yaml", "stable.yaml"}) {
				t.Fatal(candidate.Files())
			}
			for name, expected := range map[string]string{"first.yaml": "new first", "second.yaml": "new second", "new.yaml": "", "stable.yaml": "unchanged"} {
				data, err := candidate.ReadFile(name)
				if err != nil || string(data) != expected {
					t.Fatalf("candidate %s: %q %v", name, data, err)
				}
				if len(data) > 0 {
					data[0] = '!'
				}
			}
			if _, err := candidate.ReadFile("gone.yaml"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("deleted file visible", err)
			}
			assertStageOriginal(t, root, "first.yaml", "old first")
			assertStageOriginal(t, root, "second.yaml", "old second")
			return ctx.Err()
		})
	if err != nil || validated != 1 {
		t.Fatalf("prepare: %v, validations %d", err, validated)
	}
	changes[0].Data[0] = '!'
	if err := stage.CheckUnchanged(lockTestContext(t)); err != nil {
		t.Fatal("aliased caller data", err)
	}
	if err := lease.Close(); !errors.Is(err, ErrStagingActive) {
		t.Fatal("released active staging", err)
	}
	owner := lease.Owner()
	if owner.Phase != "prepared" || owner.CurrentPath != "" || len(owner.Preparation.Inputs) != 5 || len(owner.Preparation.Files) != 4 {
		t.Fatalf("missing durable preparation facts: %+v", owner)
	}
	owner.Preparation.Files[0].Temporary = "changed"
	manifest := stage.Manifest()
	for _, file := range manifest.Files {
		if _, err := os.Stat(filepath.Join(root, file.Backup)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("backup/original rename performed during staging")
		}
		if !file.Delete {
			if filepath.Dir(file.Path) != filepath.Dir(file.Temporary) {
				t.Fatal("temporary is not a sibling")
			}
			info, err := os.Stat(filepath.Join(root, file.Temporary))
			if err != nil || (file.Path != "new.yaml" && info.Mode().Perm() != 0640) {
				t.Fatalf("staging permissions: %v %v", info, err)
			}
		}
	}
	manifest.Files[0].Temporary = "changed"
	if err := stage.Validate(lockTestContext(t)); err != nil || validated != 2 {
		t.Fatal("detached snapshots/revalidation", err)
	}
	if err := stage.Abort(); err != nil {
		t.Fatal(err)
	}
	if err := stage.Abort(); err != nil {
		t.Fatal(err)
	}
	if err := stage.CheckUnchanged(lockTestContext(t)); err == nil {
		t.Fatal("aborted stage remained usable")
	}
	if lease.Owner().Preparation != nil || lease.Owner().Phase != "owned" {
		t.Fatal("staging manifest not cleared after successful abort")
	}
	for _, file := range stage.Manifest().Files {
		if !file.Delete {
			if _, err := os.Stat(filepath.Join(root, file.Temporary)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("temporary remains after abort")
			}
		}
	}
	assertStageOriginal(t, root, "first.yaml", "old first")
	assertStageOriginal(t, root, "second.yaml", "old second")
	assertStageOriginal(t, root, "gone.yaml", "remove me")
	if _, err := os.Stat(filepath.Join(root, "new.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("new original was published")
	}
	closeTestLease(t, lease)
}

func TestWorkspaceCandidateValidationFailure(t *testing.T) {
	root, lease := stagingFixture(t, []string{"first.yaml"})
	rejected := errors.New("cross-file invariant failed")
	stage, err := lease.StageWorkspace(lockTestContext(t), []string{"first.yaml", "stable.yaml"}, []WorkspaceChange{{Path: "first.yaml", Data: []byte("replacement")}},
		func(context.Context, CandidateWorkspace) error { return rejected })
	if stage != nil || !errors.Is(err, rejected) {
		t.Fatal(stage, err)
	}
	assertStageOriginal(t, root, "first.yaml", "old first")
	temps, err := filepath.Glob(filepath.Join(root, ".*.yamlstatus-stage-*.tmp"))
	if err != nil || len(temps) != 0 || lease.Owner().Phase != "owned" {
		t.Fatal("failed validation left active staging", temps, err)
	}
	closeTestLease(t, lease)
}

func TestWorkspaceStagingViaLedgerAlias(t *testing.T) {
	root, original := stagingFixture(t, []string{"first.yaml"})
	closeTestLease(t, original)
	alias := filepath.Join(t.TempDir(), "ledger-alias")
	if err := os.Symlink(filepath.Join(root, "governance"), alias); err != nil {
		t.Fatal(err)
	}
	lease, err := AcquireWorkspaceWrite(lockTestContext(t), alias, "alias-test", []string{"first.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	stage, err := lease.StageWorkspace(lockTestContext(t), []string{"first.yaml"},
		[]WorkspaceChange{{Path: "first.yaml", Data: []byte("new")}},
		func(_ context.Context, candidate CandidateWorkspace) error {
			data, err := candidate.ReadFile("first.yaml")
			if err != nil || string(data) != "new" {
				t.Fatalf("wrong repository root via alias: %q %v", data, err)
			}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	assertStageOriginal(t, root, "first.yaml", "old first")
	if err := stage.Abort(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceStagingPreflight(t *testing.T) {
	for _, kind := range []string{"nil validator", "no changes", "duplicate inputs", "undeclared change", "duplicate changes", "unaffected change", "delete payload", "missing delete", "backup", "backup collision", "stale temporary", "symlink", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			root, lease := stagingFixture(t, []string{"first.yaml"})
			inputs := []string{"first.yaml"}
			changes := []WorkspaceChange{{Path: "first.yaml", Data: []byte("new")}}
			var validate CandidateValidator = func(context.Context, CandidateWorkspace) error { return nil }
			ctx := lockTestContext(t)
			var foreign string
			switch kind {
			case "nil validator":
				validate = nil
			case "no changes":
				changes = nil
			case "duplicate inputs":
				inputs = append(inputs, inputs[0])
			case "undeclared change":
				inputs = []string{"stable.yaml"}
			case "duplicate changes":
				changes = append(changes, changes[0])
			case "unaffected change":
				inputs, changes = []string{"stable.yaml"}, []WorkspaceChange{{Path: "stable.yaml", Data: []byte("new")}}
			case "delete payload":
				changes[0].Delete = true
			case "missing delete":
				if err := os.Remove(filepath.Join(root, "first.yaml")); err != nil {
					t.Fatal(err)
				}
				changes[0] = WorkspaceChange{Path: "first.yaml", Delete: true}
			case "backup":
				foreign = "first.yaml.bak"
			case "backup collision":
				inputs = append(inputs, "first.yaml.bak")
			case "stale temporary":
				foreign = ".first.yaml.yamlstatus-stage-foreign.tmp"
			case "symlink":
				if err := os.Symlink("first.yaml", filepath.Join(root, "alias.yaml")); err != nil {
					t.Fatal(err)
				}
				inputs = append(inputs, "alias.yaml")
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if foreign != "" {
				if err := os.WriteFile(filepath.Join(root, foreign), []byte("foreign"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			stage, err := lease.StageWorkspace(ctx, inputs, changes, validate)
			if stage != nil || err == nil {
				t.Fatal("accepted invalid preparation", err)
			}
			if lease.Owner().Phase != "owned" || lease.Owner().Preparation != nil {
				t.Fatal("preflight failure changed ownership")
			}
			if foreign != "" {
				assertStageOriginal(t, root, foreign, "foreign")
			}
			if kind != "missing delete" {
				assertStageOriginal(t, root, "first.yaml", "old first")
			}
			closeTestLease(t, lease)
		})
	}
}

func TestWorkspaceChangesDuringCandidateValidation(t *testing.T) {
	root, lease := stagingFixture(t, []string{"first.yaml"})
	stage, err := lease.StageWorkspace(lockTestContext(t), []string{"first.yaml", "stable.yaml"}, []WorkspaceChange{{Path: "first.yaml", Data: []byte("replacement")}},
		func(context.Context, CandidateWorkspace) error {
			return os.WriteFile(filepath.Join(root, "stable.yaml"), []byte("external edit"), 0640)
		})
	if stage != nil || !errors.Is(err, ErrInputChanged) {
		t.Fatal("missed callback-time conflict", err)
	}
	assertStageOriginal(t, root, "first.yaml", "old first")
	assertStageOriginal(t, root, "stable.yaml", "external edit")
	closeTestLease(t, lease)
}

func TestWorkspaceAbortRetriesDirectorySync(t *testing.T) {
	root, lease := stagingFixture(t, []string{"first.yaml"})
	stage, err := lease.StageWorkspace(lockTestContext(t), []string{"first.yaml"},
		[]WorkspaceChange{{Path: "first.yaml", Data: []byte("new")}},
		func(context.Context, CandidateWorkspace) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("injected directory sync failure")
	calls := 0
	stage.syncDir = func(root *os.Root, name string) error {
		calls++
		if calls == 1 {
			return injected
		}
		return syncRootDirectory(root, name)
	}
	if err := stage.Abort(); !errors.Is(err, injected) || !errors.Is(err, ErrRecoveryRequired) {
		t.Fatal("ignored cleanup failure", err)
	}
	if err := lease.Close(); !errors.Is(err, ErrStagingActive) || lease.Owner().Preparation == nil {
		t.Fatal("released before durable cleanup", err)
	}
	if err := stage.Abort(); err != nil || calls != 2 {
		t.Fatal("did not retry sync after successful unlink", err, calls)
	}
	assertStageOriginal(t, root, "first.yaml", "old first")
	closeTestLease(t, lease)
}

func TestWorkspaceConflictsAfterPreparation(t *testing.T) {
	for _, kind := range []string{"content", "identity", "permissions", "create", "backup", "temporary"} {
		t.Run(kind, func(t *testing.T) {
			root, lease := stagingFixture(t, []string{"first.yaml", "new.yaml"})
			stage, err := lease.StageWorkspace(lockTestContext(t), []string{"first.yaml", "stable.yaml", "new.yaml"},
				[]WorkspaceChange{{Path: "first.yaml", Data: []byte("replacement")}, {Path: "new.yaml", Data: []byte("new")}},
				func(context.Context, CandidateWorkspace) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(root, "stable.yaml")
			switch kind {
			case "content":
				err = os.WriteFile(name, []byte("external edit"), 0640)
			case "identity":
				err = os.Rename(name, name+".old")
				if err == nil {
					err = os.WriteFile(name, []byte("unchanged"), 0640)
				}
			case "permissions":
				err = os.Chmod(name, 0600)
			case "create":
				err = os.WriteFile(filepath.Join(root, "new.yaml"), []byte("foreign"), 0600)
			case "backup":
				err = os.WriteFile(filepath.Join(root, "first.yaml.bak"), []byte("foreign"), 0600)
			case "temporary":
				err = os.WriteFile(filepath.Join(root, stage.Manifest().Files[0].Temporary), []byte("foreign"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := stage.CheckUnchanged(lockTestContext(t)); err == nil {
				t.Fatal("missed conflict")
			}
			assertStageOriginal(t, root, "first.yaml", "old first")
			if kind == "temporary" {
				if err := stage.Abort(); !errors.Is(err, ErrRecoveryRequired) {
					t.Fatal("erased modified staging evidence", err)
				}
			} else if err := stage.Abort(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
