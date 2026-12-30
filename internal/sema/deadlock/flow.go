package deadlock

// FlowBlockID and FlowEventID identify producer-normalized CFG blocks and
// resource events within one canonical snapshot. They are not source names.
// Rules: rules/analysis/deadlock_analysis.md §§5,12–19,47.
type FlowBlockID string
type FlowEventID string

// HeldCertainty distinguishes absence of a represented hold from definite and
// possible holds. It is not deadlock proof strength or whole-program coverage.
// Rules: rules/analysis/deadlock_analysis.md §§12(1)–(3),19(1)–(4).
type HeldCertainty uint8

const (
	NotHeld HeldCertainty = iota
	DefinitelyHeld
	PossiblyHeld
)

type HeldResource struct {
	Resource  NodeID
	Certainty HeldCertainty
}

// ResourceEventKind describes canonical ownership/progress facts. HoldEnded
// means the resource is no longer held, not merely decrementing a reentrant
// count. A conditional/aliased release uses HoldMayEnd for affected identities.
// Producers must model guards, cleanup, calls and resource-specific semantics;
// this consumer never infers an event from a method spelling or resource name.
// Rules: rules/analysis/deadlock_analysis.md §§5,13–19,27–29,33,42.
type ResourceEventKind uint8

const (
	AcquireWait ResourceEventKind = iota + 1
	AcquireSucceeded
	AcquireFailed
	HoldEnded
	HoldMayEnd
)

type ResourceEvent struct {
	ID       FlowEventID
	Kind     ResourceEventKind
	Resource NodeID
}

type ResourceBlock struct {
	ID         FlowBlockID
	Events     []ResourceEvent
	Successors []FlowBlockID
}

// ResourceFlow consumes finite canonical resource identities and an explicit
// reachable-edge CFG. InitialHeld and InitialWaits retain caller/entry facts;
// EntryUnreachable explicitly denotes bottom, rather than a reachable empty
// state. Initial waits are possible dependencies, not simultaneous-wait proofs.
// Absence of an event/identity never proves complete source coverage. The producer
// removes proven-unreachable edges and must normalize alias/ownership facts into
// this scope before supplying successful acquisition or complete release events.
// Rules: rules/analysis/deadlock_analysis.md §§5–6,12–20,41–43,47,59.
type ResourceFlow struct {
	Scope            string
	Resources        []NodeID
	Entry            FlowBlockID
	InitialHeld      []HeldResource
	InitialWaits     []NodeID
	EntryUnreachable bool
	Blocks           []ResourceBlock
}

// ResourceState is detached point-local data. PossibleWaits contains a may-wait
// union at joins, never a proof of simultaneous waiting or resource ownership.
// Reachable=false is separate from a reachable point with no represented holds.
// Rules: rules/analysis/deadlock_analysis.md §§12,14,18(5),19–20,51.
type ResourceState struct {
	Reachable     bool
	Held          []HeldResource
	PossibleWaits []NodeID
}

type ResourcePoint struct {
	Event         FlowEventID
	Before, After ResourceState
}

type ResourceBlockState struct {
	Block       FlowBlockID
	Entry, Exit ResourceState
	Points      []ResourcePoint
}

// AcquisitionOrder retains the predecessor's exact held certainty at a
// successful acquisition. These are input facts for later graph/evidence
// construction, not assigned ProvenPossible edges or deadlock findings.
// Rules: rules/analysis/deadlock_analysis.md §§6,13,19,49–51.
type AcquisitionOrder struct {
	From, To        NodeID
	At              FlowEventID
	PredecessorHeld HeldCertainty
}

// AcquisitionWait records a resource-progress dependency without granting
// ownership. Producer scope carries execution provenance; generalized wait-for
// graphs and resource-specific cycle realizability are separate consumers.
// Rules: rules/analysis/deadlock_analysis.md §§7,14(1)–(4),16,21,51.
type AcquisitionWait struct {
	At         FlowEventID
	Resource   NodeID
	HeldBefore []HeldResource
}

type ResourceFlowResult struct {
	Scope  string
	Blocks []ResourceBlockState
	Orders []AcquisitionOrder
	Waits  []AcquisitionWait
}
