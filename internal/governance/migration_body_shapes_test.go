package governance

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestMigrationBodiesAlternateObservedShapesAndNullAccounting(t *testing.T) {
	index := []byte("schema_version: 1\nfragments: [{path: compiler.yaml, owns: Compiler}]\n")
	source := []byte(`schema_version: 1
area: compiler
purpose: Alternate legacy shapes
integrations:
  - id: alternate
    status: planned
    remaining: []
    audited: "2020-01-02"
    integrated: null
    explicit_document_revision: null
    bug_reference: null
    baseline: {repository_head: old-nested-head, tree: old-tree, worktree: '${P15_BASELINE}', state: historical state}
    repository_head: separate-head
    repository_baseline: separate-reference
    evidence: [" exact reference λ ", " exact reference λ "]
    replaces: [one.md, two.md]
    traceability: {availability_and_refinement: rules/memory/ownership.md sections 5 and 18, call_transfer: [Rule one, Rule two]}
    identified_bugs: [{id: contextual-finding, severity: medium, description: Historical finding}]
    dependencies: [{id: contextual-integration}]
    decision_dependencies: [{id: MD-001}]
    verification: []
`)
	plan, err := PlanMigrationBodies(context.Background(), index, []MigrationPointInput{{File: "compiler.yaml", Source: source}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owner := migrationConvertedOwner(t, plan)
	if owner.Audit.Date.String() != "2020-01-02" || owner.Audit.Performed != nil || owner.Lifecycle != nil || owner.Documents.Primary != nil || owner.Bugs != nil {
		t.Fatal("unknown facts invented", owner)
	}
	if *owner.Repository.Head != "separate-head" || *owner.Repository.Baseline.RepositoryHead != "old-nested-head" || *owner.Repository.Baseline.Reference != "separate-reference" || len(owner.Traceability.Groups) != 2 || len(owner.Documents.Replaces) != 2 {
		t.Fatal(owner)
	}
	if owner.Verifications == nil || len(owner.Verifications) != 0 || len(owner.Evidence.References) != 2 || owner.Evidence.References[0] != owner.Evidence.References[1] || owner.DesignDecisions.References[0].RecordedStatus != nil {
		t.Fatal("loss or invented record")
	}
	omitted := 0
	for _, account := range plan.Snapshot().Fields {
		if account.Disposition == "omitted-unknown" {
			omitted++
			if account.Source.Line == 0 || len(account.Destinations) == 0 {
				t.Fatal(account)
			}
		}
	}
	if omitted != 3 {
		t.Fatal("missing omission accounting", omitted)
	}
	// Historical false is a real boolean fact, not an unknown date or a state.
	source = []byte(strings.Replace(strings.Replace(string(source), "audited: \"2020-01-02\"", "audited: false", 1), "integrated: null", "integrated: false", 1))
	plan, err = PlanMigrationBodies(context.Background(), index, []MigrationPointInput{{File: "compiler.yaml", Source: source}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	owner = migrationConvertedOwner(t, plan)
	if owner.Audit.Performed == nil || *owner.Audit.Performed || owner.Lifecycle.IntegrationConfirmed == nil || *owner.Lifecycle.IntegrationConfirmed {
		t.Fatal("lost false history")
	}
}
func TestMigrationBodiesVerificationPerOwnerAndNoHistoricalFabrication(t *testing.T) {
	index := []byte("schema_version: 1\nfragments: [{path: compiler.yaml, owns: Compiler}, {path: stdlib.yaml, owns: Library, implementation_scope: library}]\n")
	source := []byte(`schema_version: 1
area: example
purpose: Historical evidence
integrations:
  - id: OWNER
    status: planned
    required_tests: [{id: COMP-000001, expectation: A requirement is not point proof}]
    verification:
      - command: actual failed command
        result: FAILED actual historical result
      - command: actual failed command
        result: FAILED actual historical result
`)
	inputs := []MigrationPointInput{{File: "compiler.yaml", Source: []byte(strings.Replace(string(source), "OWNER", "compiler.evidence", 1))}, {File: "stdlib.yaml", Source: []byte(strings.Replace(string(source), "OWNER", "library.evidence", 1))}}
	plan, err := PlanMigrationBodies(context.Background(), index, inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	data := plan.Snapshot()
	parsedIndex, err := ParseV2Index("index.yaml", data.Changes[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range data.Changes[1:] {
		fragment, err := ParseV2Fragment(change.Path, change.Data, parsedIndex)
		if err != nil {
			t.Fatal(err)
		}
		owner := fragment.Snapshot().Integrations[0]
		if len(owner.Implemented)+len(owner.Partial)+len(owner.Remaining) != 0 || len(owner.Verifications) != 2 || !reflect.DeepEqual(owner.Verifications[0], owner.Verifications[1]) || owner.Verifications[0].Date != nil || owner.Specification.RequiredTests[0].Description != nil {
			t.Fatal("scope, duplicates, state or omissions changed", owner)
		}
	}
}
