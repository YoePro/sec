package governance

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

var ErrMigrationReportBlocked = errors.New("migration report is blocked; source review required")

// BuildMigrationReport accounts for the complete original snapshot and the
// converter's actual result. Blocked conversion still returns a report, with
// unknown after-values and a non-success error; no candidate is published.
// Contract: governance/governance-schema-v2.md §12.
func BuildMigrationReport(ctx context.Context, request MigrationReportRequest) (result *MigrationReport, resultErr error) {
	if err := validateMigrationReportPrivacy(request.PrivacyRoots); err != nil {
		return nil, err
	}
	defer func() {
		if result != nil {
			redactMigrationReport(result, request.PrivacyRoots)
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.RepositoryReference) == "" || strings.ContainsAny(request.RepositoryReference, " \t\r\n\\:") || filepath.IsAbs(request.RepositoryReference) {
		return nil, fmt.Errorf("migration report requires a nonempty portable repository reference")
	}
	report := &MigrationReport{Redactions: []MigrationReportRedaction{}, SchemaVersion: 1, Kind: "governance-migration-report", Status: "blocked", RepositoryReference: request.RepositoryReference, Policy: "governance-schema-v2.md §§11–12; locked initial prefixes", TargetSchemaVersion: 2, TargetVersion: InitialMigrationTargetVersion, IndexSHA256: migrationSourceHash(request.IndexSource), BugAuthority: request.Bugs.Snapshot(), IndexFields: []MigrationReportField{}, Files: []MigrationReportFile{}, Points: []MigrationReportPoint{}, InsertedLists: []MigrationReportListInsertion{}, ApprovedCorrections: cloneRecord(request.ApprovedCorrections), Comments: []MigrationReportComment{}, Diagnostics: []MigrationReportDiagnostic{}}
	if report.ApprovedCorrections == nil {
		report.ApprovedCorrections = []MigrationReportCorrection{}
	}
	for _, correction := range request.ApprovedCorrections {
		if strings.TrimSpace(correction.Reference) == "" || strings.TrimSpace(correction.Description) == "" {
			return nil, fmt.Errorf("supplied correction references require explicit reference and description; they do not waive conversion checks")
		}
		for _, file := range correction.Files {
			if problem := v2FragmentPathProblem(file); problem != "" {
				return nil, fmt.Errorf("correction file: %s", problem)
			}
		}
	}
	index, err := ParseYAML("index.yaml", request.IndexSource)
	if err != nil {
		return blockedMigrationReport(report, err)
	}
	report.IndexSource = migrationReportValue(index.Root)
	ordered, err := migrationPointInputs(request.IndexSource, request.Fragments)
	if err != nil {
		return blockedMigrationReport(report, err)
	}
	knownFiles := map[string]bool{}
	for _, input := range ordered {
		knownFiles[input.File] = true
	}
	for _, correction := range request.ApprovedCorrections {
		for _, file := range correction.Files {
			if !knownFiles[file] {
				return nil, fmt.Errorf("correction references an unregistered source file")
			}
		}
	}
	report.Coverage.InputSetComplete = true
	points, err := PlanMigrationPointLists(ctx, request.IndexSource, ordered)
	if err != nil {
		return blockedMigrationReport(report, err)
	}
	report.Coverage.SourceSyntaxChecked, report.Coverage.PointIdentityMapped = true, true
	for _, point := range points.data.Identities {
		location := point.Source
		report.Points = append(report.Points, MigrationReportPoint{File: location.File, Line: location.Line, IntegrationID: location.IntegrationID, State: location.List, Position: location.PointIndex, CanonicalID: point.CanonicalID, LegacyID: clonePointer(point.LegacyID), SourceTextField: point.SourceTextField})
	}
	for _, location := range points.data.InsertedLists {
		report.InsertedLists = append(report.InsertedLists, MigrationReportListInsertion{File: location.File, Line: location.Line, Field: location.Field, IntegrationID: location.IntegrationID, State: location.List})
	}
	body, conversionErr := PlanMigrationBodies(ctx, request.IndexSource, ordered, request.Bugs)
	accounts := []MigrationFieldAccount{}
	candidate := map[string]*SyntaxDocument{}
	if conversionErr == nil {
		accounts = body.data.Fields
		for _, change := range body.data.Changes {
			document, err := ParseYAML(change.Path, change.Data)
			if err != nil {
				return nil, err
			}
			candidate[change.Path] = document
		}
		hash := migrationSourceHash(candidate["index.yaml"].Source)
		report.CandidateIndexSHA256 = &hash
		report.Status = "ready-for-review"
		report.Coverage.CandidateSchemaValid, report.Coverage.CandidateIntegrityValid = true, true
	} else {
		var problems *MigrationConversionProblems
		if errors.As(conversionErr, &problems) {
			accounts = problems.accounts
			for _, problem := range problems.Problems {
				appendMigrationReportDiagnostic(report, problem)
			}
		} else {
			appendMigrationReportDiagnostic(report, migrationConversionError("index.yaml", conversionErr))
		}
	}
	var afterIndex *yaml.Node
	if doc := candidate["index.yaml"]; doc != nil {
		afterIndex = doc.Root
	}
	for i := 0; i < len(index.Root.Content); i += 2 {
		key, node := index.Root.Content[i].Value, index.Root.Content[i+1]
		disposition := "converted"
		if afterIndex == nil {
			disposition = "not-compared"
		}
		report.IndexFields = append(report.IndexFields, migrationReportField(key, node, migrationReportPointer("", key), afterIndex, disposition, []string{key}))
	}
	report.Comments = append(report.Comments, migrationReportComments("index.yaml", index.Root, candidate["index.yaml"])...)
	if conversionErr == nil {
		report.Totals.All.After = &MigrationReportCounts{}
		report.Totals.Compiler.After = &MigrationReportCounts{}
		report.Totals.Library.After = &MigrationReportCounts{}
	}
	registrations := mappingNodeValue(index.Root, "fragments")
	for i, input := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		source, err := ParseYAML(input.File, input.Source)
		if err != nil {
			return nil, err
		}
		file, err := migrationReportFileRows(input, source, candidate[input.File], registrations.Content[i], points.data.Fragments[i], accounts)
		if err != nil {
			return nil, err
		}
		report.Files = append(report.Files, file)
		migrationReportAdd(&report.Totals.All.Before, file.Counts.Before)
		scope := &report.Totals.Compiler
		if file.Scope == "library" {
			scope = &report.Totals.Library
		}
		migrationReportAdd(&scope.Before, file.Counts.Before)
		if file.Counts.After != nil {
			migrationReportAdd(report.Totals.All.After, *file.Counts.After)
			migrationReportAdd(scope.After, *file.Counts.After)
		}
		report.Comments = append(report.Comments, migrationReportComments(input.File, source.Root, candidate[input.File])...)
	}
	report.Coverage.FieldRecordAccounting = true
	report.Coverage.SourceTotalsAvailable = true
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if conversionErr != nil {
		return report, fmt.Errorf("%w: %d diagnostic(s)", ErrMigrationReportBlocked, len(report.Diagnostics))
	}
	return report, nil
}
func blockedMigrationReport(report *MigrationReport, err error) (*MigrationReport, error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil, err
	}
	appendMigrationReportDiagnostic(report, migrationConversionError("index.yaml", err))
	return report, fmt.Errorf("%w: input validation failed", ErrMigrationReportBlocked)
}
func appendMigrationReportDiagnostic(report *MigrationReport, problem Diagnostic) {
	report.Diagnostics = append(report.Diagnostics, MigrationReportDiagnostic{File: problem.File, Line: problem.Line, Field: problem.Field, Message: problem.Message})
}
func migrationReportNumber(parent string, index int) string {
	return migrationReportPointer(parent, strconv.Itoa(index))
}
