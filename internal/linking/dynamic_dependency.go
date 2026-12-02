package linking

import (
	"fmt"
	"path/filepath"
	"strings"
)

type DynamicDependencyRealizationKind string

const (
	DynamicSharedLibrary DynamicDependencyRealizationKind = "shared-library"
	DynamicImportLibrary DynamicDependencyRealizationKind = "import-library"
	DynamicFramework     DynamicDependencyRealizationKind = "framework"
)

// DynamicDependencyRealization is a qualified target-owned realization of a
// logical dependency candidate. Provider is its canonical provider identity;
// LoaderIdentity is the environment's loader-facing name, and Path is a resolved
// host tool input. None is inferred from another or from a filename extension.
// An import library is a dynamic provider realization, not a static archive of
// Sec link units. Issuing these facts does not qualify a target or ABI.
// Rules: rules/compiler/linking.md — §§4,6-7,30-31,53-54.
type DynamicDependencyRealization struct {
	Environment    string
	Candidate      NativeDependencyCandidateIdentity
	Provider       NativeProviderIdentity
	Kind           DynamicDependencyRealizationKind
	LoaderIdentity string
	Path           string
}

// DynamicDependency preserves the logical selection, physical realization and
// live symbol/provider/version obligations separately. Resolution uses dynamic
// routes, never archive-member extraction; version duties remain undischarged
// by route selection and must be checked during realization/artifact validation.
// Rules: rules/compiler/linking.md — §§6-7,20-21,30-33,51,65.
type DynamicDependency struct {
	Selection   NativeDependencySelection
	Realization DynamicDependencyRealization
	Resolution  ArtifactSymbolResolution
}

// ResolveDynamicDependency consumes canonical candidate/owning-rule selection,
// then binds the chosen provider to exactly one target realization. Required
// imports are live obligations supplied by reachability/ABI producers; merely
// listing unused declarations must not activate them. The canonical artifact
// resolver enforces exact provider permissions and preserves version metadata.
// Empty requirements create no live symbol import. This query does not discover
// files, infer loader naming, qualify providers, emit driver flags, or discharge
// physical loader/version/ABI obligations.
// Rules: rules/compiler/linking.md — §§4,6-7,20-21,30-33,41,54-55,65.
func ResolveDynamicDependency(policy SymbolResolutionPolicy, request NativeDependencySelectionRequest, realizations []DynamicDependencyRealization, required []DeclaredSymbolImport) (DynamicDependency, error) {
	if policy.environment == "" || request.Environment != policy.environment {
		return DynamicDependency{}, fmt.Errorf("dynamic dependency requires a matching resolved LinkEnvironment")
	}
	selection, err := ResolveNativeDependency(request)
	if err != nil {
		return DynamicDependency{}, err
	}
	candidates := map[NativeDependencyCandidateIdentity]NativeProviderIdentity{}
	for _, candidate := range selection.Candidates {
		candidates[candidate.ID] = candidate.Provider
	}
	byCandidate := map[NativeDependencyCandidateIdentity]DynamicDependencyRealization{}
	for _, realization := range realizations {
		provider, known := candidates[realization.Candidate]
		if !known || realization.Environment != policy.environment || realization.Provider != provider || realization.LoaderIdentity == "" || strings.IndexByte(realization.LoaderIdentity, 0) >= 0 || !filepath.IsAbs(realization.Path) || strings.IndexByte(realization.Path, 0) >= 0 {
			return DynamicDependency{}, fmt.Errorf("dynamic realization requires matching environment/candidate/provider, explicit loader identity and resolved absolute input path")
		}
		switch realization.Kind {
		case DynamicSharedLibrary, DynamicImportLibrary, DynamicFramework:
		default:
			return DynamicDependency{}, fmt.Errorf("unknown dynamic dependency realization %q", realization.Kind)
		}
		if _, duplicate := byCandidate[realization.Candidate]; duplicate {
			return DynamicDependency{}, fmt.Errorf("duplicate physical realization for native dependency candidate %q", realization.Candidate)
		}
		byCandidate[realization.Candidate] = realization
	}
	realization, found := byCandidate[selection.Selected.ID]
	if !found {
		return DynamicDependency{}, fmt.Errorf("selected native dependency candidate %q has no dynamic realization", selection.Selected.ID)
	}
	var roots []ArchiveSymbol
	for _, imported := range required {
		if imported.Mode != DynamicImport || imported.Provider != string(selection.Selected.Provider) {
			return DynamicDependency{}, fmt.Errorf("dynamic dependency requirements must name the selected provider and dynamic import mode")
		}
		roots = append(roots, imported.Symbol)
	}
	resolution, err := ResolveArtifactSymbols(policy, ArchiveSelectionRequest{Roots: roots}, required)
	if err != nil {
		return DynamicDependency{}, err
	}
	return DynamicDependency{Selection: selection, Realization: realization, Resolution: resolution}, nil
}
