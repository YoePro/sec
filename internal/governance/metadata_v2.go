package governance

// Named metadata types are the exact closed destinations of the v1 migration
// map. They preserve meaning at integration scope; they do not create points,
// bug records, active blockers or evidence at a different scope.
// Contract: governance/governance-schema-v2.md §§5.1–5.6,11.2–11.7.

type Documents struct {
	Primary      *PrimaryDocument `yaml:"primary"`
	Related      []string         `yaml:"related"`
	Canonical    []string         `yaml:"canonical"`
	Destinations []string         `yaml:"destinations"`
	Replaces     []string         `yaml:"replaces"`
	Inputs       []string         `yaml:"inputs"`
}
type PrimaryDocument struct {
	Path              *string           `yaml:"path"`
	Revision          *string           `yaml:"revision"`
	Created           *Date             `yaml:"created"`
	LastUpdated       *Date             `yaml:"last_updated"`
	LastUpdatedSource *string           `yaml:"last_updated_source"`
	RevisionNote      *string           `yaml:"revision_note"`
	RevisionDeclared  *bool             `yaml:"revision_declared"`
	Generation        *string           `yaml:"generation"`
	NormativeStatus   *string           `yaml:"normative_status"`
	LaterSync         *LaterSync        `yaml:"later_sync"`
	Baseline          *DocumentBaseline `yaml:"baseline"`
}
type LaterSync struct {
	Date   *Date   `yaml:"date"`
	Commit *string `yaml:"commit"`
}
type DocumentBaseline struct {
	ReviewDate *Date   `yaml:"review_date"`
	Note       *string `yaml:"note"`
}
type Audit struct {
	Date      *Date          `yaml:"date"`
	Reviewed  *Date          `yaml:"reviewed"`
	State     *string        `yaml:"state"`
	Report    *string        `yaml:"report"`
	Targets   []AuditTarget  `yaml:"targets"`
	Performed *bool          `yaml:"performed"`
	Findings  []AuditFinding `yaml:"findings"`
}
type AuditTarget struct {
	Source    string   `yaml:"source" gov:"required"`
	Functions []string `yaml:"functions" gov:"required"`
}
type AuditFinding struct {
	ID          string   `yaml:"id" gov:"required"`
	Severity    string   `yaml:"severity" gov:"required"`
	Description string   `yaml:"description" gov:"required"`
	Owner       *string  `yaml:"owner"`
	Evidence    []string `yaml:"evidence"`
}
type Lifecycle struct {
	Created              *Date `yaml:"created"`
	Prepared             *Date `yaml:"prepared"`
	Integrated           *Date `yaml:"integrated"`
	IntegrationConfirmed *bool `yaml:"integration_confirmed"`
	Revised              *Date `yaml:"revised"`
	Synchronized         *Date `yaml:"synchronized"`
	Updated              *Date `yaml:"updated"`
}
type Repository struct {
	Baseline             *RepositoryBaseline `yaml:"baseline"`
	Head                 *string             `yaml:"head"`
	SemanticSourceParent *string             `yaml:"semantic_source_parent"`
}
type RepositoryBaseline struct {
	Reference      *string `yaml:"reference"`
	State          *string `yaml:"state"`
	Tree           *string `yaml:"tree"`
	Worktree       *string `yaml:"worktree"`
	RepositoryHead *string `yaml:"repository_head"`
}
type Toolchain struct {
	Tools       []ToolRecord      `yaml:"tools"`
	Directories []DirectoryRecord `yaml:"directories"`
}
type ToolRecord struct {
	Name        string  `yaml:"name" gov:"required"`
	Description *string `yaml:"description"`
	Path        *string `yaml:"path"`
}
type DirectoryRecord struct {
	Name string `yaml:"name" gov:"required"`
	Path string `yaml:"path" gov:"required"`
}
type Specification struct {
	RuleRequirements             []RuleRequirement  `yaml:"rule_requirements"`
	RequiredTests                []RequiredTest     `yaml:"required_tests"`
	RequiredFixtures             []string           `yaml:"required_fixtures"`
	RequiredTestFamilies         []string           `yaml:"required_test_families"`
	Normative                    []string           `yaml:"normative"`
	NormativeChanges             []string           `yaml:"normative_changes"`
	RequiredPolicy               []string           `yaml:"required_policy"`
	Obligations                  []Obligation       `yaml:"obligations"`
	Excluded                     []string           `yaml:"excluded"`
	VersionExclusions            []VersionExclusion `yaml:"version_exclusions"`
	RemovedContent               []string           `yaml:"removed_content"`
	PostImplementationAcceptance []string           `yaml:"post_implementation_acceptance"`
}
type RuleRequirement struct {
	ID          string   `yaml:"id" gov:"required"`
	Paragraphs  []string `yaml:"paragraphs" gov:"required"`
	Requirement string   `yaml:"requirement" gov:"required"`
}
type RequiredTest struct {
	Description *string `yaml:"description"`
	ID          *string `yaml:"id"`
	Expectation *string `yaml:"expectation"`
}
type Obligation struct {
	ID                 string   `yaml:"id" gov:"required"`
	Requirement        string   `yaml:"requirement" gov:"required"`
	Rules              []string `yaml:"rules" gov:"required"`
	AcceptanceCriteria []string `yaml:"acceptance_criteria" gov:"required"`
	Evidence           []string `yaml:"evidence"`
	Split              *string  `yaml:"split"`
}
type VersionExclusion struct {
	ID            string `yaml:"id" gov:"required"`
	ReleaseSeries string `yaml:"release_series" gov:"required"`
	Description   string `yaml:"description" gov:"required"`
}
type Relationships struct {
	Integrations []IntegrationRelationship `yaml:"integrations"`
	References   []string                  `yaml:"references"`
	Predecessors []string                  `yaml:"predecessors"`
	Dependencies []string                  `yaml:"dependencies"`
}
type IntegrationRelationship struct {
	ID          string  `yaml:"id" gov:"required"`
	Kind        string  `yaml:"kind" gov:"required,enum=related|dependency"`
	Description *string `yaml:"description"`
}
type DesignDecisions struct {
	References []DecisionReference `yaml:"references"`
	Notes      []string            `yaml:"notes"`
}
type DecisionReference struct {
	ID             string  `yaml:"id" gov:"required"`
	Subject        *string `yaml:"subject"`
	RecordedStatus *string `yaml:"recorded_status"`
}
type Corrections struct {
	IntroducedBy *string               `yaml:"introduced_by"`
	Applied      []string              `yaml:"applied"`
	Dependency   *CorrectionDependency `yaml:"dependency"`
	Instructions []string              `yaml:"instructions"`
	References   []string              `yaml:"references"`
}
type CorrectionDependency struct {
	Required bool   `yaml:"required" gov:"required"`
	Reason   string `yaml:"reason" gov:"required"`
}
type Evidence struct {
	References  []string          `yaml:"references"`
	Code        []string          `yaml:"code"`
	Tests       []string          `yaml:"tests"`
	Sections    []EvidenceSection `yaml:"sections"`
	Foundations []Foundation      `yaml:"foundations"`
}
type EvidenceSection struct {
	Name         string   `yaml:"name" gov:"required"`
	Descriptions []string `yaml:"descriptions" gov:"required"`
}
type Foundation struct {
	ID          *string `yaml:"id"`
	Description string  `yaml:"description" gov:"required"`
	Confirmed   *bool   `yaml:"confirmed"`
}
type SurfaceSection struct {
	Area        string `yaml:"area" gov:"required"`
	Description string `yaml:"description" gov:"required"`
}
type Reconciliation struct {
	Kind        string `yaml:"kind" gov:"required,enum=governance|governance_sync|rulebook|general"`
	Description string `yaml:"description" gov:"required"`
}
type Traceability struct {
	Groups        []TraceabilityGroup `yaml:"groups"`
	PolicySource  *string             `yaml:"policy_source"`
	RequiredRules []string            `yaml:"required_rules"`
	Functions     []string            `yaml:"functions"`
}
type TraceabilityGroup struct {
	Topic string   `yaml:"topic" gov:"required"`
	Rules []string `yaml:"rules" gov:"required"`
}
type ImplementationPlan struct {
	Package *string `yaml:"package"`
	Phase   *string `yaml:"phase"`
}
