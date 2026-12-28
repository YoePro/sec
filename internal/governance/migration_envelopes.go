package governance

import (
	"bytes"
	"context"
	"fmt"
	"reflect"

	"gopkg.in/yaml.v3"
)

const MigrationEnvelopesOnly Coverage = "migration-envelopes-only"

type MigrationFragmentEnvelope struct {
	File, SHA256 string
	Header       FragmentHeader
}
type MigrationEnvelopeSnapshot struct {
	OriginalIndexSHA256 string
	Index               IndexSnapshot
	IndexSource         []byte
	Fragments           []MigrationFragmentEnvelope
}

// MigrationEnvelopePlan owns the converted index and exact fragment header
// policy over one v1 source snapshot. It contains no converted integration
// metadata or publication authority. Full body conversion and semantic auditing
// remain separate V2-09 requirements.
// Contract: governance/governance-schema-v2.md §§3,11.1,12.
type MigrationEnvelopePlan struct {
	data          MigrationEnvelopeSnapshot
	points        *MigrationPointPlan
	originalIndex []byte
	headers       [][]byte
}

func (plan *MigrationEnvelopePlan) Coverage() Coverage {
	if plan == nil {
		return ""
	}
	return MigrationEnvelopesOnly
}
func (plan *MigrationEnvelopePlan) Snapshot() MigrationEnvelopeSnapshot {
	return cloneRecord(plan.data)
}

// PlanMigrationEnvelopes converts one complete registered source snapshot using
// the existing point plan. Only schema, approved target, locked prefixes and
// actual allocated counters change in the index. Fragment envelopes preserve
// exact area/purpose and mandate explicit schema 2 for every registration.
// It performs no IO, changes no source and exposes no partial write operation.
// Contract: governance/governance-schema-v2.md §§3,11.1,12–13.
func PlanMigrationEnvelopes(ctx context.Context, indexSource []byte, inputs []MigrationPointInput) (*MigrationEnvelopePlan, error) {
	points, err := PlanMigrationPointLists(ctx, indexSource, inputs)
	if err != nil {
		return nil, err
	}
	ordered, err := migrationPointInputs(indexSource, inputs)
	if err != nil {
		return nil, err
	}
	index, err := ParseYAML("index.yaml", indexSource)
	if err != nil {
		return nil, err
	}
	expected, err := migrationIndexModel(index.Root, points.data)
	if err != nil {
		return nil, err
	}
	replacePointField(index.Root, "schema_version", migrationInteger("2"))
	setPointText(index.Root, "default_target_version", InitialMigrationTargetVersion, true)
	registrations := mappingNodeValue(index.Root, "fragments")
	for i, fragment := range points.data.Fragments {
		setPointText(registrations.Content[i], "point_prefix", fragment.Prefix, false)
		replacePointField(registrations.Content[i], "next_point_id", migrationInteger(fragment.NextPointID.String()))
	}
	data, err := encodeYAMLDocument(index.Root)
	if err != nil {
		return nil, err
	}
	parsed, err := ParseV2Index("index.yaml", data)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(parsed.Snapshot(), expected) {
		return nil, fmt.Errorf("migration index changed unrelated ownership, scope or provenance")
	}
	plan := &MigrationEnvelopePlan{points: points, originalIndex: bytes.Clone(indexSource), headers: [][]byte{}, data: MigrationEnvelopeSnapshot{OriginalIndexSHA256: points.data.IndexSHA256, Index: expected, IndexSource: data, Fragments: []MigrationFragmentEnvelope{}}}
	for i, input := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		root, err := LoadDocument(input.File, input.Source, FragmentDocument, SchemaV1)
		if err != nil {
			return nil, err
		}
		fields, err := closedObject(input.File, root.Syntax.Root, "", []string{"schema_version", "area", "purpose", "integrations"}, []string{"area", "purpose", "integrations"})
		if err != nil {
			return nil, err
		}
		area, err := readText(input.File, fields["area"], "area", true)
		if err != nil {
			return nil, err
		}
		purpose, err := readText(input.File, fields["purpose"], "purpose", true)
		if err != nil {
			return nil, err
		}
		header := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		replacePointField(header, "schema_version", migrationInteger("2"))
		setPointText(header, "area", area, false)
		setPointText(header, "purpose", purpose, false)
		replacePointField(header, "integrations", &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"})
		source, err := encodeYAMLDocument(header)
		if err != nil {
			return nil, err
		}
		model, err := ParseV2FragmentHeader(input.File, source, parsed)
		if err != nil {
			return nil, err
		}
		model.IntegrationCount = len(points.data.Fragments[i].Integrations)
		plan.data.Fragments = append(plan.data.Fragments, MigrationFragmentEnvelope{File: input.File, SHA256: points.data.Fragments[i].SHA256, Header: *model})
		plan.headers = append(plan.headers, source)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return plan, nil
}
func migrationInteger(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: value}
}
