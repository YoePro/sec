//go:build linux

package governance

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"syscall"

	"golang.org/x/sys/unix"
)

// renameWorkspaceFile uses atomic no-replace renames within an anchored parent.
// A backup or original created after preflight is never silently overwritten.
// Contract: governance/governance-schema-v2.md §10(1),(4)–(6).
func renameWorkspaceFile(root *os.Root, from, to string) (bool, error) {
	if path.Dir(from) != path.Dir(to) {
		return false, errors.New("workspace publication requires sibling renames")
	}
	dir, err := root.Open(path.Dir(from))
	if err != nil {
		return false, err
	}
	err = unix.Renameat2(int(dir.Fd()), path.Base(from), int(dir.Fd()), path.Base(to), unix.RENAME_NOREPLACE)
	return err == nil, errors.Join(err, dir.Close())
}

func workspaceFileIdentity(info fs.FileInfo) string {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%x:%x", uint64(stat.Dev), stat.Ino)
}
