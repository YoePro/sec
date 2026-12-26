package governance

import (
	"context"
	"io/fs"
	"path"
	"strings"
)

// v2NonLedgerPath excludes concrete register/operational roles from the v2
// registry and discovery. Ordinary YAML candidates are never hidden by their
// contents, status or a guessed "temporary" purpose. Protocol siblings ending
// .bak/.tmp are excluded by extension; oddly named YAML still needs registration.
// Contract: governance/governance-schema-v2.md §§3.1,7,8,10.
func v2NonLedgerPath(name string) bool {
	for _, component := range strings.Split(name, "/") {
		switch component {
		case "licensing", "bug-reports", ".yamlstatus", workspaceLockName:
			return true
		}
	}
	switch path.Base(name) {
	case "missing-decisions.yaml", "implemented-decisions.yaml":
		return true
	}
	return false
}

func v2FragmentPathProblem(raw string) string {
	if strings.ContainsAny(raw, "\\:\x00") {
		return "must be a portable clean ledger path"
	}
	if _, problem := FragmentPathProblem(raw); problem != "" {
		return problem
	}
	if v2NonLedgerPath(raw) {
		return "names a separate register, licensing or operational/transaction artifact"
	}
	return ""
}

func yamlLedgerCandidate(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return name != "index.yaml" && (ext == ".yaml" || ext == ".yml") && !v2NonLedgerPath(name)
}

// walkV2Candidates shares actual-inventory policy across discovery and candidate
// validation. It reads names only; content comes from anchored source snapshots
// or the complete staged candidate, never the old live contents during edits.
// Contract: governance/governance-schema-v2.md §§3.1,10.
func walkV2Candidates(ctx context.Context, filesystem fs.FS, visit func(string) error) error {
	return fs.WalkDir(filesystem, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if v2NonLedgerPath(name) {
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !yamlLedgerCandidate(name) {
			return nil
		}
		return visit(name)
	})
}
