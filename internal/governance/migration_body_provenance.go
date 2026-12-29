package governance

import (
	"gopkg.in/yaml.v3"
	"strings"
)

// provenanceField retains descriptive history and explicitly verified bug IDs;
// it never creates tracker records, hard blockers, dates or current revisions.
// Contract: governance/governance-schema-v2.md §§11.2,11.6–11.8.
func (b *migrationBody) provenanceField(key string, node *yaml.Node) (bool, error) {
	switch key {
	case "bug_reference":
		items, err := b.texts(node)
		if err != nil {
			return true, err
		}
		if len(items) == 0 {
			return true, nodeError(b.file, node, b.field, "empty bug-reference union needs explicit source disposition")
		}
		for _, item := range items {
			if bugPattern.MatchString(item.Value) {
				if b.bugs == nil || b.bugs.state != BugAuthorityAvailable {
					return true, nodeError(b.file, item, b.field, "bug authority unavailable or invalid; cannot verify a legacy BUG reference")
				}
				if !b.bugs.ids[BugID(item.Value)] {
					return true, nodeError(b.file, item, b.field, "legacy BUG reference is absent from the independent tracker")
				}
				if err := b.append("bugs", item); err != nil {
					return true, err
				}
			} else if strings.HasSuffix(item.Value, ".md") {
				if err := b.append("corrections.references", item); err != nil {
					return true, err
				}
			} else {
				return true, nodeError(b.file, item, b.field, "unclassified bug/correction reference requires source review")
			}
		}
		return true, nil
	case "audited", "integrated":
		destination := map[string]string{"audited": "audit.date", "integrated": "lifecycle.integrated"}[key]
		if node.ShortTag() == "!!bool" {
			destination = map[string]string{"audited": "audit.performed", "integrated": "lifecycle.integration_confirmed"}[key]
			return true, b.put(destination, node)
		}
		return true, b.date(destination, node)
	case "explicit_document_revision":
		if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!bool" {
			return true, nodeError(b.file, node, b.field, "explicit revision fact must be boolean or omitted unknown")
		}
		return true, b.put("documents.primary.revision_declared", node)
	case "baseline":
		if node.Kind == yaml.ScalarNode {
			return true, b.scalar("repository.baseline.reference", node)
		}
		if _, err := b.record(node, []string{"repository_head", "state", "tree", "worktree"}, nil); err != nil {
			return true, err
		}
		if len(node.Content) == 0 {
			return true, nodeError(b.file, node, b.field, "empty baseline object requires review")
		}
		for i := 0; i < len(node.Content); i += 2 {
			if err := b.scalar("repository.baseline."+node.Content[i].Value, node.Content[i+1]); err != nil {
				return true, err
			}
		}
		return true, nil
	case "lit_toolchain", "mlir_toolchain":
		name := map[string]string{"lit_toolchain": "lit", "mlir_toolchain": "mlir"}[key]
		return true, b.tool(name, "description", node)
	case "toolchain":
		if _, err := b.record(node, []string{"go", "sec_mlir_opt", "llvm_lit", "llvm_lit_path", "sec_mlir_bin"}, nil); err != nil {
			return true, err
		}
		if len(node.Content) == 0 {
			return true, b.append("toolchain.tools")
		}
		for i := 0; i < len(node.Content); i += 2 {
			name, value := node.Content[i].Value, node.Content[i+1]
			switch name {
			case "sec_mlir_bin":
				if _, err := b.text(value); err != nil {
					return true, err
				}
				record := migrationRecord("name", name)
				replacePointField(record, "path", migrationNodeCopy(value))
				if err := b.append("toolchain.directories", record); err != nil {
					return true, err
				}
			case "llvm_lit_path":
				if err := b.tool("llvm_lit", "path", value); err != nil {
					return true, err
				}
			default:
				if err := b.tool(name, "description", value); err != nil {
					return true, err
				}
			}
		}
		return true, nil
	}
	return false, nil
}
func (b *migrationBody) tool(name, field string, value *yaml.Node) error {
	if _, err := b.text(value); err != nil {
		return err
	}
	parent, key, err := b.parent("toolchain.tools")
	if err != nil {
		return err
	}
	list := mappingNodeValue(parent, key)
	if list == nil {
		list = migrationList()
		replacePointField(parent, key, list)
	}
	for _, record := range list.Content {
		if mappingNodeValue(record, "name").Value == name {
			if old := mappingNodeValue(record, field); old != nil && old.Value != value.Value {
				return nodeError(b.file, value, b.field, "conflicting named tool facts require review")
			}
			replacePointField(record, field, migrationNodeCopy(value))
			return nil
		}
	}
	record := migrationRecord("name", name)
	replacePointField(record, field, migrationNodeCopy(value))
	list.Content = append(list.Content, record)
	return nil
}
