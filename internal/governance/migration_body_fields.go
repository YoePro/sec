package governance

import "strings"

type migrationFieldRule struct{ destination, mode string }

// The field table is the explicit 95-field authority, not an extension bag.
// Every destination is checked by the existing closed Integration model.
// Contract: governance/governance-schema-v2.md §§11.2–11.7.
var migrationBodyFields = map[string]migrationFieldRule{
	"id": {"id", "scalar"}, "area": {"area", "scalar"}, "name": {"name", "scalar"}, "feature": {"feature", "scalar"}, "summary": {"summary", "scalar"},
	"code": {"code", "texts"}, "tests": {"tests", "texts"}, "audit_report": {"audit.report", "scalar"}, "audit_targets": {"audit.targets", "records"},
	"canonical_arena_rule": {"documents.canonical", "one"}, "canonical_rulebook": {"documents.canonical", "texts"}, "canonical_destination": {"documents.destinations", "texts"},
	"corrections_applied": {"corrections.applied", "texts"}, "governance_inputs": {"documents.inputs", "texts"}, "introduced_by": {"corrections.introduced_by", "scalar"},
	"primary_document": {"documents.primary.path", "scalar"}, "primary_rule": {"documents.primary.path", "scalar"}, "rulebook": {"documents.primary.path", "scalar"},
	"related_document": {"documents.related", "one"}, "related_documents": {"documents.related", "texts"}, "semantic_source_parent": {"repository.semantic_source_parent", "scalar"},
	"correction": {"corrections.instructions", "texts"}, "excluded": {"specification.excluded", "texts"}, "normative": {"specification.normative", "texts"},
	"normative_delta": {"specification.normative_changes", "texts"}, "post_implementation_acceptance": {"specification.post_implementation_acceptance", "texts"},
	"removed_from_normative_book": {"specification.removed_content", "texts"}, "required_fixtures": {"specification.required_fixtures", "texts"},
	"required_policy": {"specification.required_policy", "texts"}, "required_test_families": {"specification.required_test_families", "texts"},
	"cross_references": {"relationships.references", "texts"}, "decisions": {"design_decisions.notes", "texts"}, "depends_on": {"relationships.dependencies", "texts"},
	"identified_bugs": {"audit.findings", "records"}, "predecessors": {"relationships.predecessors", "texts"},
	"audited_state": {"audit.state", "scalar"}, "correction_dependency": {"corrections.dependency", "object"},
	"created": {"lifecycle.created", "date"}, "prepared": {"lifecycle.prepared", "date"}, "revised": {"lifecycle.revised", "date"}, "synchronized": {"lifecycle.synchronized", "date"}, "updated": {"lifecycle.updated", "date"},
	"document_baseline": {"documents.primary.baseline", "object"}, "document_created": {"documents.primary.created", "date"}, "primary_document_created": {"documents.primary.created", "date"},
	"document_last_updated": {"documents.primary.last_updated", "date"}, "primary_document_last_updated": {"documents.primary.last_updated", "date"},
	"document_last_updated_metadata": {"documents.primary.last_updated_source", "scalar"}, "document_later_sync": {"documents.primary.later_sync.date", "date"}, "document_later_sync_date": {"documents.primary.later_sync.date", "date"},
	"document_later_sync_commit": {"documents.primary.later_sync.commit", "scalar"}, "document_revision": {"documents.primary.revision", "scalar"}, "primary_document_revision": {"documents.primary.revision", "scalar"},
	"document_revision_note": {"documents.primary.revision_note", "scalar"}, "rulebook_generation": {"documents.primary.generation", "scalar"}, "rulebook_status": {"documents.primary.normative_status", "scalar"},
	"reviewed": {"audit.reviewed", "date"}, "repository_baseline": {"repository.baseline.reference", "scalar"}, "repository_head": {"repository.head", "scalar"},
	"implementation_phase": {"implementation_plan.phase", "scalar"}, "package": {"implementation_plan.package", "scalar"},
}
var migrationCustomFields = map[string]string{
	"implemented": "implemented", "partial": "partial", "remaining": "remaining", "status": "derived",
	"bug_reference": "bugs|corrections.references", "rules": "rules|specification.rule_requirements", "traceability": "traceability",
	"confirmed_existing_foundations": "evidence.foundations", "existing_foundations": "evidence.foundations", "not_planned_for_sec_0_1": "specification.version_exclusions",
	"obligations": "specification.obligations", "required_tests": "specification.required_tests", "decision_dependencies": "design_decisions.references",
	"dependencies": "relationships.integrations", "related_integrations": "relationships.integrations", "replaces": "documents.replaces",
	"evidence": "evidence", "implementation_evidence": "evidence.sections", "integrated_surface": "implementation_surface",
	"governance_reconciliation": "reconciliations", "governance_sync_completed": "reconciliations", "later_rule_reconciliation": "reconciliations", "reconciliation": "reconciliations",
	"notes": "notes", "status_note": "notes", "verification_notes": "notes", "verification": "verifications",
	"audited": "audit.date|audit.performed", "integrated": "lifecycle.integrated|lifecycle.integration_confirmed", "explicit_document_revision": "documents.primary.revision_declared",
	"baseline": "repository.baseline", "toolchain": "toolchain", "lit_toolchain": "toolchain.tools", "mlir_toolchain": "toolchain.tools",
}

func migrationFieldDestinations(key string) []string {
	if rule, ok := migrationBodyFields[key]; ok {
		return []string{rule.destination}
	}
	return strings.Split(migrationCustomFields[key], "|")
}
