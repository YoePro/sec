package governance

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

func appendMigrationHomeRoot(roots []MigrationReportPrivacyRoot) []MigrationReportPrivacyRoot {
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) && filepath.Clean(home) != string(filepath.Separator) {
		roots = append(roots, MigrationReportPrivacyRoot{Name: "HOME", Path: home})
	}
	return roots
}

// readMigrationUpdatePlan snapshots source and reference authority through rooted
// regular-file reads, reuses the closed converter/report and guards the physical
// inventory before returning. It never normalizes source-review discrepancies.
// Contract: governance/governance-schema-v2.md §§3,7,10–12.
func readMigrationUpdatePlan(ctx context.Context, lease *WorkspaceLease, reference string) (*migrationUpdatePlan, error) {
	ledgerDir := filepath.Dir(lease.dir)
	plan := &migrationUpdatePlan{ledgerDir: ledgerDir, ledgerName: filepath.Base(ledgerDir), inputs: map[string]fileSnapshot{}}
	root, err := os.OpenRoot(filepath.Dir(ledgerDir))
	if err != nil {
		return nil, fmt.Errorf("migration repository root unavailable")
	}
	defer root.Close()
	read := func(name string) (fileSnapshot, error) {
		source, err := snapshotFile(ctx, root, name)
		if err != nil {
			if ctx.Err() != nil {
				return source, ctx.Err()
			}
			return source, fmt.Errorf("migration source %s is not a stable regular file", name)
		}
		plan.inputs[name] = source
		return source, nil
	}
	indexPath := path.Join(plan.ledgerName, "index.yaml")
	index, err := read(indexPath)
	if err != nil {
		return nil, err
	}
	if !index.exists {
		return nil, fmt.Errorf("migration requires index.yaml")
	}
	document, err := LoadDocument("index.yaml", index.data, IndexDocument, 0)
	if err != nil {
		return nil, err
	}
	if document.Version == SchemaV2 {
		before, err := readPointWorkspace(ctx, lease)
		if err != nil {
			return nil, err
		}
		if migrationSourceHash(before.data.IndexSource) != migrationSourceHash(index.data) {
			return nil, ErrInputChanged
		}
		if before.data.MixedSchema {
			return nil, fmt.Errorf("migration no-op requires every registered fragment to be v2")
		}
		if _, err := ValidateWorkspaceIntegrity(ctx, before); err != nil {
			return nil, err
		}
		for _, source := range before.data.Fragments {
			// Explicit versions are required for migration acceptance, even though
			// ordinary v2 readers support inherited fragment versions.
			doc, err := LoadDocument(source.Registration.Path, source.Source, FragmentDocument, SchemaV2)
			if err != nil || doc.InheritedVersion {
				return nil, fmt.Errorf("migration no-op requires explicit schema_version 2: %s", source.Registration.Path)
			}
			actual, err := read(path.Join(plan.ledgerName, source.Registration.Path))
			if err != nil {
				return nil, err
			}
			if !actual.exists || migrationSourceHash(actual.data) != migrationSourceHash(source.Source) {
				return nil, ErrInputChanged
			}
		}
		plan.candidate = before
		plan.preview.Unchanged = true
	} else {
		entries := mappingNodeValue(document.Syntax.Root, "fragments")
		if entries == nil || entries.Kind != yaml.SequenceNode {
			return nil, fmt.Errorf("migration requires an explicit fragment registry")
		}
		request := MigrationReportRequest{RepositoryReference: reference, IndexSource: index.data}
		for _, entry := range entries.Content {
			node := mappingNodeValue(entry, "path")
			if node == nil || node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" {
				return nil, fmt.Errorf("migration fragment paths must be text")
			}
			if problem := v2FragmentPathProblem(node.Value); problem != "" {
				return nil, fmt.Errorf("migration fragment path: %s", problem)
			}
			source, err := read(path.Join(plan.ledgerName, node.Value))
			if err != nil {
				return nil, err
			}
			if !source.exists {
				return nil, fmt.Errorf("registered migration source missing: %s", node.Value)
			}
			request.Fragments = append(request.Fragments, MigrationPointInput{File: node.Value, Source: source.data})
		}
		bugs, err := snapshotFile(ctx, root, BugRegistryPath)
		if errors.Is(err, os.ErrNotExist) {
			// With no tracker directory, guard its absence as a final path.
			// The shared engine then rejects even creation of that directory.
			// Never create an authority directory merely to plan migration.
			parent, parentErr := snapshotFile(ctx, root, path.Dir(BugRegistryPath))
			if parentErr != nil || parent.exists {
				return nil, fmt.Errorf("bug authority unavailable or unsafe")
			}
			plan.inputs[path.Dir(BugRegistryPath)] = parent
		} else if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("bug authority is not a stable regular file")
		} else {
			plan.inputs[BugRegistryPath] = bugs
		}
		if bugs.exists {
			request.Bugs = parseBugRegistry(bugs.data)
		}
		report, reportErr := BuildMigrationReport(ctx, request)
		plan.preview.Report = report
		if report != nil {
			redactMigrationReport(report, migrationPrivacyRoots(ledgerDir))
		}
		if reportErr != nil {
			return plan, reportErr
		}
		bodies, err := PlanMigrationBodies(ctx, request.IndexSource, request.Fragments, request.Bugs)
		if err != nil {
			return nil, err
		}
		plan.preview.Changes = cloneRecord(bodies.data.Changes)
		for i := range plan.preview.Changes {
			change := &plan.preview.Changes[i]
			change.Path = path.Join(plan.ledgerName, change.Path)
			plan.preview.Originals = append(plan.preview.Originals, WorkspaceChange{Path: change.Path, Data: plan.inputs[change.Path].data})
		}
		candidate, err := migrationUpdateCandidate(plan.ledgerName, plan.preview.Changes)
		if err != nil {
			return nil, err
		}
		plan.candidate = candidate
	}
	if err := plan.checkSources(ctx, root); err != nil {
		return nil, err
	}
	expected := map[string][]byte{}
	for name, source := range plan.inputs {
		if source.exists {
			expected[name] = source.data
		}
	}
	if err := checkWorkspaceInventory(ctx, plan.ledgerDir, plan.ledgerName, expected, plan.candidate); err != nil {
		return nil, err
	}
	if plan.preview.Report != nil {
		plan.preview.Report.Coverage.PhysicalInventoryChecked = true
	}
	plan.preview.SnapshotID = migrationUpdateFingerprint(plan.inputs)
	return plan, nil
}

func (plan *migrationUpdatePlan) checkSources(ctx context.Context, root *os.Root) error {
	for _, name := range migrationUpdateInputNames(plan.inputs) {
		after, err := snapshotFile(ctx, root, name)
		if err != nil || !plan.inputs[name].equal(after) {
			return fmt.Errorf("%w: migration input %s", ErrInputChanged, name)
		}
	}
	return ctx.Err()
}
func migrationUpdateInputNames(inputs map[string]fileSnapshot) []string {
	names := make([]string, 0, len(inputs))
	for name := range inputs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
func migrationUpdateFingerprint(inputs map[string]fileSnapshot) string {
	hash := sha256.New()
	for _, name := range migrationUpdateInputNames(inputs) {
		record := snapshotRecord(name, inputs[name])
		fmt.Fprintf(hash, "%q:%t:%s:%d:%q:%q\n", name, record.Exists, record.SHA256, record.Mode, record.ModTime, record.Identity)
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

// migrationUpdateCandidate uses the permanent closed readers and global checker;
// it does not define a second acceptance model for converted documents.
// Contract: governance/governance-schema-v2.md §§3–6,10–12.
func migrationUpdateCandidate(ledgerName string, changes []WorkspaceChange) (*WorkspaceDiscovery, error) {
	sources := map[string][]byte{}
	for _, change := range changes {
		sources[change.Path] = change.Data
	}
	indexSource := sources[path.Join(ledgerName, "index.yaml")]
	index, err := ParseV2Index("index.yaml", indexSource)
	if err != nil {
		return nil, err
	}
	data := WorkspaceDiscoverySnapshot{Index: index.Snapshot(), IndexSource: indexSource}
	for _, entry := range data.Index.Fragments {
		source, ok := sources[path.Join(ledgerName, entry.Path)]
		if !ok {
			return nil, fmt.Errorf("missing migration candidate %s", entry.Path)
		}
		doc, err := LoadDocument(entry.Path, source, FragmentDocument, SchemaV2)
		if err != nil {
			return nil, err
		}
		if doc.Version != SchemaV2 || doc.InheritedVersion {
			return nil, fmt.Errorf("migration candidate requires explicit schema_version 2: %s", entry.Path)
		}
		data.Fragments = append(data.Fragments, RegisteredSource{Registration: entry, Version: SchemaV2, Source: source})
	}
	if len(sources) != len(data.Fragments)+1 {
		return nil, fmt.Errorf("unexpected migration candidate document")
	}
	return &WorkspaceDiscovery{data: data}, nil
}
