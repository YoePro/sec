package linking

import "fmt"

// BinaryLinkageCategory distinguishes binary roles independently of Sec source
// visibility, physical symbol encoding, import resolution and root retention.
// The zero value means no resolved category; producers supply explicit facts.
// Rules: rules/compiler/linking.md — §§8,12-14,36.
type BinaryLinkageCategory string

const (
	LinkagePrivate           BinaryLinkageCategory = "Private"
	LinkageNativeInternal    BinaryLinkageCategory = "NativeInternal"
	LinkageNativeLinkable    BinaryLinkageCategory = "NativeLinkable"
	LinkageForeignImport     BinaryLinkageCategory = "ForeignImport"
	LinkageGeneratedEntry    BinaryLinkageCategory = "GeneratedEntry"
	LinkageGeneratedRuntime  BinaryLinkageCategory = "GeneratedRuntime"
	LinkageGeneratedCallback BinaryLinkageCategory = "GeneratedCallback"
	LinkagePlatformRequired  BinaryLinkageCategory = "PlatformRequired"
)

// validBinaryLinkageCategory recognizes only explicit canonical binary roles.
// Source public/private spelling, weak linkage and encoded symbol names are not
// alternate ways to supply or infer a resolved linkage category.
// Rules: rules/compiler/linking.md — §§13-14,25,36.
func validBinaryLinkageCategory(category BinaryLinkageCategory) bool {
	switch category {
	case LinkagePrivate, LinkageNativeInternal, LinkageNativeLinkable,
		LinkageForeignImport, LinkageGeneratedEntry, LinkageGeneratedRuntime,
		LinkageGeneratedCallback, LinkagePlatformRequired:
		return true
	}
	return false
}

// validateArchiveLinkage ties each supplied category to a real canonical
// definition or reference in its owning unit. Missing facts remain unknown;
// this validates metadata without deriving producer classifications, export
// permission, target visibility flags, native coalescing or retention roots.
// Rules: rules/compiler/linking.md — §§13-14,18,24-27,36.
func validateArchiveLinkage(unit ArchiveLinkUnit) error {
	present := make(map[ArchiveSymbol]bool, len(unit.Definitions)+len(unit.References))
	for _, symbol := range unit.Definitions {
		present[symbol] = true
	}
	for _, symbol := range unit.References {
		present[symbol] = true
	}
	keys := make([]ArchiveSymbol, 0, len(unit.Linkage))
	for symbol := range unit.Linkage {
		keys = append(keys, symbol)
	}
	for _, symbol := range canonicalArchiveSymbols(keys) {
		if !validArchiveSymbol(symbol) || !present[symbol] {
			return fmt.Errorf("linkage metadata names an absent or invalid symbol in link unit %q", unit.ID)
		}
		if !validBinaryLinkageCategory(unit.Linkage[symbol]) {
			return fmt.Errorf("unresolved or unknown binary linkage category %q for %s in link unit %q", unit.Linkage[symbol], archiveSymbolDescription(symbol), unit.ID)
		}
	}
	return nil
}

// cloneArchiveLinkage snapshots explicit linkage metadata so output consumers
// cannot change producer facts or subsequent archive-selection results.
// Rules: rules/compiler/linking.md — §§14,26-27.
func cloneArchiveLinkage(source map[ArchiveSymbol]BinaryLinkageCategory) map[ArchiveSymbol]BinaryLinkageCategory {
	if source == nil {
		return nil
	}
	result := make(map[ArchiveSymbol]BinaryLinkageCategory, len(source))
	for symbol, category := range source {
		result[symbol] = category
	}
	return result
}
