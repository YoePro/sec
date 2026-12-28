package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// resolveReadDirectory accepts a checkout root only when its explicit child
// governance registry identifies the ledger. An index at the requested path
// always wins, including invalid indexes which validation must reject. No
// contents-based recursive search or fallback from a malformed registry occurs.
// Contract: governance/README.md (canonical fragment collection);
// governance/governance-schema-v2.md §§2.2,3.1,9.
func resolveReadDirectory(input string) (string, error) {
	info, err := os.Stat(input)
	if err != nil || !info.IsDir() {
		return input, nil
	}
	if _, err := os.Lstat(filepath.Join(input, indexFile)); err == nil {
		return input, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	child := filepath.Join(input, "governance")
	info, err = os.Lstat(filepath.Join(child, indexFile))
	if errors.Is(err, os.ErrNotExist) {
		return input, nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("governance/index.yaml must be a regular registry file")
	}
	return child, nil
}
