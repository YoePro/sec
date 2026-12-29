package deadlock

import "fmt"

// DeadlockClass is a finding classification, distinct from edge strength and
// failure to prove a mandatory deadlock-freedom requirement.
// Rules: rules/analysis/deadlock_analysis.md §§8–10,49–51.
type DeadlockClass string

const (
	DeadlockUnknown   DeadlockClass = "Unknown"
	PotentialDeadlock DeadlockClass = "PotentialDeadlock"
	ProvenDeadlock    DeadlockClass = "ProvenDeadlock"
)

type WitnessObligation string

const (
	ParticipantReachable        WitnessObligation = "participant-reachable"
	ResourceIdentityCompatible  WitnessObligation = "resource-identity-compatible"
	BlockingSemanticsValid      WitnessObligation = "blocking-semantics-valid"
	OwnershipProgressDependency WitnessObligation = "ownership-progress-dependency"
	CapacityAllowsBlockedState  WitnessObligation = "capacity-allows-blocked-state"
	NoGuaranteedCycleEscape     WitnessObligation = "no-guaranteed-cycle-escape"
	JointPathCompatible         WitnessObligation = "joint-path-compatible"
	JointExecutionCompatible    WitnessObligation = "joint-execution-compatible"
)

type WitnessFactState string

const (
	WitnessUnproven WitnessFactState = ""
	WitnessProven   WitnessFactState = "proven"
	WitnessRefuted  WitnessFactState = "refuted"
)

// WitnessFact is an internal canonical producer proof, never a user annotation
// or an unverified import. Edge is required for per-dependency obligations and
// empty for the two joint obligations. Proven/Refuted require EvidenceID naming
// the derivation. Proven discharges the premise, including an explicit canonical
// proof of inapplicability (an ownership/progress edge need not itself block;
// its BlockingSemanticsValid premise verifies that distinction). No premise is
// silently inapplicable: capacity is never defaulted to one, and ownership edges
// are never assumed to be waits. Refuted means proof of the opposite, not an
// inability to prove: refuting NoGuaranteedCycleEscape establishes guaranteed
// cycle-breaking progress.
// Rules: rules/analysis/deadlock_analysis.md §§9,30,49–58.
type WitnessFact struct {
	Obligation WitnessObligation
	Edge       EdgeID
	State      WitnessFactState
	EvidenceID string
}

// CycleWitness consumes facts about ONE joint reachable cyclic-wait witness.
// Producers own sound derivation from canonical path/instance/resource/progress
// semantics. Separate individually feasible states cannot be mixed into one
// witness. Binding covers exact candidate dependencies/evidence; Producer and
// WitnessID bind the proof's provenance. Missing facts remain unproven. This
// gate neither manufactures those proofs nor defines a foreign metadata format.
// Rules: rules/analysis/deadlock_analysis.md §§8–9,20–22,49–58,77–82.
type CycleWitness struct {
	Binding             [32]byte
	Producer, WitnessID string
	Facts               []WitnessFact
}

type CycleAssessmentDetails struct {
	Binding [32]byte
	Kind    GraphKind
	Scope   string
	Class   DeadlockClass
	// Excluded rejects this candidate only; it is not a positive no-cycle proof.
	Excluded            bool
	Edges               []EdgeID
	Facts               []WitnessFact
	Reasons             []string
	Producer, WitnessID string
}

// CycleAssessment is issued by the witness gate, with detached detail snapshots.
// Its zero value is not a finding or positive deadlock-freedom assertion.
// Rules: rules/analysis/deadlock_analysis.md §§8–10,49–58,67.
type CycleAssessment struct{ details CycleAssessmentDetails }

// Details returns independent classification/evidence data for later consumers.
// Rules: rules/analysis/deadlock_analysis.md §§49,60–64,82.
func (a CycleAssessment) Details() CycleAssessmentDetails {
	d := a.details
	d.Edges = append([]EdgeID(nil), d.Edges...)
	d.Facts = append([]WitnessFact(nil), d.Facts...)
	d.Reasons = append([]string(nil), d.Reasons...)
	return d
}

// Assess requires positive supported edge structure and proven participant
// reachability before even PotentialDeadlock. ProvenDeadlock additionally needs
// a wait-for graph, strong precise edges and every per-edge AND joint witness
// obligation proven. A refutation excludes only this candidate; incomplete
// information never fabricates a potential cycle or positive no-cycle proof.
// Rules: rules/analysis/deadlock_analysis.md §§8–10,49–58,82,87–89.
func (c CycleCandidate) Assess(witness CycleWitness) (CycleAssessment, error) {
	if c.snapshot.Scope == "" {
		return CycleAssessment{}, fmt.Errorf("unavailable cycle candidate")
	}
	facts, err := c.validateWitness(witness)
	if err != nil {
		return CycleAssessment{}, err
	}
	d := CycleAssessmentDetails{Binding: c.snapshot.Binding, Kind: c.snapshot.Kind,
		Scope: c.snapshot.Scope, Class: DeadlockUnknown, Facts: facts,
		Producer: witness.Producer, WitnessID: witness.WitnessID}
	for _, edge := range c.snapshot.Edges {
		d.Edges = append(d.Edges, edge.ID)
	}
	refuted, missing, unreachable := false, false, false
	for _, fact := range facts {
		label := string(fact.Obligation)
		if fact.Edge != "" {
			label += " on " + string(fact.Edge)
		}
		switch fact.State {
		case WitnessRefuted:
			refuted = true
			d.Reasons = append(d.Reasons, "refuted "+label)
		case WitnessUnproven:
			missing = true
			if fact.Obligation == ParticipantReachable {
				unreachable = true
			}
			d.Reasons = append(d.Reasons, "unproven "+label)
		}
	}
	if refuted {
		d.Class, d.Excluded = "", true
		return CycleAssessment{details: d}, nil
	}
	supported, strong := true, true
	for _, edge := range c.snapshot.Edges {
		e := c.snapshot.Evidence[edge.ID]
		if e.Strength == Unknown {
			supported = false
			d.Reasons = append(d.Reasons, "unsupported dependency "+string(edge.ID))
		}
		if e.Strength != ProvenPossible || !e.PreciseIdentity || e.Context == "" || (e.Path != nil && e.Path.Widened) {
			strong = false
			d.Reasons = append(d.Reasons, "incomplete dependency proof "+string(edge.ID))
		}
	}
	if !supported || unreachable {
		return CycleAssessment{details: d}, nil
	}
	d.Class = PotentialDeadlock
	if c.snapshot.Kind != WaitForGraph {
		d.Reasons = append(d.Reasons, "lock-order projection requires a cyclic wait witness")
	} else if !missing && strong {
		d.Class = ProvenDeadlock
	}
	return CycleAssessment{details: d}, nil
}
