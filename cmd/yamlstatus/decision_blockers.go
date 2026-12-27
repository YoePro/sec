package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"sec/internal/governance"
)

// runDecisionBlockerCheck is a read-only canonical-reference audit. Known active
// IDs are valid references but remain unresolved blockers; unknown IDs fail the
// reference check. Neither outcome is a ready-work scheduling decision.
// Contract: governance/governance-schema-v2.md §§6.3,7,9.
func runDecisionBlockerCheck(dir string, asJSON bool, out io.Writer) error {
	report, err := governance.CheckV2WorkspaceDecisionBlockers(context.Background(), dir)
	if err != nil {
		return err
	}
	if err := printDecisionBlockers(out, report, asJSON); err != nil {
		return err
	}
	if !report.ReferencesValid {
		return fmt.Errorf("%d unknown decision blocker references; absence is not closure", report.UnknownReferences)
	}
	return nil
}

func printDecisionBlockers(out io.Writer, report governance.DecisionBlockerReport, asJSON bool) error {
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	if _, err := fmt.Fprintf(out, "Decision blockers: coverage=%s; references_valid=%t; all_blockers_resolved=%t; archive_present=%t; readiness not evaluated\n", report.Coverage, report.ReferencesValid, report.AllBlockersResolved, report.ArchivePresent); err != nil {
		return err
	}
	for _, blocker := range report.Blockers {
		if _, err := fmt.Fprintf(out, "%s:%d: %s (%s, %s): %s %s; unresolved=%t\n", blocker.File, blocker.Line, blocker.PointID, blocker.PointState, blocker.Field, blocker.Decision.ID, blocker.Decision.Membership, blocker.Unresolved); err != nil {
			return err
		}
		if blocker.Decision.File != "" {
			if _, err := fmt.Fprintf(out, "  Decision definition: %s:%d\n", blocker.Decision.File, blocker.Decision.Line); err != nil {
				return err
			}
		}
	}
	for _, reference := range report.HistoricalReferences {
		status, subject := "", ""
		if reference.RecordedStatus != nil {
			status = *reference.RecordedStatus
		}
		if reference.Subject != nil {
			subject = *reference.Subject
		}
		if _, err := fmt.Fprintf(out, "History only: %s:%d: %s; id=%q recorded_status=%q subject=%q\n", reference.File, reference.Line, reference.IntegrationID, reference.ID, status, subject); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(out, "%d active, %d archived, %d unknown references; %d points with unresolved references; %d historical references\n", report.ActiveReferences, report.ArchivedReferences, report.UnknownReferences, report.PointsWithUnresolvedReferences, len(report.HistoricalReferences))
	return err
}
