package linking

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

type ArchiveMaterializationStrategy string

const GNUDriverArchiveGroup ArchiveMaterializationStrategy = "gnu-driver-group"

// ArchiveMaterializer snapshots a selected toolchain's explicit group strategy.
// Issuing this policy validates metadata, not registered-target qualification.
// The producer must establish compatibility; no executable-name/host inference
// or left-to-right fallback silently substitutes for unavailable capabilities.
// Rules: rules/compiler/linking.md — §§27-29,52-53,59.
type ArchiveMaterializer struct {
	environment string
	toolchain   string
	strategy    ArchiveMaterializationStrategy
	cycles      NativeCycleCapability
}

// NewArchiveMaterializer requires an explicit environment/toolchain identity,
// supported concrete strategy and separate cycle-capability fact. Unknown
// capability permits acyclic selections only; group syntax grants no support.
// Other toolchain mechanisms need their own implementation rather than adopting
// library declaration-order semantics.
// Rules: rules/compiler/linking.md — §§27-29,52-53.
func NewArchiveMaterializer(environment, toolchain string, strategy ArchiveMaterializationStrategy, cycles NativeCycleCapability) (ArchiveMaterializer, error) {
	if environment == "" || toolchain == "" || strategy != GNUDriverArchiveGroup {
		return ArchiveMaterializer{}, fmt.Errorf("archive materialization requires resolved environment/toolchain and a supported explicit strategy")
	}
	cyclePolicy, err := NewNativeDependencyCyclePolicy(environment, toolchain, cycles)
	if err != nil {
		return ArchiveMaterializer{}, err
	}
	return ArchiveMaterializer{environment: environment, toolchain: toolchain, strategy: strategy, cycles: cyclePolicy.capability}, nil
}

// ArchiveArtifact associates canonical archive identity with its resolved host
// tool input path in one environment. The path is not a Sec dependency identity
// or search query. Object/ABI compatibility belongs to the qualifying producer.
// Rules: rules/compiler/linking.md — §§6-7,26,54,66.
type ArchiveArtifact struct {
	Environment string
	Archive     StaticArchiveIdentity
	Path        string
}

// ArchiveInvocation retains canonical resolution and physical group transport
// separately. Arguments contains only selected archives, in canonical identity
// order, enclosed by the selected toolchain's group mechanism. Cycle retains
// one deterministic cross-archive witness when fixed-point support is needed.
// Direct objects, target/output options and any remaining obligations are owned
// by the caller.
// Rules: rules/compiler/linking.md — §§5-7,27-29,59,65.
type ArchiveInvocation struct {
	Environment     string
	Toolchain       string
	Strategy        ArchiveMaterializationStrategy
	Resolution      ArtifactSymbolResolution
	Archives        []ArchiveArtifact
	Arguments       []string
	Cycle           []ArchiveDependencyEdge
	CycleCapability NativeCycleCapability
}

// Materialize applies canonical archive and output-kind policy before emitting
// GNU/Clang driver group arguments. The linker rescans the group to realize the
// already-resolved fixed point; its first scan never defines Sec reachability
// or provider selection. Empty/unused containers are not materialized. Missing
// mappings, unmet output policy and unsupported/unproved live archive cycles
// fail before invocation; unused cycles never activate capability requirements.
// This does not discover paths, qualify toolchains, discharge retained version
// obligations or replace the full LinkPlan/artifact verifier.
// Rules: rules/compiler/linking.md — §§20-22,26-29,33,52-55,59,66.
func (materializer ArchiveMaterializer) Materialize(policy SymbolResolutionPolicy, request ArchiveSelectionRequest, imports []DeclaredSymbolImport, artifacts []ArchiveArtifact) (ArchiveInvocation, error) {
	if materializer.environment == "" || materializer.toolchain == "" || materializer.strategy != GNUDriverArchiveGroup || materializer.environment != policy.environment {
		return ArchiveInvocation{}, fmt.Errorf("archive materialization requires a matching resolved environment and toolchain strategy")
	}
	if policy.output == OutputStaticLibrary {
		return ArchiveInvocation{}, fmt.Errorf("GNU driver archive groups do not construct static-library containers")
	}
	resolution, err := ResolveArtifactSymbols(policy, request, imports)
	if err != nil {
		return ArchiveInvocation{}, err
	}
	cycle := selectedArchiveCycle(resolution.Selection)
	if len(cycle) > 0 && materializer.cycles != NativeCyclesSupported {
		return ArchiveInvocation{}, &ArchiveCycleError{Environment: materializer.environment, Toolchain: materializer.toolchain, Capability: materializer.cycles, Cycle: cycle}
	}
	known := map[StaticArchiveIdentity]bool{}
	for _, archive := range request.Archives {
		known[archive.ID] = true
	}
	paths := map[StaticArchiveIdentity]ArchiveArtifact{}
	for _, artifact := range artifacts {
		if artifact.Environment != materializer.environment || !known[artifact.Archive] || !filepath.IsAbs(artifact.Path) || strings.IndexByte(artifact.Path, 0) >= 0 {
			return ArchiveInvocation{}, fmt.Errorf("archive artifact requires matching environment, known identity and resolved absolute path")
		}
		if _, duplicate := paths[artifact.Archive]; duplicate {
			return ArchiveInvocation{}, fmt.Errorf("duplicate physical mapping for archive %q", artifact.Archive)
		}
		paths[artifact.Archive] = artifact
	}
	selected := map[StaticArchiveIdentity]bool{}
	var ids []StaticArchiveIdentity
	for _, member := range resolution.Selection.Members {
		if !selected[member.Archive] {
			selected[member.Archive] = true
			ids = append(ids, member.Archive)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	result := ArchiveInvocation{Environment: materializer.environment, Toolchain: materializer.toolchain, Strategy: materializer.strategy, Resolution: resolution, Cycle: cycle, CycleCapability: materializer.cycles}
	for _, id := range ids {
		artifact, found := paths[id]
		if !found {
			return ArchiveInvocation{}, fmt.Errorf("selected archive %q has no resolved physical input", id)
		}
		result.Archives = append(result.Archives, artifact)
	}
	if len(ids) != 0 {
		result.Arguments = append(result.Arguments, "-Wl,--start-group")
		for _, artifact := range result.Archives {
			result.Arguments = append(result.Arguments, artifact.Path)
		}
		result.Arguments = append(result.Arguments, "-Wl,--end-group")
	}
	return result, nil
}
