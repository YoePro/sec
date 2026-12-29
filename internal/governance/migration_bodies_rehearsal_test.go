package governance

import (
	"os"
	"path/filepath"
	"testing"
)

// The full converter may correctly block on unresolved real source anomalies.
// This rehearsal reports them without authorizing corrections or migration;
// historical verification is independently compared for every source owner.
func TestMigrationBodiesCurrentWorkspace(t *testing.T) {
	dir := os.Getenv("SEC_GOVERNANCE_REHEARSAL")
	if dir == "" {
		t.Skip("set SEC_GOVERNANCE_REHEARSAL for explicit read-only body conversion rehearsal")
	}
	ctx := lockTestContext(t)
	lease, err := AcquireWorkspaceRead(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := lease.Close(); err != nil {
			t.Error(err)
		}
	}()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	indexSource, err := root.ReadFile("index.yaml")
	if err != nil {
		t.Fatal(err)
	}
	index, err := LoadDocument("index.yaml", indexSource, IndexDocument, 0)
	if err != nil {
		t.Fatal(err)
	}
	if index.Version != SchemaV1 {
		t.Fatal("expected unmigrated registry")
	}
	var inputs []MigrationPointInput
	for _, entry := range mappingNodeValue(index.Syntax.Root, "fragments").Content {
		file := mappingNodeValue(entry, "path").Value
		if problem := v2FragmentPathProblem(file); problem != "" {
			t.Fatal(problem)
		}
		source, err := root.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, MigrationPointInput{File: file, Source: source})
	}
	bugs, err := ReadBugRegistry(ctx, filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	plan, conversionErr := PlanMigrationBodies(ctx, indexSource, inputs, bugs)
	if conversionErr != nil {
		problems, ok := conversionErr.(*MigrationConversionProblems)
		if !ok {
			t.Fatal(conversionErr)
		}
		if plan != nil || len(problems.Problems) == 0 {
			t.Fatal("unsafe partial plan")
		}
		for _, problem := range problems.Problems {
			t.Log(problem.Error())
		}
		t.Logf("Full body conversion correctly blocked for review: %d source diagnostics; no partial candidate returned.", len(problems.Problems))
	} else {
		t.Logf("Full body conversion candidate validated in memory: %d documents; no publication.", len(plan.Snapshot().Changes))
	}
	records, owners := 0, 0
	for _, input := range inputs {
		doc, err := ParseYAML(input.File, input.Source)
		if err != nil {
			t.Fatal(err)
		}
		for _, owner := range mappingNodeValue(doc.Root, "integrations").Content {
			original := mappingNodeValue(owner, "verification")
			if original == nil {
				continue
			}
			id := mappingNodeValue(owner, "id").Value
			b := &migrationBody{file: input.File, id: id, field: "verification-rehearsal", output: migrationRecord("id", id)}
			for _, state := range []string{"implemented", "partial", "remaining"} {
				replacePointField(b.output, state, migrationList())
			}
			if _, err := b.evidenceField("verification", original); err != nil {
				t.Fatal(err)
			}
			converted, err := decodeRecord[Integration](input.File, b.output, "verification-rehearsal")
			if err != nil {
				t.Fatal(err)
			}
			if len(converted.Verifications) != len(original.Content) {
				t.Fatal("verification lost", input.File, id)
			}
			for i, record := range original.Content {
				result := converted.Verifications[i]
				if result.Command == nil || *result.Command != mappingNodeValue(record, "command").Value || result.Result != mappingNodeValue(record, "result").Value || result.Date != nil {
					t.Fatal("historical verification changed", input.File, id, i)
				}
			}
			owners++
			records += len(converted.Verifications)
		}
		after, err := root.ReadFile(input.File)
		if err != nil || migrationSourceHash(after) != migrationSourceHash(input.Source) {
			t.Fatal("source changed during read-only rehearsal", input.File, err)
		}
	}
	after, err := root.ReadFile("index.yaml")
	if err != nil || migrationSourceHash(after) != migrationSourceHash(indexSource) {
		t.Fatal("index changed during read-only rehearsal", err)
	}
	t.Logf("Independently preserved all %d historical verification records at their %d original integration scopes; exact commands/results/order/duplicates, no dates or point evidence invented; original source/index bytes unchanged. No writes or migration acceptance.", records, owners)
}
