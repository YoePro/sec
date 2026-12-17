package semantic

import (
	"fmt"
	"reflect"
	"strings"

	"sec/internal/sema"
)

// ContractOrigin retains the nominal declaration and its local source ordinal,
// separately from the legacy effective position in ContractFact.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§9,12;
// rules/types/contracts.md — §13.1.
type ContractOrigin struct {
	Type             TypeID
	DeclarationIndex int
	Source           Location
}

// installNamedContractOrigins attaches canonical declaration IDs after interning
// the complete base chain; inherited clauses retain their original owner.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§9–12.
func (b *builder) installNamedContractOrigins(source sema.Type, id TypeID) {
	// Decimal Scale clauses have their separate fixed-scale metadata rather
	// than ContractFacts. Their complete provenance transport remains with the
	// decimal predicate plan; do not attach a partial ordinal bundle here.
	if source.Kind == sema.DecimalType {
		return
	}
	typ := &b.module.Types.types[id-1]
	base, _ := b.module.Types.Lookup(typ.Base)
	inherited := 0
	if base.Kind == TypeNamed {
		inherited = len(base.Contracts)
	}
	for index := range typ.Contracts {
		if index < inherited {
			if base.Contracts[index].Origin != nil {
				origin := *base.Contracts[index].Origin
				typ.Contracts[index].Origin = &origin
			}
			continue
		}
		origin, ok := sema.ResolvedContractOriginOf(source, index)
		if ok {
			typ.Contracts[index].Origin = &ContractOrigin{Type: id, DeclarationIndex: origin.DeclarationIndex, Source: location(origin.Source)}
		}
	}
}

// verifyNamedContractOrigins checks complete optional provenance bundles against
// nominal ancestry. Legacy facts without the bundle retain their old meaning;
// source positions are structural evidence, not authenticated source content.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§9,12,23;
// rules/compiler/semantic_ir.md — §106.
func verifyNamedContractOrigins(table *TypeTable, id TypeID, typ Type) error {
	present := false
	for _, fact := range typ.Contracts {
		present = present || fact.Origin != nil
	}
	if !present {
		return nil
	}
	if typ.Kind != TypeNamed {
		return fmt.Errorf("contract origins on non-nominal type !%d", id)
	}
	base, _ := table.Lookup(typ.Base)
	inherited := 0
	if base.Kind == TypeNamed {
		inherited = len(base.Contracts)
	}
	if len(typ.Contracts) < inherited {
		return fmt.Errorf("contract origins on !%d truncate inherited conditions", id)
	}
	for index, fact := range typ.Contracts {
		origin := fact.Origin
		if origin == nil || origin.Source.Line < 0 || origin.Source.Column < 0 {
			return fmt.Errorf("!%[2]d violates contract provenance: invalid %[1]s origin at effective index %[3]d", fact.Kind, id, index)
		}
		if fact.DeclarationIndex != index {
			return fmt.Errorf("invalid effective %s contract index on !%d", fact.Kind, id)
		}
		if index < inherited {
			if !reflect.DeepEqual(fact, base.Contracts[index]) {
				return fmt.Errorf("changed inherited %s contract origin/content on !%d", fact.Kind, id)
			}
		} else if origin.Type != id || origin.DeclarationIndex != index-inherited {
			return fmt.Errorf("invalid local %s contract origin on !%d at effective index %d", fact.Kind, id, index)
		}
	}
	return nil
}

// formatContractOrigins displays optional provenance without changing the
// established effective-contract diagnostic notation.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§9,12.
func formatContractOrigins(facts []ContractFact) string {
	var parts []string
	for _, fact := range facts {
		if fact.Origin != nil {
			parts = append(parts, fmt.Sprintf("!%d#%d", fact.Origin.Type, fact.Origin.DeclarationIndex))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " contract-origins=[" + strings.Join(parts, "; ") + "]"
}
