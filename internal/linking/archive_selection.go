package linking

import (
	"fmt"
	"sort"
)

// ArchiveSymbol keeps canonical native identity distinct from qualified foreign
// linkage identity. Exactly one form is present; a foreign provider is supplied
// by the dependency resolver, never inferred from archive/search-path order.
// Rules: rules/compiler/linking.md — §§8,11,18-19,26-28,32.
type ArchiveSymbol struct {
	Native                       BinarySymbolIdentity
	ForeignProvider, ForeignName string
}

// LinkUnitIdentity and StaticArchiveIdentity identify build artifacts, not Sec
// modules or source declarations. Their canonical values come from the owner.
// Rules: rules/compiler/linking.md — §§15,26.
type LinkUnitIdentity string
type StaticArchiveIdentity string

// ArchiveLinkUnit contains the definitions and reachable references already
// resolved by the semantic/object metadata producers. This service does not
// parse objects or restart source name resolution. Native definitions default
// to non-coalescible; only explicit canonical identity/ABI contracts authorize
// coalescing, never weak/link-once spelling. Linkage retains explicit category
// facts for definitions/references; absent facts remain unresolved rather than
// defaulting to Private or inferring export/import permission.
// Rules: rules/compiler/linking.md — §§13-14,18,23-25,26-27.
type ArchiveLinkUnit struct {
	ID                      LinkUnitIdentity
	Definitions, References []ArchiveSymbol
	Coalescing              map[BinarySymbolIdentity]NativeCoalescing
	Linkage                 map[ArchiveSymbol]BinaryLinkageCategory
}

type StaticArchive struct {
	ID      StaticArchiveIdentity
	Members []ArchiveLinkUnit
}

// ArchiveSelectionRequest separates selected inputs, lazy archive members,
// canonical roots and symbols already provided by resolved external inputs.
// A missing provider remains unresolved; output-kind policy decides its legality.
// Rules: rules/compiler/linking.md — §§20,26-28.
type ArchiveSelectionRequest struct {
	Roots     []ArchiveSymbol
	Inputs    []ArchiveLinkUnit
	Archives  []StaticArchive
	Available []ArchiveSymbol
}

// ArchiveRequirement retains all root and selected-unit causes, without picking
// a cause according to discovery order. Candidates are lazy archive providers
// only for requirements still unresolved after extraction. Multiple candidates
// require explicit provider/coalescing resolution, not a first-archive winner.
// Rules: rules/compiler/linking.md — §§18,23-24,26-28,64.
type ArchiveRequirement struct {
	Symbol       ArchiveSymbol
	Root         bool
	ReferencedBy []LinkUnitIdentity
	Candidates   []LinkUnitIdentity
}

type SelectedArchiveMember struct {
	Archive StaticArchiveIdentity
	Unit    ArchiveLinkUnit
}

// ArchiveSelection is a detached, canonically ordered fixed-point result.
// Requirements retain provenance; Unresolved does not imply a final executable
// error or grant permission to ignore it for any particular output kind.
// Rules: rules/compiler/linking.md — §§20-21,26-28,64.
type ArchiveSelection struct {
	Members                  []SelectedArchiveMember
	Requirements, Unresolved []ArchiveRequirement
}

// SelectArchiveMembers computes the canonical dependency closure of current
// roots and selected inputs. Selecting a member introduces its definitions and
// references; a worklist continues until no uniquely resolved member is needed.
// Unused members are never expanded. Ambiguous providers are retained rather
// than chosen by archive/input order. Coalescing/provider selection, linker
// groups/rescans, and output-kind resolution policy remain separate owners.
// Duplicate included native definitions return all provider conflicts together.
// Rules: rules/compiler/linking.md — §§18-24,26-28.
func SelectArchiveMembers(request ArchiveSelectionRequest) (ArchiveSelection, error) {
	members := map[LinkUnitIdentity]SelectedArchiveMember{}
	providers := map[ArchiveSymbol][]LinkUnitIdentity{}
	seenUnits := map[LinkUnitIdentity]bool{}
	validateUnit := func(unit ArchiveLinkUnit) error {
		if unit.ID == "" || seenUnits[unit.ID] {
			return fmt.Errorf("empty or duplicate link unit identity %q", unit.ID)
		}
		seenUnits[unit.ID] = true
		definitions := map[ArchiveSymbol]bool{}
		for _, symbol := range unit.Definitions {
			if !validArchiveSymbol(symbol) || definitions[symbol] {
				return fmt.Errorf("invalid or duplicate symbol definition in link unit %q", unit.ID)
			}
			definitions[symbol] = true
		}
		if err := validateArchiveCoalescing(unit); err != nil {
			return err
		}
		for _, symbol := range unit.References {
			if !validArchiveSymbol(symbol) {
				return fmt.Errorf("invalid symbol reference in link unit %q", unit.ID)
			}
		}
		return validateArchiveLinkage(unit)
	}
	for _, unit := range request.Inputs {
		if err := validateUnit(unit); err != nil {
			return ArchiveSelection{}, err
		}
	}
	seenArchives := map[StaticArchiveIdentity]bool{}
	for _, archive := range request.Archives {
		if archive.ID == "" || seenArchives[archive.ID] {
			return ArchiveSelection{}, fmt.Errorf("empty or duplicate static archive identity %q", archive.ID)
		}
		seenArchives[archive.ID] = true
		for _, unit := range archive.Members {
			if err := validateUnit(unit); err != nil {
				return ArchiveSelection{}, err
			}
			members[unit.ID] = SelectedArchiveMember{Archive: archive.ID, Unit: unit}
			for _, symbol := range unit.Definitions {
				providers[symbol] = append(providers[symbol], unit.ID)
			}
		}
	}
	available := map[ArchiveSymbol]bool{}
	for _, symbol := range request.Available {
		if !validArchiveSymbol(symbol) {
			return ArchiveSelection{}, fmt.Errorf("invalid already-provided symbol")
		}
		available[symbol] = true
	}
	requirements := map[ArchiveSymbol]*ArchiveRequirement{}
	var pending []ArchiveSymbol
	require := func(symbol ArchiveSymbol, root bool, source LinkUnitIdentity) {
		requirement := requirements[symbol]
		if requirement == nil {
			requirement = &ArchiveRequirement{Symbol: symbol}
			requirements[symbol] = requirement
			pending = append(pending, symbol)
		}
		requirement.Root = requirement.Root || root
		if source != "" {
			requirement.ReferencedBy = append(requirement.ReferencedBy, source)
		}
	}
	for _, symbol := range request.Roots {
		if !validArchiveSymbol(symbol) {
			return ArchiveSelection{}, fmt.Errorf("invalid root symbol")
		}
		require(symbol, true, "")
	}
	for _, unit := range request.Inputs {
		for _, symbol := range unit.Definitions {
			available[symbol] = true
		}
		for _, symbol := range unit.References {
			require(symbol, false, unit.ID)
		}
	}
	selected := map[LinkUnitIdentity]bool{}
	for next := 0; next < len(pending); next++ {
		symbol := pending[next]
		if available[symbol] || len(providers[symbol]) != 1 {
			continue
		}
		id := providers[symbol][0]
		if selected[id] {
			continue
		}
		selected[id] = true
		unit := members[id].Unit
		for _, provided := range unit.Definitions {
			available[provided] = true
		}
		for _, reference := range unit.References {
			require(reference, false, id)
		}
	}
	result := ArchiveSelection{}
	ids := make([]LinkUnitIdentity, 0, len(selected))
	for id := range selected {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		member := members[id]
		member.Unit.Definitions = canonicalArchiveSymbols(member.Unit.Definitions)
		member.Unit.References = canonicalArchiveSymbols(member.Unit.References)
		member.Unit.Coalescing = cloneArchiveCoalescing(member.Unit.Coalescing)
		member.Unit.Linkage = cloneArchiveLinkage(member.Unit.Linkage)
		result.Members = append(result.Members, member)
	}
	symbols := make([]ArchiveSymbol, 0, len(requirements))
	for symbol := range requirements {
		symbols = append(symbols, symbol)
	}
	symbols = canonicalArchiveSymbols(symbols)
	for _, symbol := range symbols {
		requirement := *requirements[symbol]
		sort.Slice(requirement.ReferencedBy, func(i, j int) bool { return requirement.ReferencedBy[i] < requirement.ReferencedBy[j] })
		sources := requirement.ReferencedBy[:0]
		for _, source := range requirement.ReferencedBy {
			if len(sources) == 0 || sources[len(sources)-1] != source {
				sources = append(sources, source)
			}
		}
		requirement.ReferencedBy = sources
		if !available[symbol] {
			requirement.Candidates = append([]LinkUnitIdentity(nil), providers[symbol]...)
			sort.Slice(requirement.Candidates, func(i, j int) bool { return requirement.Candidates[i] < requirement.Candidates[j] })
			unresolved := requirement
			unresolved.ReferencedBy = append([]LinkUnitIdentity(nil), requirement.ReferencedBy...)
			unresolved.Candidates = append([]LinkUnitIdentity(nil), requirement.Candidates...)
			result.Unresolved = append(result.Unresolved, unresolved)
		}
		result.Requirements = append(result.Requirements, requirement)
	}
	// linking.md section 23: selection never turns duplicate included native
	// definitions into a first-provider winner. Lazy unselected members are
	// absent; coalescing needs separate explicit proof, not archive order.
	var definitions []NativeDefinition
	for _, unit := range request.Inputs {
		for _, symbol := range unit.Definitions {
			if symbol.Native.Valid() {
				definitions = append(definitions, NativeDefinition{Symbol: symbol.Native, Unit: unit.ID, Coalescing: unit.Coalescing[symbol.Native]})
			}
		}
	}
	for _, member := range result.Members {
		for _, symbol := range member.Unit.Definitions {
			if symbol.Native.Valid() {
				definitions = append(definitions, NativeDefinition{Symbol: symbol.Native, Unit: member.Unit.ID, Archive: member.Archive, Coalescing: member.Unit.Coalescing[symbol.Native]})
			}
		}
	}
	if err := ValidateNativeDefinitions(definitions); err != nil {
		return ArchiveSelection{}, err
	}
	return result, nil
}

// validArchiveSymbol requires canonical native identity or dependency-qualified
// foreign linkage, without accepting source spelling as native identity.
// Rules: rules/compiler/linking.md — §§8,11,18-19,32.
func validArchiveSymbol(symbol ArchiveSymbol) bool {
	if symbol.Native.Valid() {
		return symbol.ForeignProvider == "" && symbol.ForeignName == ""
	}
	return symbol.Native == (BinarySymbolIdentity{}) && symbol.ForeignProvider != "" && symbol.ForeignName != ""
}

// canonicalArchiveSymbols snapshots, orders and deduplicates symbol sets without
// changing canonical identity or imposing library-order precedence.
// Rules: rules/compiler/linking.md — §§18-19,26-28.
func canonicalArchiveSymbols(symbols []ArchiveSymbol) []ArchiveSymbol {
	result := append([]ArchiveSymbol(nil), symbols...)
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Native.String() != b.Native.String() {
			return a.Native.String() < b.Native.String()
		}
		if a.ForeignProvider != b.ForeignProvider {
			return a.ForeignProvider < b.ForeignProvider
		}
		return a.ForeignName < b.ForeignName
	})
	unique := result[:0]
	for _, symbol := range result {
		if len(unique) == 0 || unique[len(unique)-1] != symbol {
			unique = append(unique, symbol)
		}
	}
	return unique
}
