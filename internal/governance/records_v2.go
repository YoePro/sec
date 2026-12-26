package governance

// These are closed read models, not mutation commands. Optional pointers and
// nil/empty slices retain absence versus explicit values without manufacturing
// dates, authors, verification or actual implementation versions.
// Contract: governance/governance-schema-v2.md §§4.1–4.4.

type Priority string

const (
	PriorityCritical Priority = "critical"
	PriorityHigh     Priority = "high"
	PriorityNormal   Priority = "normal"
	PriorityLow      Priority = "low"
)

type Verification struct {
	Command *string `yaml:"command"`
	Result  string  `yaml:"result" gov:"required"`
	Date    *Date   `yaml:"date"`
}

type Note struct {
	Kind string `yaml:"kind" gov:"required,enum=general|status|verification"`
	Text string `yaml:"text" gov:"required"`
}

type Comment struct {
	Date   Date   `yaml:"date" gov:"required"`
	Author string `yaml:"author" gov:"required"`
	Text   string `yaml:"text" gov:"required"`
}

type WorkPoint struct {
	ID                 PointID        `yaml:"id" gov:"required"`
	Description        string         `yaml:"description" gov:"required"`
	LegacyID           *string        `yaml:"legacy_id" gov:"nonempty"`
	TargetVersion      *Version       `yaml:"target_version"`
	ImplementedIn      *Version       `yaml:"implemented_in"`
	Created            *Date          `yaml:"created"`
	Completed          *Date          `yaml:"completed"`
	Priority           *Priority      `yaml:"priority" gov:"enum=critical|high|normal|low"`
	DependsOn          []PointID      `yaml:"depends_on"`
	BlockedByDecisions []DecisionID   `yaml:"blocked_by_decisions"`
	Rules              []string       `yaml:"rules"`
	Code               []string       `yaml:"code"`
	Tests              []string       `yaml:"tests"`
	Bugs               []BugID        `yaml:"bugs"`
	Expectation        *string        `yaml:"expectation"`
	Notes              []Note         `yaml:"notes"`
	Comments           []Comment      `yaml:"comments"`
	Verifications      []Verification `yaml:"verifications"`
}

// EffectivePriority supplies the specified read default without persisting it
// or treating priority as inherited. Scheduling is a separate query operation.
// Contract: governance/governance-schema-v2.md §§4.2,6.1.
func (point WorkPoint) EffectivePriority() Priority {
	if point.Priority == nil {
		return PriorityNormal
	}
	return *point.Priority
}

type Integration struct {
	ID                    string              `yaml:"id" gov:"required"`
	Area                  *string             `yaml:"area"`
	Name                  *string             `yaml:"name"`
	Feature               *string             `yaml:"feature"`
	Summary               *string             `yaml:"summary"`
	TargetVersion         *Version            `yaml:"target_version"`
	Rules                 []string            `yaml:"rules"`
	Code                  []string            `yaml:"code"`
	Tests                 []string            `yaml:"tests"`
	Bugs                  []BugID             `yaml:"bugs"`
	Verifications         []Verification      `yaml:"verifications"`
	Notes                 []Note              `yaml:"notes"`
	Comments              []Comment           `yaml:"comments"`
	Documents             *Documents          `yaml:"documents"`
	Audit                 *Audit              `yaml:"audit"`
	Lifecycle             *Lifecycle          `yaml:"lifecycle"`
	Repository            *Repository         `yaml:"repository"`
	Toolchain             *Toolchain          `yaml:"toolchain"`
	Specification         *Specification      `yaml:"specification"`
	Relationships         *Relationships      `yaml:"relationships"`
	DesignDecisions       *DesignDecisions    `yaml:"design_decisions"`
	Corrections           *Corrections        `yaml:"corrections"`
	Evidence              *Evidence           `yaml:"evidence"`
	ImplementationSurface []SurfaceSection    `yaml:"implementation_surface"`
	Reconciliations       []Reconciliation    `yaml:"reconciliations"`
	Traceability          *Traceability       `yaml:"traceability"`
	ImplementationPlan    *ImplementationPlan `yaml:"implementation_plan"`
	Implemented           []WorkPoint         `yaml:"implemented" gov:"required"`
	Partial               []WorkPoint         `yaml:"partial" gov:"required"`
	Remaining             []WorkPoint         `yaml:"remaining" gov:"required"`
}

// EffectiveArea reads the specified fragment default without inserting an
// authored integration field or changing the preserved declaration.
// Contract: governance/governance-schema-v2.md §4.1.
func (integration Integration) EffectiveArea(fragmentArea string) string {
	if integration.Area == nil {
		return fragmentArea
	}
	return *integration.Area
}
