package governance

import (
	"context"
	"fmt"
	"os"
	"sort"

	"gopkg.in/yaml.v3"
)

const BugRegistryPath = "bug-reports/index.yaml"

type BugAuthorityState string

const (
	BugAuthorityAvailable   BugAuthorityState = "available"
	BugAuthorityUnavailable BugAuthorityState = "unavailable"
	BugAuthorityInvalid     BugAuthorityState = "invalid"
)

// BugRegistry is an immutable reference-identity projection of the independent
// tracker, never a point record or bug-lifecycle manager. Unknown tracker
// metadata is intentionally not interpreted. Invalid input exposes no partial
// set of known IDs. Contract: governance/governance-schema-v2.md §7;
// bug-reports/README.md — canonical ledger and ledger IDs.
type BugRegistry struct {
	state   BugAuthorityState
	ids     map[BugID]bool
	problem *Diagnostic
}

type BugRegistrySnapshot struct {
	File    string            `json:"file"`
	State   BugAuthorityState `json:"state"`
	IDs     []BugID           `json:"ids"`
	Problem *Diagnostic       `json:"problem,omitempty"`
}

func (registry *BugRegistry) Snapshot() BugRegistrySnapshot {
	result := BugRegistrySnapshot{File: BugRegistryPath, State: BugAuthorityUnavailable, IDs: []BugID{}}
	if registry == nil || (registry.state != BugAuthorityAvailable && registry.state != BugAuthorityUnavailable && registry.state != BugAuthorityInvalid) {
		result.Problem = &Diagnostic{File: BugRegistryPath, Message: "bug registry has not been loaded"}
		return result
	}
	result.State = registry.state
	if registry.problem != nil {
		copy := *registry.problem
		result.Problem = &copy
	}
	for id := range registry.ids {
		result.IDs = append(result.IDs, id)
	}
	sort.Slice(result.IDs, func(i, j int) bool { return result.IDs[i] < result.IDs[j] })
	return result
}

// ReadBugRegistry reads one stable regular-file snapshot below the supplied
// repository root; no report Markdown, corrections, or lifecycle files are read
// or written. Missing/unreadable data is unavailable, syntactically or
// structurally invalid authority is invalid, and cancellation is an operation
// error. OS errors are summarized without leaking expanded private root paths.
// Contract: governance/governance-schema-v2.md §§7,9; bug-reports/README.md.
func ReadBugRegistry(ctx context.Context, repositoryRoot string) (*BugRegistry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	unavailable := func(message string) (*BugRegistry, error) {
		return &BugRegistry{state: BugAuthorityUnavailable, problem: &Diagnostic{File: BugRegistryPath, Message: message}}, nil
	}
	root, err := os.OpenRoot(repositoryRoot)
	if err != nil {
		return unavailable("bug registry root is unavailable")
	}
	snapshot, readErr := snapshotFile(ctx, root, BugRegistryPath)
	closeErr := root.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if readErr != nil || closeErr != nil {
		return unavailable("bug registry could not be read as a stable regular file")
	}
	if !snapshot.exists {
		return unavailable("bug registry is missing")
	}
	registry := parseBugRegistry(snapshot.data)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return registry, nil
}

// parseBugRegistry validates only the existing schema-1 registry identity
// contract. Every report needs a canonical BUG ID; status, severity, evidence,
// report paths and future metadata remain owned by the independent tracker.
// Contract: governance/governance-schema-v2.md §7; bug-reports/README.md.
func parseBugRegistry(source []byte) *BugRegistry {
	invalid := func(err error) *BugRegistry {
		diagnostic, ok := err.(*Diagnostic)
		if !ok {
			diagnostic = &Diagnostic{File: BugRegistryPath, Message: err.Error()}
		}
		return &BugRegistry{state: BugAuthorityInvalid, problem: diagnostic}
	}
	document, err := ParseYAML(BugRegistryPath, source)
	if err != nil {
		return invalid(err)
	}
	root := document.Root
	if root.Kind != yaml.MappingNode {
		return invalid(nodeError(BugRegistryPath, root, "", "bug registry must be a mapping"))
	}
	version := mappingNodeValue(root, "schema_version")
	validVersion := version != nil && version.Kind == yaml.ScalarNode && version.ShortTag() == "!!int"
	if validVersion {
		var number int
		validVersion = version.Decode(&number) == nil && number == 1
	}
	if !validVersion {
		return invalid(nodeError(BugRegistryPath, root, "schema_version", "bug registry requires integer schema_version 1"))
	}
	reports := mappingNodeValue(root, "reports")
	if reports == nil || reports.Kind != yaml.SequenceNode {
		return invalid(nodeError(BugRegistryPath, root, "reports", "bug registry requires a reports list"))
	}
	seen := map[BugID]int{}
	result := &BugRegistry{state: BugAuthorityAvailable, ids: map[BugID]bool{}}
	for i, report := range reports.Content {
		field := fmt.Sprintf("reports[%d]", i+1)
		if report.Kind != yaml.MappingNode {
			return invalid(nodeError(BugRegistryPath, report, field, "report must be a mapping"))
		}
		node := mappingNodeValue(report, "id")
		if node == nil {
			return invalid(nodeError(BugRegistryPath, report, field+".id", "report ID is required"))
		}
		if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" || !bugPattern.MatchString(node.Value) {
			return invalid(nodeError(BugRegistryPath, node, field+".id", "bug ID must match ^BUG-[0-9]{6}$"))
		}
		id := BugID(node.Value)
		if first, ok := seen[id]; ok {
			return invalid(nodeError(BugRegistryPath, node, field+".id", fmt.Sprintf("duplicate bug ID %s; first definition at line %d", id, first)))
		}
		seen[id] = node.Line
		result.ids[id] = true
	}
	return result
}
