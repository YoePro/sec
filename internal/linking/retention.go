package linking

import (
	"fmt"
	"strings"

	"sec/internal/diagnostics"
)

// LinkRetentionObservation records which canonical graph obligations survive a
// proposed or completed stripping step in one artifact/plan scope. Symbols are
// graph identities, not raw object-file symbol spellings. A surviving foreign
// obligation need not be a definition in the artifact. The producer must supply
// the complete survival facts for this scope; this is not an artifact reader or
// proof that roots/dependencies were completely produced.
// Rules: rules/compiler/linking.md — §§34-45,50-51.
type LinkRetentionObservation struct {
	Scope   string
	Symbols []ArchiveSymbol
}

// LinkRetentionError retains every missing obligation and its canonical cause.
// Reachability includes all roots and path prefixes, so a missing dependency's
// explanation can be followed through retained or missing parents to its root.
// Rules: rules/compiler/linking.md — §§44-45,63-64.
type LinkRetentionError struct {
	Reachability LinkReachability
	Missing      []LinkReachabilityCause
}

// Error explains all removed obligations without inferring source positions or
// treating whatever an external linker retained as the canonical live set.
// Rules: rules/compiler/linking.md — §§44-45,63-64.
func (err *LinkRetentionError) Error() string {
	var message strings.Builder
	fmt.Fprintf(&message, "canonical link retention failed in scope %q", err.Reachability.Scope)
	for _, cause := range err.Missing {
		fmt.Fprintf(&message, "; missing %s (root %q, depth %d, reason %q)", archiveSymbolDescription(cause.Symbol), cause.Root, cause.Depth, cause.Reason)
	}
	return message.String()
}

// DiagnosticID uses the existing missing-retained-symbol diagnostic rather than
// introducing an unregistered error or misclassifying this as source typing.
// Rules: rules/compiler/linking.md — §64.3.
func (err *LinkRetentionError) DiagnosticID() string {
	return diagnostics.LinkArtifactVerification
}

// Help describes the owning retention remedy without disabling permitted dead
// stripping or requiring every unused private implementation entity to survive.
// Rules: rules/compiler/linking.md — §§44-45.
func (err *LinkRetentionError) Help() string {
	return "Preserve every canonical root and reachable dependency through the target retention mechanisms; only unreachable entities may be removed."
}

// ValidateLinkRetention permits removal of any subset of unreachable nodes and
// rejects removal of any root or reachable dependency. The canonical graph is
// analyzed afresh, never replaced by a caller-supplied live set. Scope mismatch,
// malformed graphs and contradictory observation metadata fail independently
// of genuine missing-obligation failures. Inputs and returned evidence do not
// alias. Concrete linker flags, survival-fact extraction, LinkPlan production
// and full artifact verification belong to their separate owning boundaries.
// Rules: rules/compiler/linking.md — §§34-45,50-51,64.3.
func ValidateLinkRetention(graph LinkReachabilityGraph, observation LinkRetentionObservation) error {
	reachability, err := AnalyzeLinkReachability(graph)
	if err != nil {
		return err
	}
	if observation.Scope != graph.Scope {
		return fmt.Errorf("link retention observation scope %q does not match canonical scope %q", observation.Scope, graph.Scope)
	}
	known := make(map[ArchiveSymbol]bool, len(graph.Nodes))
	for _, symbol := range graph.Nodes {
		known[symbol] = true
	}
	retained := make(map[ArchiveSymbol]bool, len(observation.Symbols))
	for _, symbol := range observation.Symbols {
		if !known[symbol] || retained[symbol] {
			return fmt.Errorf("invalid, unknown or duplicate symbol in link retention observation")
		}
		retained[symbol] = true
	}
	var missing []LinkReachabilityCause
	for _, cause := range reachability.Causes {
		if !retained[cause.Symbol] {
			missing = append(missing, cause)
		}
	}
	if len(missing) != 0 {
		return &LinkRetentionError{Reachability: reachability, Missing: missing}
	}
	return nil
}
