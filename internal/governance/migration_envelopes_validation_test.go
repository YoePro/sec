package governance

import (
	"context"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestMigrationEnvelopesRejectPartialMixedOrAlteredCandidates(t *testing.T) {
	index, inputs := migrationEnvelopeFixture()
	plan, err := PlanMigrationEnvelopes(context.Background(), index, inputs)
	if err != nil {
		t.Fatal(err)
	}
	original := migrationEnvelopeFragments(t, plan)
	for _, sources := range [][]MigrationPointInput{nil, original[:1], append(append([]MigrationPointInput{}, original...), original[0]), append(append([]MigrationPointInput{}, original...), MigrationPointInput{File: "compiler.yaml", Source: original[0].Source})} {
		if changes, err := plan.Assemble(context.Background(), sources); err == nil || changes != nil {
			t.Fatal("incomplete/extra candidate accepted", changes, err)
		}
	}
	for name, change := range map[string]func(*yaml.Node){
		"missing explicit schema": func(root *yaml.Node) { removePointField(root, "schema_version") },
		"mixed schema":            func(root *yaml.Node) { replacePointField(root, "schema_version", migrationInteger("1")) },
		"changed area":            func(root *yaml.Node) { setPointText(root, "area", "other", false) },
		"changed purpose":         func(root *yaml.Node) { setPointText(root, "purpose", "different", false) },
		"authored target":         func(root *yaml.Node) { setPointText(root, "target_version", "0.1.1", true) },
		"integration order": func(root *yaml.Node) {
			setPointText(mappingNodeValue(root, "integrations").Content[0], "id", "other.owner", false)
		},
		"lost point": func(root *yaml.Node) {
			mappingNodeValue(mappingNodeValue(root, "integrations").Content[0], "remaining").Content = nil
		},
		"moved state": func(root *yaml.Node) {
			owner := mappingNodeValue(root, "integrations").Content[0]
			from := mappingNodeValue(owner, "remaining")
			to := mappingNodeValue(owner, "partial")
			to.Content = append(to.Content, from.Content...)
			from.Content = nil
		},
		"changed description": func(root *yaml.Node) {
			point := mappingNodeValue(mappingNodeValue(root, "integrations").Content[0], "remaining").Content[0]
			setPointText(point, "description", "Changed text", false)
		},
		"lost legacy identity": func(root *yaml.Node) {
			point := mappingNodeValue(mappingNodeValue(root, "integrations").Content[0], "partial").Content[0]
			removePointField(point, "legacy_id")
		},
		"invented history": func(root *yaml.Node) {
			point := mappingNodeValue(mappingNodeValue(root, "integrations").Content[0], "remaining").Content[0]
			setPointText(point, "completed", "2000-01-01", true)
		},
		"invented priority": func(root *yaml.Node) {
			point := mappingNodeValue(mappingNodeValue(root, "integrations").Content[0], "remaining").Content[0]
			setPointText(point, "priority", "normal", false)
		},
		"v1 status field": func(root *yaml.Node) {
			setPointText(mappingNodeValue(root, "integrations").Content[0], "status", "implemented", false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			doc, err := ParseYAML("core.yaml", original[0].Source)
			if err != nil {
				t.Fatal(err)
			}
			change(doc.Root)
			altered, err := encodeYAMLDocument(doc.Root)
			if err != nil {
				t.Fatal(err)
			}
			sources := append([]MigrationPointInput{}, original...)
			sources[0].Source = altered
			if changes, err := plan.Assemble(context.Background(), sources); err == nil || changes != nil {
				t.Fatal("altered candidate accepted", changes, err)
			}
		})
	}
	for _, body := range [][]byte{
		[]byte("[]\n"), []byte("integrations: []\nextra: true\n"),
		[]byte("integrations: [{id: wrong.owner, implemented: [], partial: [], remaining: []}]\n"),
		inputs[1].Source,
	} {
		if result, err := plan.RenderFragment(context.Background(), "core.yaml", body); err == nil || result != nil {
			t.Fatal("unconverted body accepted", result, err)
		}
	}
	if result, err := plan.RenderFragment(context.Background(), "unregistered.yaml", []byte("integrations: []")); err == nil || result != nil {
		t.Fatal(result, err)
	}
}
