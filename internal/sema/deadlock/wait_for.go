package deadlock

import "fmt"

// WaitNodeKind separates execution identities from resources and progress
// identities, even when their opaque producer IDs have identical text.
// Rules: rules/analysis/deadlock_analysis.md §§4–5,7,24,27,35–37,47.
type WaitNodeKind string

const (
	WaitExecution         WaitNodeKind = "execution"
	WaitResource          WaitNodeKind = "resource"
	WaitTaskCompletion    WaitNodeKind = "task-completion"
	WaitThreadCompletion  WaitNodeKind = "thread-completion"
	WaitForeignCompletion WaitNodeKind = "foreign-completion"
	WaitEventProgress     WaitNodeKind = "event-progress"
	WaitPlatformProgress  WaitNodeKind = "platform-progress"
	WaitAvailability      WaitNodeKind = "resource-availability"
	WaitUnknownProgress   WaitNodeKind = "unknown-progress"
)

type WaitNode struct {
	Kind WaitNodeKind
	ID   string
}

type WaitDependencyKind string

const (
	ExecutionWaitsFor  WaitDependencyKind = "waits-for"
	ResourceOwnedBy    WaitDependencyKind = "owned-by"
	ProgressProvidedBy WaitDependencyKind = "progress-provided-by"
)

// WaitDependency consumes one canonical dependency, not source/runtime names.
// WaitsFor goes from an execution to a resource/progress; OwnedBy goes from a
// resource to its owner; ProgressProvidedBy connects progress/resource nodes to
// canonical providers, including other progress nodes. These facts alone do not
// prove blocking, capacity, joint reachability or the absence of an escape.
// Rules: rules/analysis/deadlock_analysis.md §§4,7–9,24,27–29,35–37,49–51.
type WaitDependency struct {
	ID       EdgeID
	Kind     WaitDependencyKind
	From, To WaitNode
	Evidence EdgeEvidence
}

// UnknownForeignWait localizes a resolved foreign call's unidentified wait.
// ForeignOrigin identifies the canonical contract/call origin, not a heuristic
// based on its spelling. Evidence describes an unknown dependency and must not
// claim a proven/precise target. No program resource is invented for it.
// Rules: rules/analysis/deadlock_analysis.md §§35(2)–(5),49–51,60,67.
type UnknownForeignWait struct {
	ID            EdgeID
	Context       WaitNode
	ForeignOrigin string
	Reason        string
	Evidence      EdgeEvidence
}

type WaitForInput struct {
	Scope               string
	Nodes               []WaitNode
	Dependencies        []WaitDependency
	UnknownForeignWaits []UnknownForeignWait
	Causes              []CauseFrame
}

type WaitForDetails struct {
	Graph               Graph
	Nodes               map[NodeID]WaitNode
	Kinds               map[EdgeID]WaitDependencyKind
	UnknownForeignWaits []UnknownForeignWait
}

// WaitForProjection is an immutable canonical mixed-dependency snapshot.
// Localized unknowns stay outside the edge set but block a positive no-cycle
// proof for this snapshot. Its zero value is not a validated projection.
// Rules: rules/analysis/deadlock_analysis.md §§4,7–9,35,47–51,60,67,82.
type WaitForProjection struct{ details WaitForDetails }

// canonicalWaitNode validates and length-frames typed producer identities. It
// never collapses equal spellings across execution/resource/progress namespaces.
// Rules: rules/analysis/deadlock_analysis.md §§4–5,7,47,82.
func canonicalWaitNode(node WaitNode) (NodeID, error) {
	if node.ID == "" {
		return "", fmt.Errorf("wait-for node requires a canonical identity")
	}
	switch node.Kind {
	case WaitExecution, WaitResource, WaitTaskCompletion, WaitThreadCompletion,
		WaitForeignCompletion, WaitEventProgress, WaitPlatformProgress, WaitAvailability, WaitUnknownProgress:
	default:
		return "", fmt.Errorf("unsupported wait-for node kind %q", node.Kind)
	}
	return NodeID(fmt.Sprintf("wait:%d:%s%d:%s", len(node.Kind), node.Kind, len(node.ID), node.ID)), nil
}

// validateWaitDependency rejects category/endpoint contradictions without
// introducing task, thread, event, foreign or platform runtime semantics.
// Unknown progress cannot carry invented precise or strong dependency evidence.
// Rules: rules/analysis/deadlock_analysis.md §§4,7,23–29,35,49–51.
func validateWaitDependency(dependency WaitDependency) error {
	valid := false
	switch dependency.Kind {
	case ExecutionWaitsFor:
		valid = dependency.From.Kind == WaitExecution && dependency.To.Kind != WaitExecution
	case ResourceOwnedBy:
		valid = dependency.From.Kind == WaitResource && dependency.To.Kind == WaitExecution
	case ProgressProvidedBy:
		valid = dependency.From.Kind != WaitExecution
	}
	if !valid {
		return fmt.Errorf("invalid wait dependency %q endpoint categories", dependency.ID)
	}
	if (dependency.From.Kind == WaitUnknownProgress || dependency.To.Kind == WaitUnknownProgress) &&
		(dependency.Evidence.Strength != Unknown || dependency.Evidence.PreciseIdentity) {
		return fmt.Errorf("unknown progress cannot carry precise or strong dependency evidence %q", dependency.ID)
	}
	return nil
}
