package linking

import (
	"fmt"
	"sort"
	"strings"
)

// NativeDefinition is an included non-coalescible definition. Provider identity
// is an artifact identity, not a source module or encoded object-symbol name.
// Coalescible definitions require their separate explicit identity/ABI proof;
// neither target weak linkage nor source visibility grants that exception here.
// Rules: rules/compiler/linking.md — §§8,15,18-19,23-25.
type NativeDefinition struct {
	Symbol  BinarySymbolIdentity
	Unit    LinkUnitIdentity
	Archive StaticArchiveIdentity
}

// NativeDefinitionConflict retains every included provider for one canonical
// native identity. The symbol and its provider list are in deterministic order.
// Rules: rules/compiler/linking.md — §§19,23,64.
type NativeDefinitionConflict struct {
	Symbol    BinarySymbolIdentity
	Providers []NativeDefinition
}

// NativeDefinitionConflictError carries all conflicts, not just the first
// duplicate encountered. A later driver may attach source/dependency metadata
// to each provider; this service never fabricates locations from symbol text.
// Rules: rules/compiler/linking.md — §§23,64.
type NativeDefinitionConflictError struct {
	Conflicts []NativeDefinitionConflict
}

// Error preserves all conflicting providers in plain-text reports as well as
// the structured payload; no input-order winner or source-name equality exists.
// Rules: rules/compiler/linking.md — §§19,23,64.
func (err *NativeDefinitionConflictError) Error() string {
	var message strings.Builder
	message.WriteString("duplicate non-coalescible native definitions")
	for _, conflict := range err.Conflicts {
		fmt.Fprintf(&message, "; %s:", conflict.Symbol.String())
		for _, provider := range conflict.Providers {
			fmt.Fprintf(&message, " unit %q", provider.Unit)
			if provider.Archive != "" {
				fmt.Fprintf(&message, " (archive %q)", provider.Archive)
			}
		}
	}
	return message.String()
}

// ValidateNativeDefinitions rejects every duplicate non-coalescible canonical
// identity among included inputs. Metadata errors are distinct from definition
// conflicts. Output is detached and sorted, independent of input, archive or
// worker order; ABI compatibility never legalizes an unmarked duplicate.
// Rules: rules/compiler/linking.md — §§18-19,23-25,64.
func ValidateNativeDefinitions(definitions []NativeDefinition) error {
	providers := map[BinarySymbolIdentity][]NativeDefinition{}
	unitArchives := map[LinkUnitIdentity]StaticArchiveIdentity{}
	seen := map[NativeDefinition]bool{}
	for _, definition := range definitions {
		if !definition.Symbol.Valid() || definition.Unit == "" {
			return fmt.Errorf("invalid native definition metadata for unit %q", definition.Unit)
		}
		if archive, exists := unitArchives[definition.Unit]; exists && archive != definition.Archive {
			return fmt.Errorf("link unit %q has conflicting archive identities", definition.Unit)
		}
		unitArchives[definition.Unit] = definition.Archive
		if seen[definition] {
			return fmt.Errorf("repeated native definition record for unit %q", definition.Unit)
		}
		seen[definition] = true
		providers[definition.Symbol] = append(providers[definition.Symbol], definition)
	}
	var symbols []BinarySymbolIdentity
	for symbol, group := range providers {
		if len(group) > 1 {
			symbols = append(symbols, symbol)
		}
	}
	if len(symbols) == 0 {
		return nil
	}
	sort.Slice(symbols, func(i, j int) bool { return symbols[i].String() < symbols[j].String() })
	conflicts := make([]NativeDefinitionConflict, 0, len(symbols))
	for _, symbol := range symbols {
		group := providers[symbol]
		sort.Slice(group, func(i, j int) bool {
			if group[i].Unit != group[j].Unit {
				return group[i].Unit < group[j].Unit
			}
			return group[i].Archive < group[j].Archive
		})
		conflicts = append(conflicts, NativeDefinitionConflict{Symbol: symbol, Providers: group})
	}
	return &NativeDefinitionConflictError{Conflicts: conflicts}
}
