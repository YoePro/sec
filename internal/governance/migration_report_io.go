package governance

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

// ReadWorkspaceMigrationReport reads one stable complete registered snapshot
// under the shared reader lease. Physical discovery shares the existing name-
// only inventory policy; no source files outside the ledger/tracker are read.
// This read-only operation never creates a candidate writer or migrates data.
// Contract: governance/governance-schema-v2.md §§9–10,12.
func ReadWorkspaceMigrationReport(ctx context.Context, dir, reference string) (report *MigrationReport, err error) {
	lease, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := lease.Close(); closeErr != nil {
			report = nil
			err = errors.Join(err, closeErr)
		}
	}()
	ledgerDir := filepath.Dir(lease.dir)
	privacyRoots := migrationPrivacyRoots(ledgerDir)
	defer func() {
		if report != nil {
			redactMigrationReport(report, privacyRoots)
		}
	}()
	root, err := os.OpenRoot(ledgerDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	index, err := snapshotFile(ctx, root, "index.yaml")
	if err != nil {
		return nil, fmt.Errorf("migration index could not be read as a stable regular file")
	}
	request := MigrationReportRequest{RepositoryReference: reference, IndexSource: index.data}
	if !index.exists {
		return BuildMigrationReport(ctx, request)
	}
	document, parseErr := LoadDocument("index.yaml", index.data, IndexDocument, 0)
	snapshots := map[string]fileSnapshot{"index.yaml": index}
	registered := map[string]bool{}
	var discovery []Diagnostic
	if parseErr == nil && document.Version == SchemaV1 {
		entries := mappingNodeValue(document.Syntax.Root, "fragments")
		if entries != nil && entries.Kind == yaml.SequenceNode {
			for _, entry := range entries.Content {
				if entry.Kind != yaml.MappingNode {
					continue
				}
				pathNode := mappingNodeValue(entry, "path")
				if pathNode == nil || pathNode.Kind != yaml.ScalarNode {
					continue
				}
				file := pathNode.Value
				if problem := v2FragmentPathProblem(file); problem != "" {
					continue
				}
				if registered[file] {
					continue
				}
				registered[file] = true
				snapshot, readErr := snapshotFile(ctx, root, file)
				if readErr != nil || !snapshot.exists {
					discovery = append(discovery, Diagnostic{File: file, Field: "source", Message: "registered source missing or not a stable regular file"})
					continue
				}
				snapshots[file] = snapshot
				request.Fragments = append(request.Fragments, MigrationPointInput{File: file, Source: snapshot.data})
			}
		}
	}
	inventoryErr := walkV2Candidates(ctx, root.FS(), func(name string) error {
		if !registered[name] {
			discovery = append(discovery, Diagnostic{File: name, Field: "registration", Message: "unregistered ledger source"})
		}
		return nil
	})
	if inventoryErr != nil {
		discovery = append(discovery, Diagnostic{Field: "inventory", Message: "physical ledger inventory could not be checked"})
	}
	request.Bugs, err = ReadBugRegistry(ctx, filepath.Dir(ledgerDir))
	if err != nil {
		return nil, err
	}
	report, err = BuildMigrationReport(ctx, request)
	if report == nil {
		return nil, err
	}
	report.Coverage.PhysicalInventoryChecked = inventoryErr == nil
	for file, before := range snapshots {
		after, readErr := snapshotFile(ctx, root, file)
		if readErr != nil || !before.equal(after) {
			discovery = append(discovery, Diagnostic{File: file, Field: "source", Message: "source changed during migration reporting"})
		}
	}
	// Repeat the name-only walk to catch a noncooperating inventory change.
	seen := map[string]bool{}
	if walkErr := walkV2Candidates(ctx, root.FS(), func(name string) error { seen[name] = true; return nil }); walkErr != nil {
		discovery = append(discovery, Diagnostic{Field: "inventory", Message: "physical inventory changed or became unavailable"})
	} else {
		for file := range registered {
			if !seen[file] {
				discovery = append(discovery, Diagnostic{File: file, Field: "inventory", Message: "registered source disappeared during reporting"})
			}
		}
		for file := range seen {
			if !registered[file] {
				discovery = append(discovery, Diagnostic{File: file, Field: "inventory", Message: "unregistered source present after reporting"})
			}
		}
	}
	if len(discovery) > 0 {
		for _, problem := range discovery {
			appendMigrationReportDiagnostic(report, problem)
		}
		report.Status = "blocked"
		invalidateMigrationReportCandidate(report)
		report.Coverage.PhysicalInventoryChecked = false
		sortMigrationReportDiagnostics(report)
		return report, fmt.Errorf("%w: source inventory or snapshot failed", ErrMigrationReportBlocked)
	}
	sortMigrationReportDiagnostics(report)
	return report, err
}

func sortMigrationReportDiagnostics(report *MigrationReport) {
	sort.SliceStable(report.Diagnostics, func(i, j int) bool {
		a, b := report.Diagnostics[i], report.Diagnostics[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Field != b.Field {
			return a.Field < b.Field
		}
		return a.Message < b.Message
	})
}
func invalidateMigrationReportCandidate(report *MigrationReport) {
	report.CandidateIndexSHA256 = nil
	report.Coverage.CandidateSchemaValid, report.Coverage.CandidateIntegrityValid = false, false
	report.Coverage.InputSetComplete = false
	report.Totals.All.After, report.Totals.Compiler.After, report.Totals.Library.After = nil, nil, nil
	clearFields := func(fields []MigrationReportField) {
		for i := range fields {
			fields[i].Targets = []MigrationReportTarget{}
			if fields[i].Disposition == "converted" || fields[i].Disposition == "equivalent" {
				fields[i].Disposition = "mapped-unvalidated"
			}
		}
	}
	clearFields(report.IndexFields)
	for i := range report.Files {
		file := &report.Files[i]
		file.Counts.After = nil
		file.CandidateSHA256 = nil
		file.CandidateSchemaVersion = nil
		clearFields(file.Headers)
		for j := range file.Integrations {
			file.Integrations[j].Counts.After = nil
			clearFields(file.Integrations[j].Fields)
		}
	}
	for i := range report.Comments {
		report.Comments[i].Disposition = "not-compared"
	}
}
