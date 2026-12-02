package linking

import (
	"fmt"
	"sort"
	"strings"

	"sec/internal/diagnostics"
)

type OutputArtifactKind string

const (
	OutputExecutable    OutputArtifactKind = "executable"
	OutputStaticLibrary OutputArtifactKind = "static-library"
	OutputSharedLibrary OutputArtifactKind = "shared-library"
	OutputObject        OutputArtifactKind = "object"
)

type SymbolResolutionMode string

const (
	StaticDefinition SymbolResolutionMode = "StaticDefinition"
	DynamicImport    SymbolResolutionMode = "DynamicImport"
	PlatformProvided SymbolResolutionMode = "PlatformProvided"
)

// SymbolImportPermission is an exact environment-owned mode/provider permission;
// it is not a wildcard, host search-path entry or declaration of target support.
// Rules: rules/compiler/linking.md — §§20-21,32.
type SymbolImportPermission struct {
	Mode     SymbolResolutionMode
	Provider string
}

// DeclaredSymbolImport carries an explicit resolution route and any supplied
// target-owned version requirements. Neither grants environment permission.
// Rules: rules/compiler/linking.md — §§20-21,30,33.
type DeclaredSymbolImport struct {
	Symbol           ArchiveSymbol
	Mode             SymbolResolutionMode
	Provider         string
	RequiredVersions ImportVersionRequirements
}

// SymbolResolutionPolicy snapshots a resolved environment's artifact policy.
// Its constructor consumes canonical producer facts, not host/linker defaults.
// The zero value is unresolved and cannot validate an artifact.
// Rules: rules/compiler/linking.md — §§16,20-22,32,49.
type SymbolResolutionPolicy struct {
	environment        string
	output             OutputArtifactKind
	preserveUnresolved bool
	imports            map[SymbolImportPermission]bool
	dynamic            map[SymbolImportPermission]DynamicResolutionContract
}

// NewSymbolResolutionPolicy freezes explicit output-kind and import permissions.
// Executables cannot preserve missing mandatory references. Other artifacts may
// defer external references only when their selected environment permits it;
// shared-library policy is explicit rather than assumed universally permissive.
// Optional contracts alone permit target-owned dynamic lookup/interposition;
// they never grant import permission or native provider ambiguity.
// Rules: rules/compiler/linking.md — §§16,20-22,32,49.
func NewSymbolResolutionPolicy(environment string, output OutputArtifactKind, preserveUnresolved bool, permissions []SymbolImportPermission, contracts ...DynamicResolutionContract) (SymbolResolutionPolicy, error) {
	if environment == "" {
		return SymbolResolutionPolicy{}, fmt.Errorf("symbol resolution requires a resolved LinkEnvironment identity")
	}
	switch output {
	case OutputExecutable, OutputStaticLibrary, OutputSharedLibrary, OutputObject:
	default:
		return SymbolResolutionPolicy{}, fmt.Errorf("unresolved output artifact kind %q", output)
	}
	if output == OutputExecutable && preserveUnresolved {
		return SymbolResolutionPolicy{}, fmt.Errorf("final executable policy cannot preserve unresolved mandatory symbols")
	}
	policy := SymbolResolutionPolicy{environment: environment, output: output, preserveUnresolved: preserveUnresolved, imports: map[SymbolImportPermission]bool{}}
	for _, permission := range permissions {
		if (permission.Mode != DynamicImport && permission.Mode != PlatformProvided) || permission.Provider == "" {
			return SymbolResolutionPolicy{}, fmt.Errorf("invalid environment symbol import permission")
		}
		policy.imports[permission] = true
	}
	var err error
	policy.dynamic, err = freezeDynamicResolutionContracts(environment, contracts)
	if err != nil {
		return SymbolResolutionPolicy{}, err
	}
	return policy, nil
}

// ResolvedArtifactSymbol records the selected static definition/import route.
// RequiredVersions remains an explicit obligation, not a satisfaction proof.
// Rules: rules/compiler/linking.md — §§20-22,32-33,49,51.
type ResolvedArtifactSymbol struct {
	Symbol   ArchiveSymbol
	Mode     SymbolResolutionMode
	Units    []LinkUnitIdentity
	Provider string
	// RequiredVersions remains an obligation for target realization/artifact
	// verification; resolving the symbol route does not discharge it.
	RequiredVersions ImportVersionRequirements
	// DynamicResolution is zero for an exact route. A nonzero contract retains
	// allowed provider alternatives without claiming a runtime winner.
	DynamicResolution DynamicResolutionContract
}

// ArtifactSymbolResolution retains provided, resolved and deferred requirements
// as distinct facts. Preserved requirements are not resolved imports. Archive
// selection and its provenance remain available for later artifact metadata.
// Rules: rules/compiler/linking.md — §§18,20-22,26-27,33.
type ArtifactSymbolResolution struct {
	Environment string
	Output      OutputArtifactKind
	Selection   ArchiveSelection
	Provided    []ArchiveSymbol
	Resolved    []ResolvedArtifactSymbol
	Preserved   []ArchiveRequirement
}

// DeniedSymbolImport retains the declared route and the reachable requirement
// that activated it, including root/referrer provenance for diagnostics.
// Rules: rules/compiler/linking.md — §§20-21,32,49,64.
type DeniedSymbolImport struct {
	Import            DeclaredSymbolImport
	Requirement       ArchiveRequirement
	DynamicResolution DynamicResolutionContract
}

// ArtifactSymbolResolutionError retains all unmet requirements and denied live
// imports. It is an artifact-policy failure, not a Sec source-typing judgment.
// Rules: rules/compiler/linking.md — §§20-22,64.
type ArtifactSymbolResolutionError struct {
	Environment   string
	Output        OutputArtifactKind
	Missing       []ArchiveRequirement
	DeniedImports []DeniedSymbolImport
}

// Error explains the complete resolution failure without fabricating source
// locations or treating permissive external-linker flags as proof.
// Rules: rules/compiler/linking.md — §§21,64.
func (err *ArtifactSymbolResolutionError) Error() string {
	var message strings.Builder
	fmt.Fprintf(&message, "symbol resolution failed for %s in environment %q", err.Output, err.Environment)
	for _, requirement := range err.Missing {
		fmt.Fprintf(&message, "; unresolved %s (root=%t, referenced by %q, candidates %q)", archiveSymbolDescription(requirement.Symbol), requirement.Root, requirement.ReferencedBy, requirement.Candidates)
	}
	for _, imported := range err.DeniedImports {
		fmt.Fprintf(&message, "; %s import %s from %q is not permitted (root=%t, referenced by %q)", imported.Import.Mode, archiveSymbolDescription(imported.Import.Symbol), imported.Import.Provider, imported.Requirement.Root, imported.Requirement.ReferencedBy)
		message.WriteString(importVersionDescription(imported.Import.RequiredVersions))
		if imported.DynamicResolution.ID != "" {
			contract := imported.DynamicResolution
			fmt.Fprintf(&message, "; dynamic contract %q (%s, model %q, origin %q, eligible providers %q)", contract.ID, contract.Kind, contract.Model, contract.Origin, contract.EligibleProviders)
		}
	}
	return message.String()
}

// DiagnosticID classifies unmet symbol/import obligations as canonical linking
// failures rather than unregistered tool text or source-typing errors.
// Rules: rules/compiler/linking.md — §64.2.
func (err *ArtifactSymbolResolutionError) DiagnosticID() string {
	return diagnostics.LinkResolution
}

// Help preserves the selected environment's authority over import permission
// and dynamic models; changing provider order cannot repair missing permission.
// Rules: rules/compiler/linking.md — §§20-22,32,63-64.
func (err *ArtifactSymbolResolutionError) Help() string {
	return "Resolve mandatory symbols through included definitions or explicitly permitted imports; dynamic lookup and interposition require a matching environment-owned contract, not provider list order."
}

// ResolveArtifactSymbols applies output/environment policy after canonical
// archive selection. Definitions, explicit permitted dynamic/platform imports
// and later-consumer obligations stay distinct. Ambiguous archive providers
// cannot be disguised as external unresolved references. Unqualified Available
// inputs are rejected so a caller cannot bypass import permission validation.
// Version obligations are retained on routes and denied-import evidence; this
// query does not interpret target version grammars or discharge those duties.
// Explicit dynamic contracts remain obligations for physical realization and
// optimization consumers; resolving a route never selects a runtime winner.
// Rules: rules/compiler/linking.md — §§18-22,26-28,32-33,49,64.
func ResolveArtifactSymbols(policy SymbolResolutionPolicy, request ArchiveSelectionRequest, imports []DeclaredSymbolImport) (ArtifactSymbolResolution, error) {
	if policy.environment == "" {
		return ArtifactSymbolResolution{}, fmt.Errorf("symbol resolution policy is unresolved")
	}
	if len(request.Available) != 0 {
		return ArtifactSymbolResolution{}, fmt.Errorf("artifact resolution requires included definitions or explicit declared imports, not unqualified available symbols")
	}
	declared := map[ArchiveSymbol]DeclaredSymbolImport{}
	for _, imported := range imports {
		if !validArchiveSymbol(imported.Symbol) || (imported.Mode != DynamicImport && imported.Mode != PlatformProvided) || imported.Provider == "" {
			return ArtifactSymbolResolution{}, fmt.Errorf("invalid declared symbol import")
		}
		if imported.Symbol.ForeignName != "" && imported.Symbol.ForeignProvider != imported.Provider {
			return ArtifactSymbolResolution{}, fmt.Errorf("foreign symbol provider contradicts its declared import")
		}
		if err := validateImportVersions(policy.environment, imported.RequiredVersions); err != nil {
			return ArtifactSymbolResolution{}, err
		}
		if _, dynamic := policy.dynamic[SymbolImportPermission{Mode: imported.Mode, Provider: imported.Provider}]; dynamic && imported.Symbol.Native.Valid() {
			return ArtifactSymbolResolution{}, fmt.Errorf("native Sec binary symbols require canonical providers, not a foreign/platform dynamic lookup contract")
		}
		if previous, exists := declared[imported.Symbol]; exists && previous != imported {
			return ArtifactSymbolResolution{}, fmt.Errorf("conflicting declared providers, modes or version requirements for %s", archiveSymbolDescription(imported.Symbol))
		}
		declared[imported.Symbol] = imported
	}
	// Availability here means a declared resolution route, not permission. Only
	// live routes are activated and validated against the frozen environment.
	selectionRequest := request
	selectionRequest.Available = nil
	for symbol := range declared {
		selectionRequest.Available = append(selectionRequest.Available, symbol)
	}
	selection, err := SelectArchiveMembers(selectionRequest)
	if err != nil {
		return ArtifactSymbolResolution{}, err
	}
	definitions := map[ArchiveSymbol][]LinkUnitIdentity{}
	addDefinitions := func(unit ArchiveLinkUnit) {
		for _, symbol := range unit.Definitions {
			definitions[symbol] = append(definitions[symbol], unit.ID)
		}
	}
	for _, unit := range request.Inputs {
		addDefinitions(unit)
	}
	for _, member := range selection.Members {
		addDefinitions(member.Unit)
	}
	result := ArtifactSymbolResolution{Environment: policy.environment, Output: policy.output, Selection: selection}
	provided := make([]ArchiveSymbol, 0, len(definitions))
	for symbol := range definitions {
		provided = append(provided, symbol)
	}
	result.Provided = canonicalArchiveSymbols(provided)
	failure := &ArtifactSymbolResolutionError{Environment: policy.environment, Output: policy.output}
	for _, requirement := range selection.Unresolved {
		if !policy.preserveUnresolved || len(requirement.Candidates) > 0 {
			failure.Missing = append(failure.Missing, cloneArchiveRequirement(requirement))
		} else {
			result.Preserved = append(result.Preserved, cloneArchiveRequirement(requirement))
		}
	}
	for _, requirement := range selection.Requirements {
		imported, isImport := declared[requirement.Symbol]
		units := definitions[requirement.Symbol]
		if isImport && len(units) > 0 {
			return ArtifactSymbolResolution{}, fmt.Errorf("included definition and declared import require explicit provider resolution for %s", archiveSymbolDescription(requirement.Symbol))
		}
		if len(units) > 0 {
			units = append([]LinkUnitIdentity(nil), units...)
			sort.Slice(units, func(i, j int) bool { return units[i] < units[j] })
			result.Resolved = append(result.Resolved, ResolvedArtifactSymbol{Symbol: requirement.Symbol, Mode: StaticDefinition, Units: units})
		} else if isImport {
			contract := cloneDynamicResolutionContract(policy.dynamic[SymbolImportPermission{Mode: imported.Mode, Provider: imported.Provider}])
			if !policy.imports[SymbolImportPermission{Mode: imported.Mode, Provider: imported.Provider}] {
				failure.DeniedImports = append(failure.DeniedImports, DeniedSymbolImport{Import: imported, Requirement: cloneArchiveRequirement(requirement), DynamicResolution: contract})
				continue
			}
			result.Resolved = append(result.Resolved, ResolvedArtifactSymbol{Symbol: requirement.Symbol, Mode: imported.Mode, Provider: imported.Provider, RequiredVersions: imported.RequiredVersions, DynamicResolution: contract})
		}
	}
	if len(failure.Missing) > 0 || len(failure.DeniedImports) > 0 {
		return ArtifactSymbolResolution{}, failure
	}
	return result, nil
}

// cloneArchiveRequirement keeps reusable deferred metadata independent of the
// selection's unresolved view and later consumers' edits.
// Rules: rules/compiler/linking.md — §§22,64.
func cloneArchiveRequirement(requirement ArchiveRequirement) ArchiveRequirement {
	requirement.ReferencedBy = append([]LinkUnitIdentity(nil), requirement.ReferencedBy...)
	requirement.Candidates = append([]LinkUnitIdentity(nil), requirement.Candidates...)
	return requirement
}

// archiveSymbolDescription reports canonical native or qualified foreign
// identity without restarting source lookup or applying object decoration.
// Rules: rules/compiler/linking.md — §§8,11,18,64.
func archiveSymbolDescription(symbol ArchiveSymbol) string {
	if symbol.Native.Valid() {
		return symbol.Native.String()
	}
	return fmt.Sprintf("foreign %q from %q", symbol.ForeignName, symbol.ForeignProvider)
}
