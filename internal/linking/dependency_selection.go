package linking

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/diagnostics"
)

type LogicalNativeDependencyIdentity string
type NativeDependencyCandidateIdentity string
type NativeProviderIdentity string

// NativeDependencyCandidate names an already-qualified realization supplied by
// project/package/platform/build resolution. ID identifies that realization,
// not a source spelling or its search-path position. Origins retain all owning
// metadata causes; this policy neither scans paths nor qualifies target support.
// Rules: rules/compiler/linking.md — §§6-7,54-55.
type NativeDependencyCandidate struct {
	ID       NativeDependencyCandidateIdentity
	Provider NativeProviderIdentity
	Origins  []string
}

// NativeDependencyChoice is an explicit owning-rule result, scoped to the exact
// environment/dependency query. Rule identifies that producer's canonical
// policy, not a user assertion that first-in-PATH is a valid selection rule.
// The producer is responsible for establishing its rule and candidate facts.
// Rules: rules/compiler/linking.md — §§4,6,54-55.
type NativeDependencyChoice struct {
	Environment string
	Dependency  LogicalNativeDependencyIdentity
	Candidate   NativeDependencyCandidateIdentity
	Rule        string
}

type NativeDependencySelectionRequest struct {
	Environment string
	Dependency  LogicalNativeDependencyIdentity
	Candidates  []NativeDependencyCandidate
	Choice      NativeDependencyChoice
}

// NativeDependencySelection retains the chosen realization, all considered
// candidates and any explicit owning rule, in detached canonical order. This
// does not materialize physical linker inputs or requalify provider capability.
// Rules: rules/compiler/linking.md — §§6-7,54-55,65.
type NativeDependencySelection struct {
	Environment string
	Dependency  LogicalNativeDependencyIdentity
	Selected    NativeDependencyCandidate
	Candidates  []NativeDependencyCandidate
	Rule        string
}

// NativeDependencyResolutionError distinguishes missing from ambiguous native
// dependencies while retaining every provider and metadata origin for review.
// Rules: rules/compiler/linking.md — §§55,63-64.2.
type NativeDependencyResolutionError struct {
	Environment string
	Dependency  LogicalNativeDependencyIdentity
	Candidates  []NativeDependencyCandidate
}

// Error explains the complete candidate set without selecting a provider by
// discovery order or inventing a source location for build metadata.
// Rules: rules/compiler/linking.md — §§55,63-64.2.
func (err *NativeDependencyResolutionError) Error() string {
	var message strings.Builder
	fmt.Fprintf(&message, "native dependency %q in environment %q", err.Dependency, err.Environment)
	if len(err.Candidates) == 0 {
		message.WriteString(" has no qualified candidate")
	} else {
		message.WriteString(" is ambiguous without an owning selection rule")
		for _, candidate := range err.Candidates {
			fmt.Fprintf(&message, "; candidate %q from provider %q (origins %q)", candidate.ID, candidate.Provider, candidate.Origins)
		}
	}
	return message.String()
}

// DiagnosticID reuses the canonical link-resolution diagnostic for missing or
// ambiguous native dependencies, rather than issuing an unregistered error.
// Rules: rules/compiler/linking.md — §64.2.
func (err *NativeDependencyResolutionError) DiagnosticID() string {
	return diagnostics.LinkResolution
}

// Help points to the owning dependency metadata rather than suggesting that
// reordering search paths can establish canonical provider precedence.
// Rules: rules/compiler/linking.md — §§54-55,63.
func (err *NativeDependencyResolutionError) Help() string {
	return "Supply a qualified native dependency and resolve multiple candidates through its owning project, package, platform or build rule; search-path order does not select a provider."
}

// ResolveNativeDependency selects a unique qualified realization or consumes an
// explicit scoped owning-rule choice. Distinct realizations remain ambiguous
// even when their provider names match. Repeated facts for one realization
// merge origin evidence only; conflicting provider identity is invalid metadata.
// Rules: rules/compiler/linking.md — §§4,6-7,54-55,64.2.
func ResolveNativeDependency(request NativeDependencySelectionRequest) (NativeDependencySelection, error) {
	if request.Environment == "" || request.Dependency == "" {
		return NativeDependencySelection{}, fmt.Errorf("native dependency selection requires an explicit environment and logical identity")
	}
	hasChoice := request.Choice != (NativeDependencyChoice{})
	if hasChoice && (request.Choice.Environment != request.Environment || request.Choice.Dependency != request.Dependency || request.Choice.Candidate == "" || request.Choice.Rule == "") {
		return NativeDependencySelection{}, fmt.Errorf("native dependency choice requires matching scope, candidate identity and owning rule")
	}
	byID := map[NativeDependencyCandidateIdentity]NativeDependencyCandidate{}
	for _, candidate := range request.Candidates {
		if candidate.ID == "" || candidate.Provider == "" || len(candidate.Origins) == 0 {
			return NativeDependencySelection{}, fmt.Errorf("native dependency candidate requires identity, provider and origin evidence")
		}
		previous, exists := byID[candidate.ID]
		if exists && previous.Provider != candidate.Provider {
			return NativeDependencySelection{}, fmt.Errorf("native dependency candidate %q has conflicting provider identity", candidate.ID)
		}
		origins := append([]string(nil), previous.Origins...)
		for _, origin := range candidate.Origins {
			if origin == "" {
				return NativeDependencySelection{}, fmt.Errorf("native dependency candidate %q has an empty origin", candidate.ID)
			}
			origins = append(origins, origin)
		}
		sort.Strings(origins)
		unique := origins[:0]
		for _, origin := range origins {
			if len(unique) == 0 || unique[len(unique)-1] != origin {
				unique = append(unique, origin)
			}
		}
		candidate.Origins = unique
		byID[candidate.ID] = candidate
	}
	if hasChoice {
		if _, exists := byID[request.Choice.Candidate]; !exists {
			return NativeDependencySelection{}, fmt.Errorf("owning rule %q selects an absent native dependency candidate %q", request.Choice.Rule, request.Choice.Candidate)
		}
	}
	var candidates []NativeDependencyCandidate
	for _, candidate := range byID {
		candidates = append(candidates, candidate)
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
	if len(candidates) == 0 || len(candidates) > 1 && !hasChoice {
		return NativeDependencySelection{}, &NativeDependencyResolutionError{Environment: request.Environment, Dependency: request.Dependency, Candidates: candidates}
	}
	selected := candidates[0]
	if hasChoice {
		selected = byID[request.Choice.Candidate]
	}
	selected.Origins = append([]string(nil), selected.Origins...)
	return NativeDependencySelection{Environment: request.Environment, Dependency: request.Dependency, Selected: selected, Candidates: candidates, Rule: request.Choice.Rule}, nil
}
