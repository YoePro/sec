package governance

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"time"
)

// SelectionRandom supplies a uniform index in [0,n). A seeded implementation
// makes tests repeatable; production uses math/rand/v2, not a persisted seed.
type SelectionRandom interface{ IntN(int) int }
type SelectionRequest struct {
	Filter              VersionFilter
	Scope               StatisticsScope
	File, IntegrationID string
	Sequential          bool
	Clock               func() time.Time
	Random              SelectionRandom
}
type SelectedWork struct {
	ReadyPoint
	Description string `json:"description"`
}
type WorkSelection struct {
	SchemaVersion int               `json:"schema_version"`
	Coverage      string            `json:"coverage"`
	ObservedAt    string            `json:"observed_at"`
	Mode          string            `json:"mode"`
	Scope         StatisticsScope   `json:"scope"`
	FilterMode    VersionFilterMode `json:"filter_mode"`
	FilterVersion string            `json:"filter_version,omitempty"`
	File          string            `json:"file,omitempty"`
	IntegrationID string            `json:"integration_id,omitempty"`
	Eligible      int               `json:"eligible"`
	Empty         bool              `json:"empty"`
	Point         *SelectedWork     `json:"point"`
}

// selectWork consumes the existing complete readiness calculation. All source
// validation precedes file/integration filters; no blocked fallback is possible.
// Sequential order uses unbounded numeric comparisons and SemVer precedence;
// equal-precedence version text breaks ties after priority/prefix/point number.
// Contract: governance/governance-schema-v2.md §§6.3–6.4,8–9.
func (s *operationalSnapshot) selectWork(ctx context.Context, request SelectionRequest) (WorkSelection, error) {
	if request.File != "" {
		if problem := v2FragmentPathProblem(request.File); problem != "" {
			return WorkSelection{}, fmt.Errorf("selection file: %s", problem)
		}
	}
	knownFile, knownID := request.File == "", request.IntegrationID == ""
	for _, fragment := range s.query.data.Fragments {
		if fragment.Registration.Path == request.File {
			knownFile = true
		}
		for _, integration := range fragment.Unfiltered.Integrations {
			if integration.ID == request.IntegrationID {
				knownID = true
			}
		}
	}
	if !knownFile {
		return WorkSelection{}, fmt.Errorf("unknown registered fragment %q", request.File)
	}
	if !knownID {
		return WorkSelection{}, fmt.Errorf("unknown integration %q", request.IntegrationID)
	}
	now := time.Now().UTC()
	if request.Clock != nil {
		now = request.Clock()
	}
	readiness, err := ComputeReadiness(ctx, s.query, s.registers, s.claims, now, request.Scope)
	if err != nil {
		return WorkSelection{}, err
	}
	report := WorkSelection{SchemaVersion: 1, Coverage: "workspace-ready-work-selection", ObservedAt: readiness.ObservedAt, Mode: "random", Scope: readiness.Scope, FilterMode: readiness.FilterMode, FilterVersion: readiness.FilterVersion, File: request.File, IntegrationID: request.IntegrationID, Empty: true}
	if request.Sequential {
		report.Mode = "sequential"
	}
	pool := []ReadyPoint{}
	for _, point := range readiness.Points {
		if point.Ready && (request.File == "" || point.File == request.File) && (request.IntegrationID == "" || point.Integration == request.IntegrationID) {
			pool = append(pool, point)
		}
	}
	report.Eligible = len(pool)
	if len(pool) == 0 {
		return report, nil
	}
	sort.Slice(pool, func(i, j int) bool { return readyWorkLess(pool[i], pool[j]) })
	index := 0
	if !request.Sequential {
		if request.Random == nil {
			index = rand.IntN(len(pool))
		} else {
			index = request.Random.IntN(len(pool))
		}
		if index < 0 || index >= len(pool) {
			return WorkSelection{}, fmt.Errorf("random source returned index %d outside [0,%d)", index, len(pool))
		}
	}
	if err := ctx.Err(); err != nil {
		return WorkSelection{}, err
	}
	row := pool[index]
	point := readinessPoints(s.query)[row.ID].point
	report.Point = &SelectedWork{ReadyPoint: row, Description: point.Description}
	report.Empty = false
	return report, nil
}
func readyWorkLess(a, b ReadyPoint) bool {
	left, _ := ParseVersion(a.EffectiveTarget)
	right, _ := ParseVersion(b.EffectiveTarget)
	if order := compareKnownVersionPrecedence(left, right); order != 0 {
		return order < 0
	}
	priority := map[Priority]int{PriorityCritical: 0, PriorityHigh: 1, PriorityNormal: 2, PriorityLow: 3}
	if priority[a.Priority] != priority[b.Priority] {
		return priority[a.Priority] < priority[b.Priority]
	}
	ap, an, _ := strings.Cut(a.ID, "-")
	bp, bn, _ := strings.Cut(b.ID, "-")
	if ap != bp {
		return ap < bp
	}
	if order := compareDecimalNumbers(strings.TrimLeft(an, "0"), strings.TrimLeft(bn, "0")); order != 0 {
		return order < 0
	}
	if a.EffectiveTarget != b.EffectiveTarget {
		return a.EffectiveTarget < b.EffectiveTarget
	}
	return a.ID < b.ID
}

// SelectWorkspaceWork is read-only and obtains workspace, decisions and claims
// under one compatible reader lease. Empty is an explicit successful result,
// never permission to select blocked, completed, filtered or reserved work.
// Contract: governance/governance-schema-v2.md §§6.3–6.4,8–10.
func SelectWorkspaceWork(ctx context.Context, dir string, request SelectionRequest) (WorkSelection, error) {
	return operationalRead(ctx, dir, request.Filter, func(s *operationalSnapshot) (WorkSelection, error) { return s.selectWork(ctx, request) })
}
