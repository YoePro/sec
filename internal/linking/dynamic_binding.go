package linking

import (
	"fmt"
	"sort"
)

type DynamicResolutionIdentity string
type DynamicResolutionKind string

const (
	LoaderSymbolLookup  DynamicResolutionKind = "loader-lookup"
	SymbolInterposition DynamicResolutionKind = "interposition"
)

// DynamicResolutionContract is an environment-owned interpretation of a logical
// foreign/platform provider route. Provider names that route; EligibleProviders
// retains its admissible provider identities, not a first-provider preference.
// Model and Origin identify the target symbol model and qualifying owner rule.
// A contract represents permitted lookup semantics, not import permission or a
// claim that a specific provider won at runtime. It grants no source syntax.
// Rules: rules/compiler/linking.md — §§4,11,20,30-33,49,63.
type DynamicResolutionContract struct {
	ID                DynamicResolutionIdentity
	Environment       string
	Mode              SymbolResolutionMode
	Provider          string
	Kind              DynamicResolutionKind
	Model             string
	Origin            string
	EligibleProviders []NativeProviderIdentity
}

// freezeDynamicResolutionContracts validates exact environment/route contracts
// and snapshots provider sets without inferring loader or interposition behavior
// from a host, filename, import declaration or provider registration order.
// Conflicting contracts need an owning resolution rule, never last-wins merging.
// Rules: rules/compiler/linking.md — §§4,20,32,49,59,63.
func freezeDynamicResolutionContracts(environment string, contracts []DynamicResolutionContract) (map[SymbolImportPermission]DynamicResolutionContract, error) {
	frozen := map[SymbolImportPermission]DynamicResolutionContract{}
	identities := map[DynamicResolutionIdentity]bool{}
	for _, contract := range contracts {
		if contract.ID == "" || contract.Environment != environment || contract.Provider == "" || contract.Model == "" || contract.Origin == "" || len(contract.EligibleProviders) == 0 || (contract.Mode != DynamicImport && contract.Mode != PlatformProvided) || (contract.Kind != LoaderSymbolLookup && contract.Kind != SymbolInterposition) {
			return nil, fmt.Errorf("dynamic resolution requires an explicit scoped identity, route, kind, symbol model, owner and eligible providers")
		}
		route := SymbolImportPermission{Mode: contract.Mode, Provider: contract.Provider}
		if _, duplicate := frozen[route]; duplicate || identities[contract.ID] {
			return nil, fmt.Errorf("duplicate or conflicting dynamic resolution contract %q", contract.ID)
		}
		contract = cloneDynamicResolutionContract(contract)
		sort.Slice(contract.EligibleProviders, func(i, j int) bool { return contract.EligibleProviders[i] < contract.EligibleProviders[j] })
		providers := contract.EligibleProviders[:0]
		for _, provider := range contract.EligibleProviders {
			if provider == "" {
				return nil, fmt.Errorf("dynamic resolution contract %q has an unresolved eligible provider", contract.ID)
			}
			if len(providers) == 0 || providers[len(providers)-1] != provider {
				providers = append(providers, provider)
			}
		}
		contract.EligibleProviders = providers
		frozen[route], identities[contract.ID] = contract, true
	}
	return frozen, nil
}

// cloneDynamicResolutionContract detaches reusable policy and diagnostic facts.
// Rules: rules/compiler/linking.md — §§32,49,63,65.
func cloneDynamicResolutionContract(contract DynamicResolutionContract) DynamicResolutionContract {
	contract.EligibleProviders = append([]NativeProviderIdentity(nil), contract.EligibleProviders...)
	return contract
}
