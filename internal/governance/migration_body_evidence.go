package governance

import "gopkg.in/yaml.v3"

// evidenceField preserves every historical record at integration scope. No
// command is executed and no point proof, author or historical date is created.
// Contract: governance/governance-schema-v2.md §§5.6,11.3,11.5,12.
func (b *migrationBody) evidenceField(key string, node *yaml.Node) (bool, error) {
	switch key {
	case "verification":
		if err := b.list(node); err != nil {
			return true, err
		}
		for _, record := range node.Content {
			fields, err := b.record(record, []string{"command", "result"}, []string{"command", "result"})
			if err != nil {
				return true, err
			}
			for _, name := range []string{"command", "result"} {
				if _, err := readText(b.file, fields[name], b.field+".verification."+name, false); err != nil {
					return true, err
				}
			}
			if err := b.append("verifications", record); err != nil {
				return true, err
			}
		}
		return true, b.append("verifications")
	case "evidence":
		if node.Kind == yaml.SequenceNode {
			return true, b.textList("evidence.references", node)
		}
		fields, err := b.record(node, []string{"code", "tests"}, nil)
		if err != nil {
			return true, err
		}
		if len(fields) == 0 {
			return true, nodeError(b.file, node, b.field, "empty evidence object requires review")
		}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i].Value
			if err := b.textList("evidence."+key, node.Content[i+1]); err != nil {
				return true, err
			}
		}
		return true, nil
	case "existing_foundations", "confirmed_existing_foundations":
		if err := b.list(node); err != nil {
			return true, err
		}
		for _, item := range node.Content {
			record := migrationMap()
			if item.Kind == yaml.ScalarNode {
				if _, err := b.text(item); err != nil {
					return true, err
				}
				replacePointField(record, "description", migrationNodeCopy(item))
			} else {
				if key == "confirmed_existing_foundations" {
					return true, nodeError(b.file, item, b.field, "confirmed foundations require original text items")
				}
				if _, err := b.record(item, []string{"id", "description"}, []string{"id", "description"}); err != nil {
					return true, err
				}
				record = migrationNodeCopy(item)
			}
			if key == "confirmed_existing_foundations" {
				replacePointField(record, "confirmed", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"})
			}
			if err := b.append("evidence.foundations", record); err != nil {
				return true, err
			}
		}
		return true, b.append("evidence.foundations")
	case "implementation_evidence", "integrated_surface":
		if node.Kind != yaml.MappingNode || node.ShortTag() != "!!map" {
			return true, nodeError(b.file, node, b.field, "named evidence must be a mapping")
		}
		if len(node.Content) == 0 {
			return true, nodeError(b.file, node, b.field, "empty named evidence requires review")
		}
		for i := 0; i < len(node.Content); i += 2 {
			name, err := b.text(node.Content[i])
			if err != nil {
				return true, err
			}
			if key == "implementation_evidence" {
				if _, err := b.texts(node.Content[i+1]); err != nil {
					return true, err
				}
				record := migrationRecord("name", name)
				replacePointField(record, "descriptions", migrationNodeCopy(node.Content[i+1]))
				if err := b.append("evidence.sections", record); err != nil {
					return true, err
				}
			} else {
				if _, err := b.text(node.Content[i+1]); err != nil {
					return true, err
				}
				record := migrationRecord("area", name)
				replacePointField(record, "description", migrationNodeCopy(node.Content[i+1]))
				if err := b.append("implementation_surface", record); err != nil {
					return true, err
				}
			}
		}
		return true, nil
	case "notes", "verification_notes", "status_note":
		var items []*yaml.Node
		if key == "status_note" {
			if _, err := b.text(node); err != nil {
				return true, err
			}
			items = []*yaml.Node{node}
		} else {
			var err error
			items, err = b.texts(node)
			if err != nil {
				return true, err
			}
		}
		kind := map[string]string{"notes": "general", "verification_notes": "verification", "status_note": "status"}[key]
		for _, item := range items {
			record := migrationRecord("kind", kind)
			replacePointField(record, "text", migrationNodeCopy(item))
			if err := b.append("notes", record); err != nil {
				return true, err
			}
		}
		return true, b.append("notes")
	case "governance_reconciliation", "governance_sync_completed", "later_rule_reconciliation", "reconciliation":
		items, err := b.texts(node)
		if err != nil {
			return true, err
		}
		kind := map[string]string{"governance_reconciliation": "governance", "governance_sync_completed": "governance_sync", "later_rule_reconciliation": "rulebook", "reconciliation": "general"}[key]
		for _, item := range items {
			record := migrationRecord("kind", kind)
			replacePointField(record, "description", migrationNodeCopy(item))
			if err := b.append("reconciliations", record); err != nil {
				return true, err
			}
		}
		return true, b.append("reconciliations")
	}
	return false, nil
}
