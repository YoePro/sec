package governance

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
)

// RenderFragment attaches the converted envelope to an explicitly converted
// integrations body (a single closed mapping with an integrations list). The
// existing complete v2 reader checks all metadata; exact original integration
// order and converted point lists are independently required. A raw v1 body
// cannot silently acquire a v2 header and pass as converted source.
// Contract: governance/governance-schema-v2.md §§3.3,4,11.1–11.2,12.
func (plan *MigrationEnvelopePlan) RenderFragment(ctx context.Context, file string, body []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	i, err := plan.fragmentIndex(file)
	if err != nil {
		return nil, err
	}
	input, err := ParseYAML(file, body)
	if err != nil {
		return nil, err
	}
	fields, err := closedObject(file, input.Root, "body", []string{"integrations"}, []string{"integrations"})
	if err != nil {
		return nil, err
	}
	header, err := ParseYAML(file, plan.headers[i])
	if err != nil {
		return nil, err
	}
	replacePointField(header.Root, "integrations", fields["integrations"])
	source, err := encodeYAMLDocument(header.Root)
	if err != nil {
		return nil, err
	}
	if err := plan.validateFragment(ctx, i, source); err != nil {
		return nil, err
	}
	return bytes.Clone(source), nil
}
func (plan *MigrationEnvelopePlan) fragmentIndex(file string) (int, error) {
	for i, fragment := range plan.data.Fragments {
		if fragment.File == file {
			return i, nil
		}
	}
	return 0, &Diagnostic{File: file, Field: "registration", Message: "fragment is not in this migration envelope plan"}
}

// validateFragment composes closed local validation with exact envelope and
// original point membership checks. Metadata correctness under the explicit
// v1/v2 field map remains the full converter's separate obligation.
// Contract: governance/governance-schema-v2.md §§3–4,11.1,12.
func (plan *MigrationEnvelopePlan) validateFragment(ctx context.Context, i int, source []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	file := plan.data.Fragments[i].File
	doc, err := LoadDocument(file, source, FragmentDocument, 0)
	if err != nil {
		return err
	}
	if doc.Version != SchemaV2 {
		return nodeError(file, doc.Syntax.Root, "schema_version", "every converted fragment must explicitly declare schema 2")
	}
	fragment, err := ParseV2Fragment(file, source, &Index{data: plan.data.Index})
	if err != nil {
		return err
	}
	model := fragment.Snapshot()
	if !reflect.DeepEqual(model.Header, plan.data.Fragments[i].Header) {
		return nodeError(file, doc.Syntax.Root, "header", "migration changed area, purpose, version or integration count")
	}
	expected := plan.points.data.Fragments[i].Integrations
	if len(model.Integrations) != len(expected) {
		return nodeError(file, doc.Syntax.Root, "integrations", "migration changed integration count")
	}
	for j, owner := range model.Integrations {
		before := expected[j]
		if owner.ID != before.ID || !reflect.DeepEqual(owner.Implemented, before.Implemented) || !reflect.DeepEqual(owner.Partial, before.Partial) || !reflect.DeepEqual(owner.Remaining, before.Remaining) {
			return &Diagnostic{File: file, Field: fmt.Sprintf("integrations[%d]", j+1), Message: "migration changed integration order or canonical point identity, state, task text or historical omissions"}
		}
	}
	return ctx.Err()
}

// Assemble requires all converted fragments and the converted index to form
// one complete v2 candidate. Shared global integrity validates identity, origins,
// counters and hard dependencies before returning detached candidate documents.
// It does not publish or certify the separate 95-field semantic conversion.
// Contract: governance/governance-schema-v2.md §§9–12.
func (plan *MigrationEnvelopePlan) Assemble(ctx context.Context, fragments []MigrationPointInput) ([]WorkspaceChange, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ordered, err := migrationPointInputs(plan.originalIndex, fragments)
	if err != nil {
		return nil, err
	}
	discovery := WorkspaceDiscoverySnapshot{Index: cloneRecord(plan.data.Index), IndexSource: bytes.Clone(plan.data.IndexSource), Fragments: []RegisteredSource{}}
	changes := []WorkspaceChange{{Path: "index.yaml", Data: bytes.Clone(plan.data.IndexSource)}}
	for i, input := range ordered {
		if err := plan.validateFragment(ctx, i, input.Source); err != nil {
			return nil, err
		}
		discovery.Fragments = append(discovery.Fragments, RegisteredSource{Registration: plan.data.Index.Fragments[i], Version: SchemaV2, Source: bytes.Clone(input.Source)})
		changes = append(changes, WorkspaceChange{Path: input.File, Data: bytes.Clone(input.Source)})
	}
	if _, err := ValidateWorkspaceIntegrity(ctx, &WorkspaceDiscovery{data: discovery}); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return changes, nil
}
