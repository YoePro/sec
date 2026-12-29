package governance

import "gopkg.in/yaml.v3"

// recordField converts only specified legacy nested shapes into named closed
// records. Metadata requirements/decisions/relationships never become work points
// or hard dependency edges. Distinct records retain source order and duplicates.
// Contract: governance/governance-schema-v2.md §§11.2–11.4.
func (b *migrationBody) recordField(key string, node *yaml.Node) (bool, error) {
	switch key {
	case "rules":
		if err := b.list(node); err != nil {
			return true, err
		}
		if len(node.Content) == 0 {
			return true, b.append("rules")
		}
		for _, item := range node.Content {
			if item.Kind == yaml.ScalarNode {
				if err := b.textOne("rules", item); err != nil {
					return true, err
				}
			} else {
				if _, err := b.record(item, []string{"id", "paragraphs", "requirement"}, []string{"id", "paragraphs", "requirement"}); err != nil {
					return true, err
				}
				if err := b.append("specification.rule_requirements", item); err != nil {
					return true, err
				}
			}
		}
		return true, nil
	case "required_tests":
		if err := b.list(node); err != nil {
			return true, err
		}
		for _, item := range node.Content {
			record := migrationNodeCopy(item)
			if item.Kind == yaml.ScalarNode {
				if _, err := b.text(item); err != nil {
					return true, err
				}
				record = migrationMap()
				replacePointField(record, "description", migrationNodeCopy(item))
			} else {
				if _, err := b.record(item, []string{"id", "description", "expectation"}, []string{"id"}); err != nil {
					return true, err
				}
			}
			if err := b.append("specification.required_tests", record); err != nil {
				return true, err
			}
		}
		return true, b.append("specification.required_tests")
	case "not_planned_for_sec_0_1", "obligations", "decision_dependencies", "dependencies":
		if err := b.list(node); err != nil {
			return true, err
		}
		destination := migrationFieldDestinations(key)[0]
		for _, item := range node.Content {
			record := migrationNodeCopy(item)
			switch key {
			case "not_planned_for_sec_0_1":
				if _, err := b.record(item, []string{"id", "description"}, []string{"id", "description"}); err != nil {
					return true, err
				}
				setPointText(record, "release_series", "0.1", true)
			case "obligations":
				fields, err := b.record(item, []string{"id", "requirement", "rules", "acceptance", "evidence", "split"}, []string{"id", "requirement", "rules", "acceptance"})
				if err != nil {
					return true, err
				}
				removePointField(record, "acceptance")
				replacePointField(record, "acceptance_criteria", migrationNodeCopy(fields["acceptance"]))
			case "decision_dependencies":
				fields, err := b.record(item, []string{"id", "subject", "status"}, []string{"id"})
				if err != nil {
					return true, err
				}
				if status := fields["status"]; status != nil {
					removePointField(record, "status")
					replacePointField(record, "recorded_status", migrationNodeCopy(status))
				}
			case "dependencies":
				fields, err := b.record(item, []string{"id", "relationship"}, []string{"id"})
				if err != nil {
					return true, err
				}
				setPointText(record, "kind", "dependency", false)
				if description := fields["relationship"]; description != nil {
					removePointField(record, "relationship")
					replacePointField(record, "description", migrationNodeCopy(description))
				}
			}
			if err := b.append(destination, record); err != nil {
				return true, err
			}
		}
		return true, b.append(destination)
	case "related_integrations":
		items, err := b.texts(node)
		if err != nil {
			return true, err
		}
		for _, item := range items {
			record := migrationRecord("kind", "related")
			replacePointField(record, "id", migrationNodeCopy(item))
			if err := b.append("relationships.integrations", record); err != nil {
				return true, err
			}
		}
		return true, b.append("relationships.integrations")
	case "replaces":
		if node.Kind == yaml.ScalarNode {
			return true, b.textOne("documents.replaces", node)
		}
		return true, b.textList("documents.replaces", node)
	case "traceability":
		if node.Kind != yaml.MappingNode || node.ShortTag() != "!!map" {
			return true, nodeError(b.file, node, b.field, "traceability must be a mapping")
		}
		if len(node.Content) == 0 {
			return true, b.append("traceability.groups")
		}
		for i := 0; i < len(node.Content); i += 2 {
			topic, err := b.text(node.Content[i])
			if err != nil {
				return true, err
			}
			value := node.Content[i+1]
			switch topic {
			case "policy_source":
				if err := b.scalar("traceability.policy_source", value); err != nil {
					return true, err
				}
			case "touched_functions_should_reference":
				if err := b.textList("traceability.required_rules", value); err != nil {
					return true, err
				}
			case "functions":
				if err := b.textList("traceability.functions", value); err != nil {
					return true, err
				}
			default:
				record := migrationRecord("topic", topic)
				rules := migrationList()
				if value.Kind == yaml.ScalarNode {
					if _, err := b.text(value); err != nil {
						return true, err
					}
					rules.Content = append(rules.Content, migrationNodeCopy(value))
				} else {
					if _, err := b.texts(value); err != nil {
						return true, err
					}
					rules = migrationNodeCopy(value)
				}
				replacePointField(record, "rules", rules)
				if err := b.append("traceability.groups", record); err != nil {
					return true, err
				}
			}
		}
		return true, nil
	}
	return false, nil
}
