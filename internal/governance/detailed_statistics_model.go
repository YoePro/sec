package governance

// Detailed statistics are derived transport models, never persisted ledger
// fields. Strings expose opaque IDs/versions intentionally, avoiding accidental
// JSON {} values or numeric conversion of identity/version types.
// Contract: governance/governance-schema-v2.md §§6.1–6.2,9.

type StatisticsScope string

const (
	CompilerStatistics              StatisticsScope = "compiler"
	LibraryStatistics               StatisticsScope = "library"
	AllStatistics                   StatisticsScope = "all"
	WorkspaceDetailedStatisticsOnly Coverage        = "workspace-detailed-statistics-only"
)

type StatisticsMetric struct {
	Count      int     `json:"count"`
	Percentage float64 `json:"percentage"`
}

type ChecklistStatistics struct {
	Total       int              `json:"total"`
	Implemented StatisticsMetric `json:"implemented"`
	Partial     StatisticsMetric `json:"partial"`
	Remaining   StatisticsMetric `json:"remaining"`
}

type IntegrationStatusTotals struct {
	Records            int `json:"records"`
	Total              int `json:"total"`
	Implemented        int `json:"implemented"`
	Partial            int `json:"partial"`
	Planned            int `json:"planned"`
	OutOfScope         int `json:"out_of_scope"`
	Empty              int `json:"empty"`
	WithUnfinishedWork int `json:"with_unfinished_work"`
}

type StatisticsSummary struct {
	Files                  int                     `json:"files"`
	Points                 ChecklistStatistics     `json:"points"`
	UnfilteredPoints       ChecklistStatistics     `json:"unfiltered_points"`
	Integrations           IntegrationStatusTotals `json:"integrations"`
	UnfilteredIntegrations IntegrationStatusTotals `json:"unfiltered_integrations"`
}

type ActivePointStatistics struct {
	ID                     string       `json:"id"`
	State                  string       `json:"state"`
	Description            string       `json:"description"`
	EffectiveTargetVersion string       `json:"effective_target_version"`
	TargetSource           TargetSource `json:"target_source"`
	ImplementedIn          *string      `json:"implemented_in,omitempty"`
}

type IntegrationStatistics struct {
	ID                   string                  `json:"id"`
	Status               IntegrationStatus       `json:"status"`
	UnfilteredStatus     IntegrationStatus       `json:"unfiltered_status"`
	Empty                bool                    `json:"empty"`
	HasInScopePoints     bool                    `json:"has_in_scope_points"`
	HasUnfinishedWork    bool                    `json:"has_unfinished_work"`
	CountsInStatusTotals bool                    `json:"counts_in_status_totals"`
	Points               ChecklistStatistics     `json:"points"`
	UnfilteredPoints     ChecklistStatistics     `json:"unfiltered_points"`
	ActivePoints         []ActivePointStatistics `json:"active_points"`
}

type FileStatistics struct {
	File                string                  `json:"file"`
	ImplementationScope ImplementationScope     `json:"implementation_scope"`
	Summary             StatisticsSummary       `json:"summary"`
	Integrations        []IntegrationStatistics `json:"integrations"`
}

type StatisticsVersionFilter struct {
	Mode    VersionFilterMode `json:"mode"`
	Version *string           `json:"version,omitempty"`
}

type DetailedStatisticsReport struct {
	SchemaVersion                     int                     `json:"schema_version"`
	GovernanceSchemaVersion           SchemaVersion           `json:"governance_schema_version"`
	Kind                              string                  `json:"kind"`
	Coverage                          Coverage                `json:"coverage"`
	Scope                             StatisticsScope         `json:"scope"`
	Filter                            StatisticsVersionFilter `json:"filter"`
	LibraryExcludedFromCompilerTotals bool                    `json:"library_excluded_from_compiler_totals"`
	Totals                            struct {
		Selected StatisticsSummary `json:"selected"`
		Compiler StatisticsSummary `json:"compiler"`
		Library  StatisticsSummary `json:"library"`
	} `json:"totals"`
	Files []FileStatistics `json:"files"`
}

// DetailedStatistics owns one immutable report generated from a validated query.
// Snapshot, plain output and JSON all consume these same collected statistics.
// It certifies no external-register, readiness or historical-release facts.
type DetailedStatistics struct {
	source *WorkspaceVersionQuery
	data   DetailedStatisticsReport
}

func (report *DetailedStatistics) Coverage() Coverage {
	if report == nil || report.source == nil || report.source.integrity == nil || report.source.integrity.Coverage() != WorkspaceIntegrityOnly {
		return ""
	}
	return WorkspaceDetailedStatisticsOnly
}
func (report *DetailedStatistics) Snapshot() DetailedStatisticsReport {
	return cloneRecord(report.data)
}
