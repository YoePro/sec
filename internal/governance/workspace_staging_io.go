package governance

import (
	"context"
	"errors"
	"os"
	"path"
)

// writeSibling exclusively creates a planned temporary, closes it successfully
// and syncs its directory. It records actual owned identity even if a write or
// sync fails, allowing safe prepublication cleanup without touching originals.
// Contract: governance/governance-schema-v2.md §10(2).
func (stage *StagedWorkspace) writeSibling(index int) error {
	change, planned := stage.changes[index], stage.manifest.Files[index]
	mode := os.FileMode(0600)
	if original := stage.inputs[change.Path]; original.exists {
		mode = original.info.Mode().Perm()
	}
	if err := stage.ioCheckpoint("file-create", planned.Temporary); err != nil {
		return err
	}
	file, err := stage.root.OpenFile(planned.Temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	// Retain ownership if later writes fail; never adopt a preexisting sibling.
	info, statErr := file.Stat()
	stage.created[planned.Temporary] = fileSnapshot{exists: true, info: info}
	writeErr := stage.ioCheckpoint("file-write", planned.Temporary)
	if writeErr == nil {
		_, writeErr = file.Write(change.Data)
	}
	modeErr := stage.ioCheckpoint("file-mode", planned.Temporary)
	if modeErr == nil {
		modeErr = file.Chmod(mode)
	}
	syncErr := stage.ioCheckpoint("file-sync", planned.Temporary)
	if syncErr == nil {
		syncErr = file.Sync()
	}
	closeFault := stage.ioCheckpoint("file-close", planned.Temporary)
	closeErr := errors.Join(closeFault, file.Close())
	actual, snapshotErr := snapshotFile(context.Background(), stage.root, planned.Temporary)
	if snapshotErr == nil {
		stage.created[planned.Temporary] = actual
	}
	dirErr := stage.ioCheckpoint("directory-sync", planned.Temporary)
	if dirErr == nil {
		dirErr = stage.syncDir(stage.root, path.Dir(planned.Temporary))
	}
	return errors.Join(statErr, writeErr, modeErr, syncErr, closeErr, snapshotErr, dirErr)
}

func (stage *StagedWorkspace) ioCheckpoint(point, file string) error {
	if stage.ioFault != nil {
		return stage.ioFault(point, file)
	}
	return nil
}

func syncRootDirectory(root *os.Root, name string) error {
	dir, err := root.Open(name)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
