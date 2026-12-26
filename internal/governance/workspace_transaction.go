package governance

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
)

var ErrCleanupPending = errors.New("transaction committed; cleanup is pending")

type PublishOptions struct {
	KeepBackups bool
}

// PublicationResult separates durable commit, restored originals, an uncertain
// commit acknowledgement and cleanup/recovery work. An error after commit is
// never permission to republish or roll back the committed data.
type PublicationResult struct {
	Committed        bool `json:"committed"`
	RolledBack       bool `json:"rolled_back"`
	CommitUncertain  bool `json:"commit_uncertain"`
	CleanupPending   bool `json:"cleanup_pending"`
	RecoveryRequired bool `json:"recovery_required"`
}

// TransactionJournal is persisted inside owner.json before original mutation.
// Per-file intents precede renames/removals; recovery must compare actual paths
// and fingerprints because a crash may interrupt an intent before its update.
// Contract: governance/governance-schema-v2.md §10(4)–(6).
type TransactionJournal struct {
	Version     int               `json:"version"`
	KeepBackups bool              `json:"keep_backups"`
	Committed   bool              `json:"committed"`
	Files       []TransactionFile `json:"files"`
}

type TransactionFile struct {
	Path              string        `json:"path"`
	Temporary         string        `json:"temporary,omitempty"`
	Backup            string        `json:"backup"`
	Delete            bool          `json:"delete,omitempty"`
	Original          StagingInput  `json:"original"`
	ReplacementSHA256 string        `json:"replacement_sha256,omitempty"`
	ReplacementMode   uint32        `json:"replacement_mode,omitempty"`
	State             string        `json:"state"`
	Replacement       *StagingInput `json:"replacement,omitempty"`
}

type workspaceTransaction struct {
	stage           *StagedWorkspace
	journal         TransactionJournal
	backedUp        []bool
	installed       []bool
	backupRemoved   []bool
	committed       bool
	commitAttempted bool
	rolledBack      bool
	ownerUnlinked   bool
	ownerSynced     bool
	rootClosed      bool
	cleanupComplete bool
	done            bool
}

// Publish validates again, journals publication, installs sibling files, checks
// the installed candidate, then durably commits and cleans up. Ordinary failures
// before commit trigger rollback; failed rollback/ambiguous metadata retain the
// locked journal. The lease is released only after durable cleanup or rollback.
// Contract: governance/governance-schema-v2.md §10(3)–(6).
func (stage *StagedWorkspace) Publish(ctx context.Context, options PublishOptions) (PublicationResult, error) {
	stage.mu.Lock()
	defer stage.mu.Unlock()
	if stage.aborted || stage.tx != nil {
		return PublicationResult{}, fmt.Errorf("staging is finished or publication already started")
	}
	// This is the last full candidate/input check before publication. Schema
	// validators run on both the staged and installed workspace boundaries.
	candidate, err := stage.checkUnchanged(ctx)
	if err == nil {
		err = stage.validate(ctx, candidate)
	}
	if err == nil {
		_, err = stage.checkUnchanged(ctx)
	}
	if err != nil {
		return PublicationResult{}, err
	}
	tx := stage.newTransaction(options)
	stage.tx = tx
	if err := tx.publish(ctx); err != nil {
		if tx.committed {
			return PublicationResult{Committed: true, CleanupPending: true, RecoveryRequired: true}, errors.Join(ErrCleanupPending, err)
		}
		if tx.commitAttempted {
			return PublicationResult{CommitUncertain: true, RecoveryRequired: true}, errors.Join(ErrRecoveryRequired, err)
		}
		rollbackErr := tx.rollback()
		return PublicationResult{RolledBack: tx.rolledBack, RecoveryRequired: rollbackErr != nil}, errors.Join(err, rollbackErr)
	}
	return tx.cleanup()
}

// FinishCleanup retries only a known durably committed transaction. No branch
// of this operation restores backups over committed outputs. Across process
// death, the separate explicit recovery operation must inspect the journal.
// Contract: governance/governance-schema-v2.md §10(6).
func (stage *StagedWorkspace) FinishCleanup() (PublicationResult, error) {
	stage.mu.Lock()
	defer stage.mu.Unlock()
	if stage.tx == nil || !stage.tx.committed {
		return PublicationResult{}, fmt.Errorf("cleanup requires an acknowledged durable commit")
	}
	return stage.tx.cleanup()
}

func (stage *StagedWorkspace) newTransaction(options PublishOptions) *workspaceTransaction {
	n := len(stage.manifest.Files)
	tx := &workspaceTransaction{stage: stage, journal: TransactionJournal{Version: 1, KeepBackups: options.KeepBackups},
		backedUp: make([]bool, n), installed: make([]bool, n), backupRemoved: make([]bool, n)}
	for i, file := range stage.manifest.Files {
		record := TransactionFile{Path: file.Path, Temporary: file.Temporary, Backup: file.Backup, Delete: file.Delete, State: "pending"}
		for _, input := range stage.manifest.Inputs {
			if input.Path == file.Path {
				record.Original = input
				break
			}
		}
		if !file.Delete {
			record.Replacement = clonePointer(file.Prepared)
			record.ReplacementSHA256 = fmt.Sprintf("%x", sha256.Sum256(stage.changes[i].Data))
			record.ReplacementMode = uint32(stage.created[file.Temporary].info.Mode().Perm())
		}
		tx.journal.Files = append(tx.journal.Files, record)
	}
	return tx
}

func (tx *workspaceTransaction) checkpoint(point, file string) error {
	if tx.stage.fault != nil {
		return tx.stage.fault(point, file)
	}
	return nil
}

func (tx *workspaceTransaction) persist(phase, file string) error {
	if err := tx.checkpoint("journal:"+phase, file); err != nil {
		return err
	}
	lease := tx.stage.lease
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if err := lease.checkOwner(); err != nil {
		return err
	}
	next := cloneRecord(*lease.owner)
	next.Phase, next.CurrentPath = phase, file
	journal := cloneRecord(tx.journal)
	next.Transaction = &journal
	if err := lease.writeOwner(next); err != nil {
		return err
	}
	return tx.checkpoint("after-journal:"+phase, file)
}
