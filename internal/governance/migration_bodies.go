package governance

import (
	"context"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

const MigrationBodiesOnly Coverage = "migration-bodies-only"

type MigrationBodySnapshot struct {
	IndexSHA256 string
	Fragments   []MigrationFragmentEnvelope
	Changes     []WorkspaceChange
	Fields      []MigrationFieldAccount
}
type MigrationBodyPlan struct{ data MigrationBodySnapshot }

func (plan *MigrationBodyPlan) Coverage() Coverage {
	if plan == nil {
		return ""
	}
	return MigrationBodiesOnly
}
func (plan *MigrationBodyPlan) Snapshot() MigrationBodySnapshot { return cloneRecord(plan.data) }

type MigrationConversionProblems struct {
	Problems []Diagnostic
	accounts []MigrationFieldAccount
}

func (p *MigrationConversionProblems) Error() string {
	rows := []string{}
	for _, problem := range p.Problems {
		rows = append(rows, problem.Error())
	}
	return strings.Join(rows, "\n")
}

// PlanMigrationBodies explicitly maps all inventoried legacy integration fields,
// composes point/envelope plans, and validates the complete v2 candidate. Unknown
// or conflicting data returns diagnostics, never a partial successful plan.
// This pure one-time converter performs no publication or tracker lifecycle IO.
// Contract: governance/governance-schema-v2.md §§11.1–11.8,12.
func PlanMigrationBodies(ctx context.Context, indexSource []byte, inputs []MigrationPointInput, bugs *BugRegistry) (*MigrationBodyPlan, error) {
	envelopes, err := PlanMigrationEnvelopes(ctx, indexSource, inputs)
	if err != nil {
		return nil, err
	}
	ordered, err := migrationPointInputs(indexSource, inputs)
	if err != nil {
		return nil, err
	}
	result := MigrationBodySnapshot{IndexSHA256: envelopes.data.OriginalIndexSHA256, Fragments: cloneRecord(envelopes.data.Fragments), Fields: []MigrationFieldAccount{}}
	converted := []MigrationPointInput{}
	problems := &MigrationConversionProblems{}
	for i, input := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		doc, err := ParseYAML(input.File, input.Source)
		if err != nil {
			return nil, err
		}
		body := migrationMap()
		list := migrationList()
		replacePointField(body, "integrations", list)
		fileProblems := len(problems.Problems)
		for j, source := range mappingNodeValue(doc.Root, "integrations").Content {
			pointOwner := envelopes.points.data.Fragments[i].Integrations[j]
			b := &migrationBody{file: input.File, id: pointOwner.ID, field: fmt.Sprintf("integrations[%d]", j+1), output: migrationMap(), bugs: bugs}
			ownerProblems := len(problems.Problems)
			if mappingNodeValue(source, "status") == nil {
				problems.Problems = append(problems.Problems, Diagnostic{File: input.File, Line: source.Line, Field: b.field + ".status", Message: "legacy status is required; reconcile the source before removing manual status"})
			}
			for k := 0; k < len(source.Content); k += 2 {
				key, node := source.Content[k].Value, source.Content[k+1]
				if source.Content[k].ShortTag() != "!!str" {
					problems.Problems = append(problems.Problems, Diagnostic{File: input.File, Line: source.Content[k].Line, Field: b.field, Message: "legacy integration mapping keys must be text; source review required"})
					continue
				}
				b.current = key
				disposition := "converted"
				err := b.convertField(key, node, pointOwner)
				if err != nil {
					problems.Problems = append(problems.Problems, migrationConversionError(input.File, err))
					continue
				}
				if key == "status" {
					disposition = "derived-status"
				} else if node.ShortTag() == "!!null" {
					disposition = "omitted-unknown"
				}
				b.account(key, source.Content[k], disposition, migrationFieldDestinations(key)...)
			}
			for _, state := range []struct {
				name   string
				points []WorkPoint
			}{{"implemented", pointOwner.Implemented}, {"partial", pointOwner.Partial}, {"remaining", pointOwner.Remaining}} {
				if mappingNodeValue(b.output, state.name) == nil {
					replacePointField(b.output, state.name, migrationPointList(state.points))
				}
			}
			if len(problems.Problems) == ownerProblems {
				if _, err := decodeRecord[Integration](input.File, b.output, b.field); err != nil {
					problems.Problems = append(problems.Problems, migrationConversionError(input.File, err))
				}
			}
			result.Fields = append(result.Fields, b.accounts...)
			list.Content = append(list.Content, b.output)
		}
		if len(problems.Problems) != fileProblems {
			continue
		}
		source, err := encodeYAMLDocument(body)
		if err != nil {
			return nil, err
		}
		source, err = envelopes.RenderFragment(ctx, input.File, source)
		if err != nil {
			problems.Problems = append(problems.Problems, migrationConversionError(input.File, err))
			continue
		}
		converted = append(converted, MigrationPointInput{File: input.File, Source: source})
	}
	if len(problems.Problems) > 0 {
		problems.accounts = cloneRecord(result.Fields)
		return nil, problems
	}
	result.Changes, err = envelopes.Assemble(ctx, converted)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &MigrationBodyPlan{data: result}, nil
}
func (b *migrationBody) convertField(key string, node *yaml.Node, owner MigrationIntegrationPoints) error {
	rule, direct := migrationBodyFields[key]
	_, custom := migrationCustomFields[key]
	if !direct && !custom {
		return nodeError(b.file, node, b.field+"."+key, "unknown integration field; explicit migration mapping and review required")
	}
	if node.ShortTag() == "!!null" {
		if (direct && rule.mode == "date") || key == "audited" || key == "integrated" || key == "explicit_document_revision" || key == "bug_reference" {
			return nil
		}
	}
	switch key {
	case "implemented":
		return b.put(key, migrationPointList(owner.Implemented))
	case "partial":
		return b.put(key, migrationPointList(owner.Partial))
	case "remaining":
		return b.put(key, migrationPointList(owner.Remaining))
	case "status":
		value, err := b.text(node)
		if err != nil {
			return err
		}
		derived := statusFromLists(Integration{Implemented: owner.Implemented, Partial: owner.Partial, Remaining: owner.Remaining})
		if value != string(derived) {
			return nodeError(b.file, node, b.field+".status", "explicit status disagrees with canonical point lists; reconcile source before conversion")
		}
		return nil
	}
	if direct {
		switch rule.mode {
		case "scalar":
			return b.scalar(rule.destination, node)
		case "texts":
			return b.textList(rule.destination, node)
		case "one":
			return b.textOne(rule.destination, node)
		case "date":
			return b.date(rule.destination, node)
		case "records":
			if err := b.list(node); err != nil {
				return err
			}
			return b.append(rule.destination, node.Content...)
		case "object":
			if node.Kind != yaml.MappingNode || node.ShortTag() != "!!map" {
				return nodeError(b.file, node, b.field+"."+key, "expected a closed object")
			}
			return b.put(rule.destination, node)
		}
	}
	if handled, err := b.evidenceField(key, node); handled {
		return err
	}
	if handled, err := b.recordField(key, node); handled {
		return err
	}
	if handled, err := b.provenanceField(key, node); handled {
		return err
	}
	return nodeError(b.file, node, b.field+"."+key, "migration field has no explicit converter")
}
