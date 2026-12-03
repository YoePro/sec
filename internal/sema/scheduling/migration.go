// Package scheduling models resolved scheduling constraints without selecting a
// scheduler or implementing a runtime. Rules: rules/concurrency/scheduling.md §§16–19,42–43,47–50.
package scheduling

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"sec/internal/lexer"
)

// State is migration permission at one semantic operation, not a proof that a
// backend preserves physical-thread identity or that the operation is legal.
// Rules: rules/concurrency/scheduling.md §§16–19,43.
type State string

const (
	Unknown            State = "unknown"
	Permitted          State = "permitted"
	Forbidden          State = "forbidden"
	NotSchedulingPoint State = "not-task-scheduling-point"
)

// Permission is the owning plan/runtime producer's explicit migration policy.
// Merely having a task, thread, worker affinity or scheduler supplies no policy.
// This model consumes such facts; it does not qualify or bind a target producer.
// Rules: rules/concurrency/scheduling.md §§16–18,47–50.
type Permission struct {
	State      State
	Provenance string
	Reason     string
}

// RestrictionKind names a live semantic requirement, not a type-name heuristic.
// Rules: rules/concurrency/scheduling.md §§19,43.
type RestrictionKind string

const (
	ThreadBoundReference      RestrictionKind = "thread-bound-reference"
	ThreadAttachment          RestrictionKind = "thread-attachment"
	ExecutionAffineCapability RestrictionKind = "execution-affine-capability"
)

// Restriction retains the owning analysis's canonical reference/capability
// identity and witness. It introduces no new lifetime/resource identity and
// does not itself solve liveness or establish non-migrating execution.
// Rules: rules/concurrency/scheduling.md §§18–19,43,48–50.
type Restriction struct {
	Kind       RestrictionKind
	Identity   string
	Source     lexer.Token
	Reason     string
	Provenance string
}

// Requirements is the owning liveness analysis's inventory of active
// restrictions. An absent/incomplete inventory is not proof of no restrictions.
// Complete requires explicit producer provenance, including for a proven-empty set.
// Rules: rules/concurrency/scheduling.md §§18–19,43,48–50.
type Requirements struct {
	Complete     bool
	Provenance   string
	Restrictions []Restriction
}

// Resolution is an immutable composition of semantic scheduling-point status,
// supplied runtime permission and active restrictions. Forbidden requires the
// scheduler to preserve identity, or the owner to reject the operation; it does
// not prove either has happened. Unknown cannot be treated as non-migration.
// Migration never changes TaskID/TaskContext, transfers ownership anew, grants
// synchronization, or duplicates execution-affine values (§§16,42–43).
// Rules: rules/concurrency/scheduling.md §§16–19,42–43,48–50.
type Resolution struct {
	state                  State
	permission             Permission
	restrictions           []Restriction
	requirementsComplete   bool
	requirementsProvenance string
}

// Unresolved records operation semantics before policy/liveness producers run.
// A physical Thread.Yield hint is not a logical task scheduling point and does
// not authorize hidden migration, even if a runtime supports migration elsewhere.
// Rules: rules/concurrency/scheduling.md §§14–18,48.
func Unresolved(taskSchedulingPoint bool) Resolution {
	state := Unknown
	if !taskSchedulingPoint {
		state = NotSchedulingPoint
	}
	return Resolution{state: state, permission: Permission{State: Unknown}}
}

// Resolve combines independent policy and live requirements monotonically:
// restrictions can remove permission, never grant it. It validates every input
// before returning a result, preserves provenance, and never derives permission
// from native preemption, worker/thread affinity, missing facts or host behavior.
// The result is a model, not positive target/runtime or TLS-liveness evidence.
// Rules: rules/concurrency/scheduling.md §§16–19,42–43,47–50.
func Resolve(taskSchedulingPoint bool, permission Permission, requirements Requirements) (Resolution, error) {
	switch permission.State {
	case Unknown:
	case Permitted:
		if strings.TrimSpace(permission.Provenance) == "" {
			return Resolution{}, fmt.Errorf("migration permission requires producer provenance")
		}
	case Forbidden:
		if strings.TrimSpace(permission.Provenance) == "" || strings.TrimSpace(permission.Reason) == "" {
			return Resolution{}, fmt.Errorf("migration prohibition requires producer provenance and reason")
		}
	default:
		return Resolution{}, fmt.Errorf("invalid migration permission %q", permission.State)
	}
	if requirements.Complete && strings.TrimSpace(requirements.Provenance) == "" {
		return Resolution{}, fmt.Errorf("complete migration requirement inventory needs producer provenance")
	}
	for _, restriction := range requirements.Restrictions {
		switch restriction.Kind {
		case ThreadBoundReference, ThreadAttachment, ExecutionAffineCapability:
		default:
			return Resolution{}, fmt.Errorf("invalid migration restriction %q", restriction.Kind)
		}
		if strings.TrimSpace(restriction.Identity) == "" || strings.TrimSpace(restriction.Provenance) == "" || strings.TrimSpace(restriction.Reason) == "" {
			return Resolution{}, fmt.Errorf("migration restriction requires canonical identity, provenance and reason")
		}
	}
	result := Unresolved(taskSchedulingPoint)
	result.permission = permission
	result.restrictions = slices.Clone(requirements.Restrictions)
	result.requirementsComplete = requirements.Complete
	result.requirementsProvenance = requirements.Provenance
	slices.SortFunc(result.restrictions, compareRestrictions)
	result.restrictions = slices.Compact(result.restrictions)
	if len(result.restrictions) == 0 {
		result.restrictions = nil
	}
	if !taskSchedulingPoint {
		return result, nil
	}
	if permission.State == Forbidden || len(result.restrictions) != 0 {
		result.state = Forbidden
	} else if permission.State == Permitted && requirements.Complete {
		result.state = Permitted
	}
	return result, nil
}

// State exposes the safe unknown zero value independently of supplied policy.
// Forbidden is a requirement, not proof of preserved physical-thread identity.
// Rules: rules/concurrency/scheduling.md §§18–19,43.
func (r Resolution) State() State {
	if r.state == "" {
		return Unknown
	}
	return r.state
}

// Permission returns detached producer policy, which active restrictions can
// narrow but cannot overwrite; missing producer facts remain unknown.
// Rules: rules/concurrency/scheduling.md §§16,43,47–50.
func (r Resolution) Permission() Permission {
	p := r.permission
	if p.State == "" {
		p.State = Unknown
	}
	return p
}

// Requirements exposes completeness separately from an empty restriction list.
// Only the owning analysis can establish that every active requirement is known.
// Rules: rules/concurrency/scheduling.md §§18–19,43,48–50.
func (r Resolution) Requirements() Requirements {
	return Requirements{Complete: r.requirementsComplete, Provenance: r.requirementsProvenance, Restrictions: r.Restrictions()}
}

// Restrictions returns detached ordered causal witnesses for later diagnostics
// and lowering; mutating a query result cannot change validated restrictions.
// Rules: rules/concurrency/scheduling.md §§18–19,43,50,57.
func (r Resolution) Restrictions() []Restriction { return slices.Clone(r.restrictions) }

// MarshalJSON exposes model facts without a trusted inverse decode path.
// Rules: rules/concurrency/scheduling.md §§48–50,55–57.
func (r Resolution) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		State        State        `json:"state"`
		Permission   Permission   `json:"permission"`
		Requirements Requirements `json:"requirements"`
	}{r.State(), r.Permission(), r.Requirements()})
}

// UnmarshalJSON cannot install inspectable policy text as resolved evidence.
// The owning plan and liveness producers must validate inputs through Resolve.
// Rules: rules/concurrency/scheduling.md §§47–50; rules/compiler/semantic_ir.md — resolved facts.
func (*Resolution) UnmarshalJSON([]byte) error {
	return fmt.Errorf("migration resolutions are read-only; use validated producer facts")
}

// compareRestrictions gives exact witnesses a total source-first order, so
// input traversal order and duplicate discoveries cannot change the snapshot.
// Rules: rules/concurrency/scheduling.md §§48–50,57; rules/tooling/diagnostics.md §9.
func compareRestrictions(a, b Restriction) int {
	return cmp.Or(cmp.Compare(a.Source.File, b.Source.File), cmp.Compare(a.Source.Line, b.Source.Line), cmp.Compare(a.Source.Column, b.Source.Column),
		cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Identity, b.Identity), cmp.Compare(a.Reason, b.Reason), cmp.Compare(a.Provenance, b.Provenance),
		cmp.Compare(a.Source.Type, b.Source.Type), cmp.Compare(a.Source.Lexeme, b.Source.Lexeme), cmp.Compare(a.Source.EndLine, b.Source.EndLine),
		cmp.Compare(a.Source.EndColumn, b.Source.EndColumn), cmp.Compare(a.Source.ByteStart, b.Source.ByteStart), cmp.Compare(a.Source.ByteEnd, b.Source.ByteEnd))
}
