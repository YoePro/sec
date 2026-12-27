package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sec/internal/governance"
)

type DecisionReference = governance.DecisionTextReference
type DecisionReferenceFile = governance.DecisionTextReferenceFile
type DecisionReferenceReport = governance.DecisionTextReferenceReport

// decisionLedgerIDs reads canonical decision identities; a present decision
// remains tracked even when its status is decided-implementation-pending.
// Contract: cmd/yamlstatus/IDEAS.md §5; missing-decisions.yaml purpose.
func decisionLedgerIDs(root string) (map[string]bool, error) {
	source, err := os.ReadFile(filepath.Join(root, governance.ActiveDecisionsPath))
	if err != nil {
		return nil, err
	}
	identities, err := governance.DecisionIdentities(governance.ActiveDecisionsPath, source)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, id := range identities {
		ids[string(id)] = true
	}
	return ids, nil
}

// findDecisionReferences retains the legacy narrow wording audit through the shared scanner.
// Contract: cmd/yamlstatus/IDEAS.md §5; governance/governance-schema-v2.md §7.
func findDecisionReferences(root, governanceDir, query string) (DecisionReferenceReport, error) {
	if query != "closed" && !governance.IsDecisionID(query) {
		return DecisionReferenceReport{Query: query, Files: []DecisionReferenceFile{}}, fmt.Errorf("-md requires an exact MD-NNN ID or closed")
	}
	ids, err := decisionLedgerIDs(root)
	if err != nil {
		return DecisionReferenceReport{Query: query, PossibleStaleBlockers: query == "closed", Files: []DecisionReferenceFile{}}, err
	}
	identities := []governance.DecisionID{}
	for id := range ids {
		identities = append(identities, governance.DecisionID(id))
	}
	return governance.FindDecisionTextReferences(context.Background(), root, governanceDir, query, identities)
}

// printDecisionReferences groups every occurrence by file; closed-mode wording
// is explicitly advisory and never writes or reclassifies a decision.
// Contract: cmd/yamlstatus/IDEAS.md §5.
func printDecisionReferences(out io.Writer, report DecisionReferenceReport, asJSON bool) error {
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	if report.PossibleStaleBlockers {
		if _, err := fmt.Fprintln(out, "Possible stale blocker references (IDs absent from missing-decisions.yaml; review wording):"); err != nil {
			return err
		}
	}
	for _, file := range report.Files {
		if _, err := fmt.Fprintln(out, file.File); err != nil {
			return err
		}
		for _, ref := range file.References {
			if _, err := fmt.Fprintf(out, "  %d:%d %s: %s\n", ref.Line, ref.Column, ref.ID, ref.Text); err != nil {
				return err
			}
		}
	}
	return nil
}
