package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"sec/internal/governance"
)

const migrationReportUsage = `Read-only v1-to-v2 semantic migration report:
  yamlstatus migration-report [-dir governance] [-repo-ref REF] [-json]
Without -repo-ref, records the repository's current Git HEAD. Source hashes also
identify uncommitted ledger bytes. Text prints the reconciliation summary and
all diagnostics; -json includes every source field/record and tentative ID map.
Blocked migration prints its report and exits nonzero. No files are migrated;
-write is unsupported. Comments and supplied review records do not authorize
cutover. See internal/governance/MIGRATION_REPORT.md.`

func runMigrationReport(args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("yamlstatus migration-report", flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, migrationReportUsage) }
	dir := flags.String("dir", "governance", "Governance directory or checkout root")
	reference := flags.String("repo-ref", "", "Explicit recoverable repository reference (default Git HEAD)")
	asJSON := flags.Bool("json", false, "Complete structured reconciliation report")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("migration-report accepts no positional arguments")
	}
	resolved, err := resolveReadDirectory(*dir)
	if err != nil {
		return err
	}
	ctx := context.Background()
	*reference, err = resolveMigrationReference(ctx, resolved, *reference)
	if err != nil {
		return err
	}

	report, reportErr := governance.ReadWorkspaceMigrationReport(ctx, resolved, *reference)
	if report == nil {
		return reportErr
	}
	if *asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return errors.Join(reportErr, encoder.Encode(report))
	}
	if err := printMigrationReport(out, report); err != nil {
		return errors.Join(reportErr, err)
	}
	return reportErr
}
func printMigrationReport(out io.Writer, report *governance.MigrationReport) error {
	if _, err := fmt.Fprintf(out, "Migration report: %s; repository %s; target schema %d / %s\n", report.Status, report.RepositoryReference, report.TargetSchemaVersion, report.TargetVersion); err != nil {
		return err
	}
	count := func(value governance.MigrationReportCounts) string {
		return fmt.Sprintf("%d integrations; points %d (implemented %d, partial %d, remaining %d); verifications %d", value.Integrations, value.Points, value.Implemented, value.Partial, value.Remaining, value.Verifications)
	}
	for _, total := range []struct {
		name  string
		value governance.MigrationReportComparison
	}{{"All", report.Totals.All}, {"Compiler", report.Totals.Compiler}, {"Library", report.Totals.Library}} {
		after := "unavailable"
		if total.value.After != nil {
			after = count(*total.value.After)
		}
		if _, err := fmt.Fprintf(out, "%s before: %s\n%s after: %s\n", total.name, count(total.value.Before), total.name, after); err != nil {
			return err
		}
	}
	for _, file := range report.Files {
		first, last := "none", "none"
		if file.FirstID != nil {
			first = *file.FirstID
			last = *file.LastID
		}
		after := "unavailable"
		if file.Counts.After != nil {
			after = count(*file.Counts.After)
		}
		if _, err := fmt.Fprintf(out, "%s [%s]: %s; after: %s; origin %s, tentative range %s..%s, next %s\n", file.File, file.Scope, count(file.Counts.Before), after, file.Prefix, first, last, file.NextPointID); err != nil {
			return err
		}
		for _, owner := range file.Integrations {
			after := "unavailable"
			if owner.Counts.After != nil {
				after = count(*owner.Counts.After)
			}
			if _, err := fmt.Fprintf(out, "  %s: %s; after: %s\n", owner.ID, count(owner.Counts.Before), after); err != nil {
				return err
			}
		}
	}
	for _, problem := range report.Diagnostics {
		if _, err := fmt.Fprintf(out, "%s:%d: %s: %s\n", problem.File, problem.Line, problem.Field, problem.Message); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(out, "%d diagnostic(s), %d point mappings, %d comment records, %d privacy redaction(s). Complete field/record accounting is available with -json. Installed check: %t.\n", len(report.Diagnostics), len(report.Points), len(report.Comments), len(report.Redactions), report.Coverage.InstalledCheck)
	return err
}

func migrationGitReference(ctx context.Context, root string) (string, error) {
	data, err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--verify", "HEAD").Output()
	if err != nil {
		return "", fmt.Errorf("cannot determine repository HEAD; supply -repo-ref REF")
	}
	return strings.TrimSpace(string(data)), nil
}
