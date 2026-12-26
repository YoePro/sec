package governance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"time"
)

type fileSnapshot struct {
	exists bool
	data   []byte
	info   fs.FileInfo
}

func (before fileSnapshot) equal(after fileSnapshot) bool {
	if before.exists != after.exists {
		return false
	}
	return !before.exists || (before.info != nil && after.info != nil && os.SameFile(before.info, after.info) && before.info.Mode() == after.info.Mode() &&
		before.info.ModTime().Equal(after.info.ModTime()) && bytes.Equal(before.data, after.data))
}

// snapshotFile anchors access under the repository root and rejects symlinks,
// special files and aliased parents. Missing final paths are tracked for new
// files; absent parents are errors. Identity, permissions, time and bytes all
// participate in the later conflict check, including replace-with-same-bytes.
// Contract: governance/governance-schema-v2.md §10(1),(3).
func snapshotFile(ctx context.Context, root *os.Root, name string) (fileSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return fileSnapshot{}, err
	}
	parts := strings.Split(name, "/")
	var expected fs.FileInfo
	for i := range parts {
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		if i == len(parts)-1 && errors.Is(err, os.ErrNotExist) {
			return fileSnapshot{}, nil
		}
		if err != nil {
			return fileSnapshot{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 || (i < len(parts)-1 && !info.IsDir()) || (i == len(parts)-1 && !info.Mode().IsRegular()) {
			return fileSnapshot{}, fmt.Errorf("input must be a regular file with real directory parents: %s", name)
		}
		expected = info
	}
	file, err := root.Open(name)
	if err != nil {
		return fileSnapshot{}, err
	}
	before, statErr := file.Stat()
	data, readErr := io.ReadAll(file)
	after, finalErr := file.Stat()
	if err := errors.Join(statErr, readErr, finalErr, file.Close(), ctx.Err()); err != nil {
		return fileSnapshot{}, err
	}
	current, pathErr := root.Lstat(name)
	if pathErr != nil || !os.SameFile(expected, before) || !os.SameFile(before, after) || !os.SameFile(after, current) || before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) || before.Size() != int64(len(data)) || after.Size() != int64(len(data)) {
		return fileSnapshot{}, fmt.Errorf("%w: %s during snapshot", ErrInputChanged, name)
	}
	return fileSnapshot{exists: true, data: data, info: after}, nil
}

func (stage *StagedWorkspace) plan(ctx context.Context, inputs []string, changes []WorkspaceChange, token string) error {
	stage.inputs = make(map[string]fileSnapshot, len(inputs))
	for _, name := range inputs {
		if !cleanOperationalPath(name) || slices.Contains(strings.Split(name, "/"), workspaceLockName) {
			return stageError(name, fmt.Errorf("invalid or reserved input path"))
		}
		if _, duplicate := stage.inputs[name]; duplicate {
			return stageError(name, fmt.Errorf("duplicate input"))
		}
		snapshot, err := snapshotFile(ctx, stage.root, name)
		if err != nil {
			return stageError(name, err)
		}
		stage.inputs[name] = snapshot
		record := snapshotRecord(name, snapshot)
		stage.manifest.Inputs = append(stage.manifest.Inputs, record)
	}
	seen := map[string]bool{}
	for _, change := range changes {
		snapshot, declared := stage.inputs[change.Path]
		if !declared || seen[change.Path] || !slices.Contains(stage.lease.owner.AffectedFiles, change.Path) || (change.Delete && (change.Data != nil || !snapshot.exists)) {
			return stageError(change.Path, fmt.Errorf("change must be unique, declared, affected and have a valid create/replace/delete shape"))
		}
		seen[change.Path] = true
		file := StagingFile{Path: change.Path, Backup: change.Path + ".bak", Delete: change.Delete}
		if !change.Delete {
			file.Temporary = path.Join(path.Dir(change.Path), "."+path.Base(change.Path)+".yamlstatus-stage-"+token+".tmp")
		}
		if err := stage.preflightSiblings(file, true); err != nil {
			return err
		}
		change.Data = bytes.Clone(change.Data)
		stage.changes = append(stage.changes, change)
		stage.manifest.Files = append(stage.manifest.Files, file)
	}
	if len(seen) != len(stage.lease.owner.AffectedFiles) {
		return fmt.Errorf("affected files must exactly match changes")
	}
	for _, file := range stage.manifest.Files {
		if _, collision := stage.inputs[file.Backup]; collision {
			return stageError(file.Backup, fmt.Errorf("backup destination collides with a declared input/change"))
		}
		if _, collision := stage.inputs[file.Temporary]; collision && file.Temporary != "" {
			return stageError(file.Temporary, fmt.Errorf("temporary destination collides with a declared input/change"))
		}
	}
	return nil
}

func snapshotRecord(name string, snapshot fileSnapshot) StagingInput {
	record := StagingInput{Path: name, Exists: snapshot.exists}
	if snapshot.exists {
		record.SHA256 = fmt.Sprintf("%x", sha256.Sum256(snapshot.data))
		record.Mode = uint32(snapshot.info.Mode().Perm())
		record.ModTime = snapshot.info.ModTime().UTC().Format(time.RFC3339Nano)
		record.Identity = workspaceFileIdentity(snapshot.info)
	}
	return record
}

func (stage *StagedWorkspace) preflightSiblings(file StagingFile, scanTemps bool) error {
	if _, err := stage.root.Lstat(file.Backup); !errors.Is(err, os.ErrNotExist) {
		return stageError(file.Backup, errors.Join(ErrRecoveryRequired, fmt.Errorf("backup destination is not absent: %v", err)))
	}
	if !scanTemps {
		return nil
	}
	dir, err := stage.root.Open(path.Dir(file.Path))
	if err != nil {
		return err
	}
	entries, readErr := dir.ReadDir(-1)
	if err := errors.Join(readErr, dir.Close()); err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "."+path.Base(file.Path)+".yamlstatus-stage-") && strings.HasSuffix(entry.Name(), ".tmp") {
			return stageError(entry.Name(), ErrRecoveryRequired)
		}
	}
	return nil
}

func (stage *StagedWorkspace) checkUnchanged(ctx context.Context) (CandidateWorkspace, error) {
	stage.lease.mu.Lock()
	err := stage.lease.checkOwner()
	stage.lease.mu.Unlock()
	if err != nil {
		return CandidateWorkspace{}, err
	}
	candidate := CandidateWorkspace{files: make(map[string][]byte, len(stage.inputs))}
	for _, input := range stage.manifest.Inputs {
		before := stage.inputs[input.Path]
		after, err := snapshotFile(ctx, stage.root, input.Path)
		if err != nil || !before.equal(after) {
			return CandidateWorkspace{}, stageError(input.Path, errors.Join(ErrInputChanged, err))
		}
		if before.exists {
			candidate.files[input.Path] = bytes.Clone(before.data)
		}
	}
	for i, change := range stage.changes {
		file := stage.manifest.Files[i]
		if err := stage.preflightSiblings(file, false); err != nil {
			return CandidateWorkspace{}, err
		}
		if change.Delete {
			delete(candidate.files, change.Path)
			continue
		}
		current, err := snapshotFile(ctx, stage.root, file.Temporary)
		owned, exists := stage.created[file.Temporary]
		if err != nil || !exists || !owned.equal(current) || !bytes.Equal(current.data, change.Data) {
			return CandidateWorkspace{}, stageError(file.Temporary, errors.Join(ErrInputChanged, err))
		}
		candidate.files[change.Path] = bytes.Clone(current.data)
	}
	return candidate, ctx.Err()
}
