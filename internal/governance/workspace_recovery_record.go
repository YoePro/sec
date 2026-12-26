package governance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

var recoveryHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
var recoveryIdentity = regexp.MustCompile(`^[0-9a-f]+:[0-9a-f]+$`)
var recoveryToken = regexp.MustCompile(`^[A-Za-z0-9]+$`)

// readRecoveryOwner treats operational receipts as closed, untrusted input.
// Duplicate/unknown keys, nulls, invalid paths or inconsistent phase/identity
// facts must never become authorization to remove or overwrite files.
// Contract: governance/governance-schema-v2.md §10, verified safe recovery.
func readRecoveryOwner(raw []byte) (*WorkspaceOwner, error) {
	doc, err := ParseYAML("yamlstatus.lock/owner.json", raw)
	if err != nil {
		return nil, err
	}
	if err := rejectRecoveryNulls(doc.Root); err != nil {
		return nil, err
	}
	if err := checkRecoveryFields(doc.Root, reflect.TypeFor[WorkspaceOwner](), "ownership"); err != nil {
		return nil, err
	}
	var owner WorkspaceOwner
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&owner); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("ownership record has trailing JSON content: %v", err)
	}
	if owner.Version != 1 || strings.TrimSpace(owner.Operation) == "" || owner.ProcessID <= 0 || !recoveryToken.MatchString(owner.OwnerToken) || !validRecoveryTime(owner.Started) || owner.AffectedFiles == nil {
		return nil, fmt.Errorf("invalid ownership version, operation, process, token or timestamp")
	}
	affected := map[string]bool{}
	for _, name := range owner.AffectedFiles {
		if !recoveryPath(name) || affected[name] {
			return nil, fmt.Errorf("invalid/duplicate affected path %q", name)
		}
		affected[name] = true
	}
	if owner.CurrentPath != "" && !affected[owner.CurrentPath] {
		return nil, fmt.Errorf("current path is not affected")
	}
	if owner.Preparation == nil {
		if owner.Phase != "owned" || owner.Transaction != nil || owner.CurrentPath != "" {
			return nil, fmt.Errorf("missing preparation facts for phase %q", owner.Phase)
		}
		return &owner, nil
	}
	inputs := map[string]StagingInput{}
	paths := map[string]bool{}
	for _, input := range owner.Preparation.Inputs {
		if _, duplicate := inputs[input.Path]; duplicate {
			return nil, fmt.Errorf("duplicate preparation input")
		}
		if err := validateRecoveryFingerprint(input); err != nil {
			return nil, err
		}
		inputs[input.Path], paths[input.Path] = input, true
	}
	if len(inputs) == 0 || len(owner.Preparation.Files) != len(affected) || len(affected) == 0 {
		return nil, fmt.Errorf("incomplete preparation inventory")
	}
	seen := map[string]bool{}
	for _, file := range owner.Preparation.Files {
		input, exists := inputs[file.Path]
		if !affected[file.Path] || !exists || seen[file.Path] || file.Backup != file.Path+".bak" || paths[file.Backup] {
			return nil, fmt.Errorf("inconsistent preparation path %q", file.Path)
		}
		seen[file.Path], paths[file.Backup] = true, true
		if file.Delete {
			if !input.Exists || file.Temporary != "" || file.Prepared != nil {
				return nil, fmt.Errorf("invalid deletion record")
			}
		} else {
			prefix := "." + path.Base(file.Path) + ".yamlstatus-stage-"
			base := path.Base(file.Temporary)
			token := strings.TrimSuffix(strings.TrimPrefix(base, prefix), ".tmp")
			if !recoveryPath(file.Temporary) || path.Dir(file.Temporary) != path.Dir(file.Path) || !strings.HasPrefix(base, prefix) || !strings.HasSuffix(base, ".tmp") || !recoveryToken.MatchString(token) || paths[file.Temporary] {
				return nil, fmt.Errorf("invalid/colliding temporary path")
			}
			paths[file.Temporary] = true
			if file.Prepared != nil {
				if !file.Prepared.Exists || file.Prepared.Path != file.Temporary {
					return nil, fmt.Errorf("invalid prepared identity")
				}
				if err := validateRecoveryFingerprint(*file.Prepared); err != nil {
					return nil, err
				}
			}
		}
	}
	if owner.Transaction == nil {
		if !slices.Contains([]string{"staging", "prepared"}, owner.Phase) {
			return nil, fmt.Errorf("invalid preparation phase %q", owner.Phase)
		}
		return &owner, nil
	}
	journal := owner.Transaction
	if journal.Version != 1 || len(journal.Files) != len(owner.Preparation.Files) {
		return nil, fmt.Errorf("invalid transaction version/inventory")
	}
	committedPhases := []string{"committed", "cleaning-committed", "cleanup-complete"}
	uncommittedPhases := []string{"publishing", "backing-up", "installing", "installed", "validating-installed", "rolling-back", "restoring", "restored", "rolled-back"}
	if (journal.Committed && !slices.Contains(committedPhases, owner.Phase)) || (!journal.Committed && !slices.Contains(uncommittedPhases, owner.Phase)) {
		return nil, fmt.Errorf("commit decision conflicts with phase")
	}
	for i, file := range journal.Files {
		prepared := owner.Preparation.Files[i]
		if file.Path != prepared.Path || file.Temporary != prepared.Temporary || file.Backup != prepared.Backup || file.Delete != prepared.Delete || !reflect.DeepEqual(file.Original, inputs[file.Path]) {
			return nil, fmt.Errorf("journal contradicts preparation")
		}
		if !slices.Contains([]string{"pending", "backing-up", "installing", "installed", "restoring", "restored", "removing-backup", "cleaned"}, file.State) || (!journal.Committed && slices.Contains([]string{"removing-backup", "cleaned"}, file.State)) || (journal.Committed && !slices.Contains([]string{"installed", "removing-backup", "cleaned"}, file.State)) {
			return nil, fmt.Errorf("invalid per-file transaction state")
		}
		if file.Delete {
			if file.Replacement != nil || file.ReplacementSHA256 != "" || file.ReplacementMode != 0 {
				return nil, fmt.Errorf("deletion has a replacement")
			}
		} else if prepared.Prepared == nil || !reflect.DeepEqual(file.Replacement, prepared.Prepared) || file.ReplacementSHA256 != file.Replacement.SHA256 || file.ReplacementMode != file.Replacement.Mode {
			return nil, fmt.Errorf("missing/inconsistent replacement fingerprint")
		}
	}
	return &owner, nil
}

func recoveryPath(name string) bool {
	return cleanOperationalPath(name) && !slices.Contains(strings.Split(name, "/"), workspaceLockName)
}

func validRecoveryTime(text string) bool {
	_, err := time.Parse(time.RFC3339Nano, text)
	return err == nil && strings.HasSuffix(text, "Z")
}

func validateRecoveryFingerprint(input StagingInput) error {
	if !recoveryPath(input.Path) {
		return fmt.Errorf("invalid fingerprint path")
	}
	if input.Exists {
		if !recoveryHash.MatchString(input.SHA256) || input.Mode > 0777 || !validRecoveryTime(input.ModTime) || !recoveryIdentity.MatchString(input.Identity) {
			return fmt.Errorf("missing or invalid fingerprint/identity for %s", input.Path)
		}
	} else if input.SHA256 != "" || input.Mode != 0 || input.ModTime != "" || input.Identity != "" {
		return fmt.Errorf("absent input carries fabricated identity")
	}
	return nil
}

func rejectRecoveryNulls(node *yaml.Node) error {
	if node.ShortTag() == "!!null" {
		return fmt.Errorf("null in ownership record")
	}
	for _, child := range node.Content {
		if err := rejectRecoveryNulls(child); err != nil {
			return err
		}
	}
	return nil
}
