package governance

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// FragmentPathProblem preserves the existing Y01 registration-path policy for
// both model versions. Version-specific operational exclusions are additional
// v2 checks, not a change to legacy discovery/statistics.
// Contract: governance/governance-schema-v2.md §3.1; cmd/yamlstatus/README.md.
func FragmentPathProblem(value string) (string, string) {
	raw := filepath.ToSlash(value)
	if strings.HasPrefix(raw, "/") || filepath.IsAbs(value) || filepath.VolumeName(value) != "" {
		return "", fmt.Sprintf("%q is absolute; register a path relative to the governance directory", value)
	}
	clean := path.Clean(raw)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Sprintf("%q escapes the governance directory", value)
	}
	if clean != raw {
		return "", fmt.Sprintf("%q is not canonical; write %q", value, clean)
	}
	if ext := strings.ToLower(path.Ext(clean)); ext != ".yaml" && ext != ".yml" {
		return "", fmt.Sprintf("%q is not a YAML fragment", value)
	}
	if clean == "index.yaml" {
		return "", "index.yaml cannot register itself as a fragment"
	}
	if strings.SplitN(clean, "/", 2)[0] == "licensing" {
		return "", fmt.Sprintf("%q lies in a non-ledger register directory", value)
	}
	return clean, ""
}
