package governance

import (
	"os"
	"reflect"
	"strconv"
	"testing"
)

// This opt-in rehearsal covers only the registry/fragment envelope phase.
// Real integration metadata remains unconverted, and no document is published.
func TestMigrationEnvelopesCurrentWorkspace(t *testing.T) {
	dir := os.Getenv("SEC_GOVERNANCE_REHEARSAL")
	if dir == "" {
		t.Skip("set SEC_GOVERNANCE_REHEARSAL for explicit read-only envelope planning")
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
		t.Fatal("envelope rehearsal requires the unmigrated registry")
	}
	registrations := mappingNodeValue(index.Syntax.Root, "fragments")
	var inputs []MigrationPointInput
	for _, entry := range registrations.Content {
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
	plan, err := PlanMigrationEnvelopes(ctx, indexSource, inputs)
	if err != nil {
		t.Fatal(err)
	}
	again, err := PlanMigrationEnvelopes(ctx, indexSource, inputs)
	if err != nil {
		t.Fatal(err)
	}
	data := plan.Snapshot()
	if !reflect.DeepEqual(data, again.Snapshot()) {
		t.Fatal("non-deterministic envelope plan")
	}
	if _, err := ParseV2Index("index.yaml", data.IndexSource); err != nil {
		t.Fatal(err)
	}
	total := 0
	for i, input := range inputs {
		source, err := ParseYAML(input.File, input.Source)
		if err != nil {
			t.Fatal(err)
		}
		if data.Fragments[i].Header.Area != mappingNodeValue(source.Root, "area").Value || data.Fragments[i].Header.Purpose != mappingNodeValue(source.Root, "purpose").Value {
			t.Fatal("changed fragment metadata", input.File)
		}
		if data.Fragments[i].Header.SchemaVersion != SchemaV2 || data.Fragments[i].Header.SchemaInherited || data.Fragments[i].Header.EffectiveTargetVersion.String() != "0.1.1" {
			t.Fatal("inconsistent header version/target")
		}
		registration := data.Index.Fragments[i]
		original := registrations.Content[i]
		if registration.Owns != mappingNodeValue(original, "owns").Value || registration.Path != input.File || registration.PointPrefix != initialMigrationPrefixes[input.File] {
			t.Fatal("changed registration", input.File)
		}
		scope := mappingNodeValue(original, "implementation_scope")
		if (scope != nil) != registration.ScopeExplicit {
			t.Fatal("lost explicit scope")
		}
		if scope != nil && ImplementationScope(scope.Value) != registration.ImplementationScope {
			t.Fatal("changed scope")
		}
		count := 0
		for _, owner := range mappingNodeValue(source.Root, "integrations").Content {
			for _, state := range []string{"implemented", "partial", "remaining"} {
				if list := mappingNodeValue(owner, state); list != nil {
					count += len(list.Content)
				}
			}
		}
		if registration.NextPointID.String() != strconv.Itoa(count+1) {
			t.Fatal("counter mismatch", input.File)
		}
		total += count
		after, err := root.ReadFile(input.File)
		if err != nil || migrationSourceHash(after) != migrationSourceHash(input.Source) {
			t.Fatal("source changed during rehearsal", input.File, err)
		}
	}
	after, err := root.ReadFile("index.yaml")
	if err != nil || migrationSourceHash(after) != migrationSourceHash(indexSource) {
		t.Fatal("index changed during rehearsal", err)
	}
	t.Logf("Envelope conversion only: %d registered origins; %d tentative allocated points; all counters matched original list counts plus one; ownership, explicit scopes, area/purpose preserved; index validated as v2 and all fragment envelopes explicitly v2 with target %s; deterministic rerun; original bytes unchanged. No real body conversion, assembly or publication.", len(inputs), total, data.Index.DefaultTargetVersion.String())
}
