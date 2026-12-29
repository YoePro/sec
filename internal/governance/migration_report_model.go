package governance

// Migration reports are detached diagnostic/reconciliation transport, not
// extensible canonical metadata or an alternate history/state store.
// Contract: governance/governance-schema-v2.md §12.
type MigrationReportRequest struct {
	PrivacyRoots        []MigrationReportPrivacyRoot
	RepositoryReference string
	IndexSource         []byte
	Fragments           []MigrationPointInput
	Bugs                *BugRegistry
	ApprovedCorrections []MigrationReportCorrection
}
type MigrationReportCorrection struct {
	Reference   string   `json:"reference"`
	Description string   `json:"description"`
	Files       []string `json:"files"`
}
type MigrationReportCounts struct {
	Integrations  int `json:"integrations"`
	Implemented   int `json:"implemented"`
	Partial       int `json:"partial"`
	Remaining     int `json:"remaining"`
	Points        int `json:"points"`
	Verifications int `json:"verifications"`
}
type MigrationReportComparison struct {
	Before MigrationReportCounts  `json:"before"`
	After  *MigrationReportCounts `json:"after"`
}
type MigrationReportValue struct {
	Kind   string                      `json:"kind"`
	Text   string                      `json:"text,omitempty"`
	Fields []MigrationReportValueField `json:"fields,omitempty"`
	Items  []MigrationReportValue      `json:"items,omitempty"`
}
type MigrationReportValueField struct {
	KeyKind string               `json:"key_kind"`
	Key     string               `json:"key"`
	Value   MigrationReportValue `json:"value"`
}
type MigrationReportRecord struct {
	Pointer string `json:"pointer"`
	Kind    string `json:"kind"`
	Line    int    `json:"line"`
}
type MigrationReportTarget struct {
	Path  string               `json:"path"`
	Value MigrationReportValue `json:"value"`
}
type MigrationReportField struct {
	Key         string                  `json:"key"`
	Pointer     string                  `json:"pointer"`
	Line        int                     `json:"line"`
	Disposition string                  `json:"disposition"`
	Mapping     string                  `json:"mapping"`
	Source      MigrationReportValue    `json:"source"`
	Records     []MigrationReportRecord `json:"records"`
	Targets     []MigrationReportTarget `json:"targets"`
}
type MigrationReportComment struct {
	File        string `json:"file"`
	Pointer     string `json:"pointer"`
	Line        int    `json:"line"`
	Position    string `json:"position"`
	Text        string `json:"text"`
	Disposition string `json:"disposition"`
}
type MigrationReportOwner struct {
	ID             string                    `json:"id"`
	Line           int                       `json:"line"`
	Counts         MigrationReportComparison `json:"counts"`
	OriginalStatus *string                   `json:"original_status"`
	DerivedStatus  *string                   `json:"derived_status"`
	Fields         []MigrationReportField    `json:"fields"`
}
type MigrationReportFile struct {
	InputSchemaInherited   bool                      `json:"input_schema_inherited"`
	File                   string                    `json:"file"`
	SHA256                 string                    `json:"sha256"`
	CandidateSHA256        *string                   `json:"candidate_sha256"`
	Scope                  string                    `json:"scope"`
	Owns                   string                    `json:"owns"`
	ScopeExplicit          bool                      `json:"scope_explicit"`
	Prefix                 string                    `json:"prefix"`
	FirstID                *string                   `json:"first_id"`
	LastID                 *string                   `json:"last_id"`
	NextPointID            string                    `json:"next_point_id"`
	InputSchemaVersion     int                       `json:"input_schema_version"`
	CandidateSchemaVersion *int                      `json:"candidate_schema_version"`
	Counts                 MigrationReportComparison `json:"counts"`
	Headers                []MigrationReportField    `json:"headers"`
	Integrations           []MigrationReportOwner    `json:"integrations"`
}
type MigrationReportListInsertion struct {
	File          string `json:"file"`
	Line          int    `json:"line"`
	Field         string `json:"field"`
	IntegrationID string `json:"integration_id"`
	State         string `json:"state"`
}
type MigrationReportPoint struct {
	File            string  `json:"file"`
	Line            int     `json:"line"`
	IntegrationID   string  `json:"integration_id"`
	State           string  `json:"state"`
	Position        int     `json:"position"`
	SourceTextField string  `json:"source_text_field"`
	CanonicalID     string  `json:"canonical_id"`
	LegacyID        *string `json:"legacy_id"`
}
type MigrationReportDiagnostic struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Field   string `json:"field"`
	Message string `json:"message"`
}
type MigrationReportCoverage struct {
	SourceTotalsAvailable    bool `json:"source_totals_available"`
	InputSetComplete         bool `json:"input_set_complete"`
	PhysicalInventoryChecked bool `json:"physical_inventory_checked"`
	SourceSyntaxChecked      bool `json:"source_syntax_checked"`
	PointIdentityMapped      bool `json:"point_identity_mapped"`
	CandidateSchemaValid     bool `json:"candidate_schema_valid"`
	CandidateIntegrityValid  bool `json:"candidate_integrity_valid"`
	FieldRecordAccounting    bool `json:"field_record_accounting"`
	InstalledCheck           bool `json:"installed_check"`
}
type MigrationReport struct {
	Redactions           []MigrationReportRedaction `json:"redactions"`
	CandidateIndexSHA256 *string                    `json:"candidate_index_sha256"`
	SchemaVersion        int                        `json:"schema_version"`
	Kind                 string                     `json:"kind"`
	Status               string                     `json:"status"`
	RepositoryReference  string                     `json:"repository_reference"`
	Policy               string                     `json:"policy"`
	TargetSchemaVersion  int                        `json:"target_schema_version"`
	TargetVersion        string                     `json:"target_version"`
	IndexSHA256          string                     `json:"index_sha256"`
	IndexSource          MigrationReportValue       `json:"index_source"`
	IndexFields          []MigrationReportField     `json:"index_fields"`
	BugAuthority         BugRegistrySnapshot        `json:"bug_authority"`
	Totals               struct {
		All      MigrationReportComparison `json:"all"`
		Compiler MigrationReportComparison `json:"compiler"`
		Library  MigrationReportComparison `json:"library"`
	} `json:"totals"`
	Files               []MigrationReportFile          `json:"files"`
	Points              []MigrationReportPoint         `json:"points"`
	InsertedLists       []MigrationReportListInsertion `json:"inserted_lists"`
	ApprovedCorrections []MigrationReportCorrection    `json:"approved_corrections"`
	Comments            []MigrationReportComment       `json:"comments"`
	Diagnostics         []MigrationReportDiagnostic    `json:"diagnostics"`
	Coverage            MigrationReportCoverage        `json:"coverage"`
}
