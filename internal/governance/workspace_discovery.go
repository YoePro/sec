package governance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const RegistryDiscoveryOnly Coverage = "registry-discovery-only"

// RegisteredSource binds exact source bytes/version to the actual registration,
// never a scope or origin guessed from the filename. Bodies are not certified
// locally/globally by discovery; consumers must invoke the relevant adapters.
type RegisteredSource struct {
	Registration    FragmentRegistration
	Version         SchemaVersion
	SchemaInherited bool
	Source          []byte
}

type WorkspaceDiscoverySnapshot struct {
	Index       IndexSnapshot
	IndexSource []byte
	Fragments   []RegisteredSource
	MixedSchema bool
	Warnings    []string
}

type WorkspaceDiscovery struct{ data WorkspaceDiscoverySnapshot }

func (discovery *WorkspaceDiscovery) Coverage() Coverage {
	if discovery == nil {
		return ""
	}
	return RegistryDiscoveryOnly
}

func (discovery *WorkspaceDiscovery) Snapshot() WorkspaceDiscoverySnapshot {
	return cloneRecord(discovery.data)
}

// DiscoveryProblems retains deterministic file/field diagnostics instead of
// silently returning an incomplete workspace or a malformed index as absent.
type DiscoveryProblems struct{ Problems []Diagnostic }

func (problems *DiscoveryProblems) Error() string {
	var lines []string
	for _, problem := range problems.Problems {
		lines = append(lines, problem.Error())
	}
	return strings.Join(lines, "\n")
}

// DiscoverV2Workspace reads one v2 registry and all registered sources under a
// compatible read lease. It validates local index policy and actual registry
// completeness. Mixed supported fragment versions are labeled, not mistaken
// for full v2 conformance. Missing/invalid indexes never become standalone mode.
// No files outside the ledger root or auxiliary roles are read. Only operational
// lock artifacts may be created by acquisition; data/IDs are never changed.
// Contract: governance/governance-schema-v2.md §§2.2,3.1–3.3,9–10; plan V2-04.
func DiscoverV2Workspace(ctx context.Context, ledgerDir string) (result *WorkspaceDiscovery, err error) {
	lease, err := AcquireWorkspaceRead(ctx, ledgerDir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := lease.Close(); closeErr != nil {
			result, err = nil, errors.Join(err, closeErr)
		}
	}()
	root, err := os.OpenRoot(filepath.Dir(lease.dir))
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			result, err = nil, errors.Join(err, closeErr)
		}
	}()
	return discoverV2Root(ctx, root)
}

// discoverV2Root is shared by read discovery and allocation under an existing
// exclusive writer. The caller must retain its compatible lease and root.
// Contract: governance/governance-schema-v2.md §§3.1,9–10.
func discoverV2Root(ctx context.Context, root *os.Root) (*WorkspaceDiscovery, error) {
	indexInput, err := snapshotFile(ctx, root, "index.yaml")
	if err != nil {
		return nil, nodeError("index.yaml", nil, "", fmt.Sprintf("required v2 registry cannot be read: %v", err))
	}
	if !indexInput.exists {
		return nil, nodeError("index.yaml", nil, "", "required v2 registry is missing; standalone scope is not inferred")
	}
	index, err := ParseV2Index("index.yaml", indexInput.data)
	if err != nil {
		return nil, err
	}
	data := WorkspaceDiscoverySnapshot{Index: index.Snapshot(), IndexSource: indexInput.data, Fragments: []RegisteredSource{}, Warnings: []string{}}
	registered := make(map[string]FragmentRegistration, len(data.Index.Fragments))
	for _, registration := range data.Index.Fragments {
		registered[registration.Path] = registration
	}
	var problems []Diagnostic
	seen := map[string]bool{}
	err = walkV2Candidates(ctx, root.FS(), func(name string) error {
		registration, known := registered[name]
		if !known {
			problems = append(problems, Diagnostic{File: name, Field: "registration", Message: "YAML fragment candidate is not registered in index.yaml"})
			return nil
		}
		seen[name] = true
		source, readErr := snapshotFile(ctx, root, name)
		if readErr != nil || !source.exists {
			problems = append(problems, Diagnostic{File: name, Field: "source", Message: fmt.Sprintf("registered source must be a readable regular file with real directory parents: %v", readErr)})
			return nil
		}
		doc, loadErr := LoadDocument(name, source.data, FragmentDocument, SchemaV2)
		if loadErr != nil {
			var diagnostic *Diagnostic
			if errors.As(loadErr, &diagnostic) {
				problems = append(problems, *diagnostic)
			} else {
				problems = append(problems, Diagnostic{File: name, Message: loadErr.Error()})
			}
			return nil
		}
		data.Fragments = append(data.Fragments, RegisteredSource{registration, doc.Version, doc.InheritedVersion, source.data})
		if doc.Version != SchemaV2 {
			data.MixedSchema = true
			data.Warnings = append(data.Warnings, name+": schema v1 in a v2 registry; complete v2 validation and v2-only global operations are unavailable")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i, registration := range data.Index.Fragments {
		if !seen[registration.Path] {
			problems = append(problems, Diagnostic{File: "index.yaml", Field: fmt.Sprintf("fragments[%d].path", i+1), Message: "registered fragment missing from regular ledger discovery: " + registration.Path})
		}
	}
	if len(problems) > 0 {
		sort.SliceStable(problems, func(i, j int) bool {
			if problems[i].File != problems[j].File {
				return problems[i].File < problems[j].File
			}
			return problems[i].Field < problems[j].Field
		})
		return nil, &DiscoveryProblems{Problems: problems}
	}
	return &WorkspaceDiscovery{data: data}, nil
}
