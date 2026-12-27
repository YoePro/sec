package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"sec/internal/governance"
)

// runBugReferenceCheck is an opt-in v2 identity-reference audit. Its shared
// engine validates the entire workspace, and reads only the separate tracker's
// authoritative registry. It never mutates bugs, decisions or ledger data.
// Contract: governance/governance-schema-v2.md §§7,9; bug-reports/README.md.
func runBugReferenceCheck(dir string, jsonOutput bool, out io.Writer) error {
	ctx := context.Background()
	discovery, err := governance.DiscoverV2Workspace(ctx, dir)
	if err != nil {
		return err
	}
	// Do not touch the external authority for an invalid governance workspace.
	if _, err := governance.ValidateWorkspaceIntegrity(ctx, discovery); err != nil {
		return err
	}
	root, err := referenceRoot(dir)
	if err != nil {
		return err
	}
	registry, err := governance.ReadBugRegistry(ctx, root)
	if err != nil {
		return err
	}
	report, err := governance.CheckWorkspaceBugReferences(ctx, discovery, registry)
	if err != nil {
		return err
	}
	if err := printBugReferenceReport(out, report, jsonOutput); err != nil {
		return err
	}
	if !report.Verified {
		return fmt.Errorf("bug references are not fully verified: authority=%s, broken=%d, unverifiable=%d", report.Authority.State, report.BrokenReferences, report.UnverifiableReferences)
	}
	return nil
}

func printBugReferenceReport(out io.Writer, report governance.BugReferenceReport, jsonOutput bool) error {
	if jsonOutput {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	if _, err := fmt.Fprintf(out, "Bug references: coverage=%s; authority=%s; verified=%t\n", report.Coverage, report.Authority.State, report.Verified); err != nil {
		return err
	}
	if report.Authority.Problem != nil {
		if _, err := fmt.Fprintln(out, report.Authority.Problem); err != nil {
			return err
		}
	}
	for _, ref := range report.References {
		if _, err := fmt.Fprintf(out, "%s:%d: %s (%s): %s %s [%s]\n", ref.File, ref.Line, ref.IntegrationID, ref.Field, ref.ID, ref.State, ref.Scope); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(out, "%d verified, %d broken, %d unverifiable references\n", report.VerifiedReferences, report.BrokenReferences, report.UnverifiableReferences)
	return err
}
