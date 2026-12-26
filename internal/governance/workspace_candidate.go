package governance

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
)

var (
	ErrStagingActive = errors.New("workspace has active staging; abort or finish its transaction before release")
	ErrInputChanged  = errors.New("workspace input changed since snapshot")
)

// WorkspaceChange replaces/creates a file, or deletes it when Delete is true.
// Paths are repository-relative. New files require an existing parent directory;
// this preparation layer neither creates parents nor publishes any changes.
type WorkspaceChange struct {
	Path   string
	Data   []byte
	Delete bool
}

// CandidateWorkspace is the complete declared validation snapshot, with changes
// overlaid on unchanged inputs. Files/ReadFile return detached values. Validators
// must use this view rather than reopening the old live workspace.
// The caller supplies the full source inventory; registry discovery and actual
// schema/cross-file invariant checks remain the caller's responsibility.
// Contract: governance/governance-schema-v2.md §10(2)–(3).
type CandidateWorkspace struct{ files map[string][]byte }

func (candidate CandidateWorkspace) Files() []string {
	names := make([]string, 0, len(candidate.files))
	for name := range candidate.files {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (candidate CandidateWorkspace) ReadFile(name string) ([]byte, error) {
	data, exists := candidate.files[name]
	if !exists {
		return nil, &fs.PathError{Op: "read candidate", Path: name, Err: fs.ErrNotExist}
	}
	return append([]byte{}, data...), nil
}

// CandidateValidator checks the full declared candidate's syntax, cross-file
// invariants and intended change. It must not reenter staging methods or mutate
// the live workspace; the candidate view is detached and safe to retain.
type CandidateValidator func(context.Context, CandidateWorkspace) error

// StagingManifest is durable preparation evidence, not a publication journal.
// It identifies snapshots and every prospective sibling before creation, so a
// process death never leaves an unrecorded owned temporary to guess about.
type StagingManifest struct {
	Inputs []StagingInput `json:"inputs"`
	Files  []StagingFile  `json:"files"`
}

type StagingInput struct {
	Path     string `json:"path"`
	Exists   bool   `json:"exists"`
	SHA256   string `json:"sha256,omitempty"`
	Mode     uint32 `json:"mode,omitempty"`
	ModTime  string `json:"mod_time,omitempty"`
	Identity string `json:"identity,omitempty"`
}

type StagingFile struct {
	Path      string        `json:"path"`
	Temporary string        `json:"temporary,omitempty"`
	Backup    string        `json:"backup"`
	Delete    bool          `json:"delete,omitempty"`
	Prepared  *StagingInput `json:"prepared,omitempty"`
}

func stageError(name string, err error) error {
	return fmt.Errorf("stage %s: %w", name, err)
}
