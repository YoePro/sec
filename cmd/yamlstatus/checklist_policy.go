package main

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// integrationMetadataContainers are evidence, specifications and relationships,
// never additional point-status ledgers. Unknown list/map fields fail check and
// edits until their metadata meaning is explicitly added here and documented.
// Policy: governance/README.md — Checklist accounting (owner decision 2026-12-06).
var integrationMetadataContainers = map[string]bool{
	"rules": true, "code": true, "tests": true, "required_tests": true, "verification": true,
	"audit_targets": true, "bug_reference": true, "canonical_destination": true, "canonical_rulebook": true,
	"confirmed_existing_foundations": true, "correction": true, "corrections_applied": true,
	"cross_references": true, "decision_dependencies": true, "decisions": true, "dependencies": true, "depends_on": true,
	"evidence": true, "existing_foundations": true, "governance_inputs": true, "governance_reconciliation": true,
	"governance_sync_completed": true, "identified_bugs": true, "excluded": true,
	"later_rule_reconciliation": true, "normative": true, "normative_delta": true, "notes": true,
	"not_planned_for_sec_0_1": true, "post_implementation_acceptance": true, "predecessors": true,
	"reconciliation": true, "related_documents": true, "related_integrations": true, "removed_from_normative_book": true,
	"replaces": true, "required_fixtures": true, "required_policy": true, "required_test_families": true,
	"verification_notes": true, "obligations": true, "implementation_evidence": true, "correction_dependency": true,
	"plans": true, "traceability": true, "document_baseline": true, "integrated_surface": true, "baseline": true, "toolchain": true,
}

// nonCanonicalPointField recognizes obsolete or alternative work-state keys,
// including empty/scalar spellings which would otherwise escape list checks.
func nonCanonicalPointField(key string) bool {
	switch key {
	case "unimplemented", "incorrect_or_partial", "known_holes", "deferred", "limitations",
		"todo", "todos", "pending", "planned", "done", "completed", "in_progress", "in-progress", "not_implemented":
		return true
	}
	return strings.HasSuffix(key, "_remaining") || strings.HasSuffix(key, "_unimplemented")
}

// checkPointAccounting prevents invisible parallel ledgers and the same point
// appearing in multiple states. It applies only to actual integration fields:
// nested requirement IDs, test fixtures and historical metadata are not points.
func checkPointAccounting(file, id string, integration *yaml.Node) []Problem {
	var problems []Problem
	report := func(node *yaml.Node, message string) {
		problems = append(problems, Problem{File: file, Line: node.Line, Integration: id, Message: message})
	}
	seen := map[string]string{}
	for i := 0; i+1 < len(integration.Content); i += 2 {
		keyNode, value := integration.Content[i], integration.Content[i+1]
		key := keyNode.Value
		if nonCanonicalPointField(key) {
			report(keyNode, fmt.Sprintf("non-canonical point field %q; work items must use implemented, remaining or partial", key))
			continue
		}
		if !checklistFields[key] {
			if (value.Kind == yaml.SequenceNode || value.Kind == yaml.MappingNode) && !integrationMetadataContainers[key] {
				report(keyNode, fmt.Sprintf("unrecognized metadata container %q; work items must use implemented, remaining or partial; metadata needs an explicit schema meaning", key))
			}
			problems = append(problems, checkNestedPointFields(file, id, key, value)...)
			continue
		}
		if value.Kind != yaml.SequenceNode {
			continue
		}
		for _, item := range value.Content {
			identity := ""
			if item.Kind == yaml.ScalarNode && item.ShortTag() == "!!str" {
				identity = "text:" + item.Value
			}
			if item.Kind == yaml.MappingNode {
				if node := mappingValue(item, "id"); nonEmptyScalar(node) {
					identity = "id:" + node.Value
				}
			}
			if identity == "" {
				continue
			}
			if previous, found := seen[identity]; found {
				report(item, fmt.Sprintf("point %q is recorded more than once (%s and %s); each point must have exactly one state", strings.TrimPrefix(strings.TrimPrefix(identity, "text:"), "id:"), previous, key))
			} else {
				seen[identity] = key
			}
		}
	}
	return problems
}

// checkNestedPointFields keeps metadata from hiding a second work ledger below
// the integration boundary. Requirement IDs and acceptance/evidence stay metadata.
func checkNestedPointFields(file, id, path string, node *yaml.Node) []Problem {
	var problems []Problem
	switch node.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]
			nestedPath := path + "." + key.Value
			if checklistFields[key.Value] || nonCanonicalPointField(key.Value) {
				problems = append(problems, Problem{File: file, Line: key.Line, Integration: id, Message: fmt.Sprintf("nested point field %q is parallel bookkeeping; record work items in the integration's implemented, remaining or partial lists", nestedPath)})
			} else {
				problems = append(problems, checkNestedPointFields(file, id, nestedPath, value)...)
			}
		}
	case yaml.SequenceNode:
		for _, item := range node.Content {
			problems = append(problems, checkNestedPointFields(file, id, path, item)...)
		}
	}
	return problems
}
