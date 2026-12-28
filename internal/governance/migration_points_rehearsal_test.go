package governance

import (
	"os"
	"reflect"
	"strconv"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestMigrationPointListsCurrentWorkspace is an opt-in, read-only point-phase
// rehearsal. It never asserts full conversion, metadata accounting or migration
// acceptance; those V2-09 requirements remain separate.
func TestMigrationPointListsCurrentWorkspace(t *testing.T) {
	dir := os.Getenv("SEC_GOVERNANCE_REHEARSAL")
	if dir == "" {
		t.Skip("set SEC_GOVERNANCE_REHEARSAL for explicit read-only point projection")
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
		t.Fatal("point-phase rehearsal expects the unmigrated v1 registry")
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
	first, err := PlanMigrationPointLists(ctx, indexSource, inputs)
	if err != nil {
		t.Fatal(err)
	}
	second, err := PlanMigrationPointLists(ctx, indexSource, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Snapshot(), second.Snapshot()) {
		t.Fatal("current-source projection is not deterministic")
	}
	data := first.Snapshot()
	total := 0
	structured := 0
	missing := 0
	for i, input := range inputs {
		after, err := root.ReadFile(input.File)
		if err != nil || migrationSourceHash(after) != migrationSourceHash(input.Source) {
			t.Fatal("registered source changed during read-only rehearsal", input.File, err)
		}
		source, err := ParseYAML(input.File, input.Source)
		if err != nil {
			t.Fatal(err)
		}
		integrations := mappingNodeValue(source.Root, "integrations")
		projection := data.Fragments[i]
		if len(integrations.Content) != len(projection.Integrations) {
			t.Fatal("integration count changed", input.File)
		}
		for j, owner := range integrations.Content {
			converted := projection.Integrations[j]
			if converted.ID != mappingNodeValue(owner, "id").Value {
				t.Fatal("integration order changed")
			}
			for _, state := range []struct {
				name   string
				points []WorkPoint
			}{{"implemented", converted.Implemented}, {"partial", converted.Partial}, {"remaining", converted.Remaining}} {
				original := mappingNodeValue(owner, state.name)
				if original == nil {
					missing++
					if state.points == nil || len(state.points) != 0 {
						t.Fatal("missing state not inserted")
					}
					continue
				}
				if len(original.Content) != len(state.points) {
					t.Fatal("state count changed", input.File, converted.ID, state.name)
				}
				for k, item := range original.Content {
					point := state.points[k]
					total++
					text := item.Value
					if item.Kind == yaml.MappingNode {
						structured++
						oldID := mappingNodeValue(item, "id").Value
						if point.LegacyID == nil || *point.LegacyID != oldID {
							t.Fatal("lost historical ID")
						}
						textNode := mappingNodeValue(item, "description")
						if textNode == nil {
							textNode = mappingNodeValue(item, "expectation")
						}
						text = textNode.Value
					} else if point.LegacyID != nil {
						t.Fatal("invented historical ID")
					}
					if point.Description != text {
						t.Fatal("changed task text", input.File, converted.ID, state.name, k)
					}
				}
			}
		}
		// Count independently by source state traversal for the final origin number.
		count := projection.Counts.Implemented + projection.Counts.Partial + projection.Counts.Remaining
		if projection.NextPointID.String() != strconv.Itoa(count+1) {
			t.Fatal("counter not above all converted points")
		}
	}
	currentIndex, err := root.ReadFile("index.yaml")
	if err != nil || migrationSourceHash(currentIndex) != migrationSourceHash(indexSource) {
		t.Fatal("index changed during read-only rehearsal", err)
	}
	if total != len(data.Identities) || missing != len(data.InsertedLists) {
		t.Fatal("source accounting incomplete")
	}
	t.Logf("Point-list projection only: %d registered fragments; %d points (%d structured legacy IDs); %d missing states inserted; counts implemented=%d partial=%d remaining=%d; deterministic rerun; all source/index bytes unchanged. Full metadata/index conversion and publication NOT performed.", len(inputs), total, structured, missing, data.Counts.Implemented, data.Counts.Partial, data.Counts.Remaining)
}
