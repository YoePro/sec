//go:build !linux

package governance

import (
	"errors"
	"io/fs"
	"os"
)

// Fail closed where an atomic no-replace rename implementation is not supplied.
// Contract: governance/governance-schema-v2.md §10, platform durability limits.
func renameWorkspaceFile(*os.Root, string, string) (bool, error) {
	return false, errors.New("atomic no-replace workspace publication is not supported on this OS")
}

func workspaceFileIdentity(fs.FileInfo) string { return "" }
