package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// ProbeWorkspaceSchema reads only an existing registry header under a compatible
// read lease. Missing indexes/non-directory inputs remain explicit standalone
// scope (zero); malformed/unsupported indexes are errors, never inferred v2.
// This is dispatch information only, not registry/body/global validation.
// Contract: governance/governance-schema-v2.md §§2.2,3.1,9–10.
func ProbeWorkspaceSchema(ctx context.Context, ledgerDir string) (version SchemaVersion, err error) {
	info, statErr := os.Stat(ledgerDir)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return 0, nil
		}
		return 0, statErr
	}
	if !info.IsDir() {
		return 0, nil
	}
	if _, statErr := os.Lstat(filepath.Join(ledgerDir, "index.yaml")); errors.Is(statErr, os.ErrNotExist) {
		return 0, nil
	}
	lease, err := AcquireWorkspaceRead(ctx, ledgerDir)
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeErr := lease.Close(); closeErr != nil {
			version = 0
			err = errors.Join(err, closeErr)
		}
	}()
	root, err := os.OpenRoot(filepath.Dir(lease.dir))
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			version = 0
			err = errors.Join(err, closeErr)
		}
	}()
	source, err := snapshotFile(ctx, root, "index.yaml")
	if err != nil {
		return 0, err
	}
	if !source.exists {
		return 0, nil
	}
	doc, err := LoadDocument("index.yaml", source.data, IndexDocument, 0)
	if err != nil {
		return 0, err
	}
	return doc.Version, nil
}
