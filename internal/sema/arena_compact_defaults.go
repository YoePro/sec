package sema

import (
	"fmt"
	"math/big"
	"sec/internal/ast"
	"sec/internal/lexer"
)

// CompactArenaDefaultPlan is the canonical default and its finite set of
// Arena creation sites. Array repetition evaluates its element constructor
// afresh, rather than copying one Arena value. Domain IDs identify creation
// sites, as for a constructor executed repeatedly by a source loop.
// Rules: rules/memory/arena.md §131(3)-(4),(15); default_values.md §65B(3).
type CompactArenaDefaultPlan struct {
	Type    Type
	Default DefaultResolution
	Arenas  map[string]ResolvedArenaOperationPlan
	Source  lexer.Token
}

// needsCompactArenaDefault detects an Arena-bearing default with a repetition
// beyond the bounded syntax preview, including inside fields and nested arrays.
// Rules: rules/types/default_values.md §65B(3); P14 §§24-25.
func needsCompactArenaDefault(value DefaultResolution) bool {
	return arenaDefaultContainsUnion(value) || arenaDefaultConstructionCount(value).Cmp(big.NewInt(4096)) > 0
}

// arenaDefaultContainsUnion keeps fresh union payload constructors explicit;
// their compatibility call syntax does not number repeated Arena payload sites.
// Rules: rules/types/default_values.md §33; rules/memory/arena.md §131(3)-(4).
func arenaDefaultContainsUnion(value DefaultResolution) bool {
	if value.Kind == UnionDefault && DefaultResolutionHasArena(value) {
		return true
	}
	if value.ArrayElementDefault != nil && arenaDefaultContainsUnion(*value.ArrayElementDefault) {
		return true
	}
	for _, field := range value.Fields {
		if arenaDefaultContainsUnion(field.Value) {
			return true
		}
	}
	return false
}

// arenaDefaultConstructionCount counts constructor evaluations symbolically,
// including products of individually small nested extents. It never walks the
// bounded compatibility Elements preview, which shares repeated subtrees.
// Rules: rules/memory/arena.md §131(3)-(4); P14 §§24-25.
func arenaDefaultConstructionCount(value DefaultResolution) *big.Int {
	if value.Kind == ArenaDefault {
		return big.NewInt(1)
	}
	count := new(big.Int)
	if value.Payload != nil {
		count.Add(count, arenaDefaultConstructionCount(*value.Payload))
	}
	if value.ArrayElementDefault != nil {
		n, ok := new(big.Int).SetString(value.ArrayLengthDecimal, 10)
		if ok {
			count.Mul(n, arenaDefaultConstructionCount(*value.ArrayElementDefault))
		}
	}
	for _, field := range value.Fields {
		count.Add(count, arenaDefaultConstructionCount(field.Value))
	}
	return count
}

// compactArenaDefaultResolution discards only bounded syntax-preview copies;
// ArrayElementDefault and ArrayLengthDecimal retain the full canonical value.
// Rules: rules/types/default_values.md §65B(3); P14 §§24-26.
func compactArenaDefaultResolution(value DefaultResolution) DefaultResolution {
	if value.Kind == ArrayDefault {
		value.Elements = nil
	}
	if value.Payload != nil {
		child := compactArenaDefaultResolution(*value.Payload)
		value.Payload = &child
	}
	if value.Fields != nil {
		value.Fields = append([]DefaultField(nil), value.Fields...)
		for i := range value.Fields {
			value.Fields[i].Value = compactArenaDefaultResolution(value.Fields[i].Value)
		}
	}
	if value.ArrayElementDefault != nil {
		child := compactArenaDefaultResolution(*value.ArrayElementDefault)
		value.ArrayElementDefault = &child
	}
	return value
}

// defaultExpression preserves ordinary default syntax but records a compact
// semantic recipe when expanding array elements would duplicate resource
// constructors or require O(N) AST nodes. The placeholder is never a user literal.
// Rules: rules/types/default_values.md §§29,65B(3); P14 §§24-26.
func (a *Analyzer) defaultExpression(value DefaultResolution, typ Type, token lexer.Token) ast.Expression {
	if !needsCompactArenaDefault(value) {
		return defaultExpression(value, typ, token)
	}
	var expr ast.Expression = &ast.ArrayLiteral{Token: token}
	if typ.Kind != ArrayType {
		expr = &ast.StructLiteral{Token: token, Type: &ast.TypeReference{Token: token, Name: typ.Name}}
	}
	if a.compactArenaDefaults == nil {
		a.compactArenaDefaults = map[ast.Expression]CompactArenaDefaultPlan{}
	}
	a.compactArenaDefaults[expr] = CompactArenaDefaultPlan{Type: semanticSnapshotType(typ), Default: snapshotArenaElementDefault(compactArenaDefaultResolution(value)), Source: token}
	a.recordCompactArenaDefault(expr)
	return expr
}

// recordCompactArenaDefault resolves creation sites during analysis, once per
// source default. Public queries and builders never allocate frontend identities.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md §§70-76,166.
func (a *Analyzer) recordCompactArenaDefault(expr ast.Expression) (Type, bool) {
	plan, ok := a.compactArenaDefaults[expr]
	if !ok {
		return Type{}, false
	}
	if !a.summaryPass && a.callGraphPathReachable && plan.Arenas == nil {
		plan.Arenas = map[string]ResolvedArenaOperationPlan{}
		key := sourceTokenLocation(plan.Source)
		a.synthesizedArenaOrdinals[key]++
		root := fmt.Sprintf("compact-default#%d", a.synthesizedArenaOrdinals[key])
		var visit func(Type, DefaultResolution, string)
		visit = func(typ Type, value DefaultResolution, path string) {
			if value.Kind == ArenaDefault {
				arena := a.types["Arena"]
				arena.ArenaDomainID = a.newArenaDomainIDWith(plan.Source, "creation", root+path)
				plan.Arenas[path] = a.makeArenaDefaultPlan(plan.Source, arena)
				return
			}
			if value.Kind == ArrayDefault && value.ArrayElementDefault != nil && typ.Element != nil {
				visit(*typ.Element, *value.ArrayElementDefault, path+"/element")
			}
			fields := typ.Fields
			if value.Kind == UnionDefault {
				if variant, ok := unionVariantByName(typ, value.Variant); ok {
					fields = variant.PayloadFields
					if value.Payload != nil && variant.Payload != nil {
						visit(*variant.Payload, *value.Payload, path+"/payload")
					}
				}
			}
			for i, field := range value.Fields {
				for _, declared := range fields {
					if declared.Name == field.Name {
						visit(declared.Type, field.Value, fmt.Sprintf("%s/field%d", path, i))
						break
					}
				}
			}
		}
		visit(plan.Type, plan.Default, "")
		a.compactArenaDefaults[expr] = plan
	}
	a.expressionTypes[expr] = plan.Type
	return plan.Type, true
}

// CompactArenaDefaultPlanOf returns detached, already-resolved default facts.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md §76; MD-136 §6(2).
func (a *Analyzer) CompactArenaDefaultPlanOf(expr ast.Expression) (CompactArenaDefaultPlan, bool) {
	if a == nil {
		return CompactArenaDefaultPlan{}, false
	}
	plan, ok := a.compactArenaDefaults[expr]
	if !ok || plan.Arenas == nil {
		return CompactArenaDefaultPlan{}, false
	}
	plan.Type = semanticSnapshotType(plan.Type)
	plan.Default = snapshotArenaElementDefault(plan.Default)
	arenas := make(map[string]ResolvedArenaOperationPlan, len(plan.Arenas))
	for path, arena := range plan.Arenas {
		arenas[path] = snapshotResolvedArenaOperationPlan(arena)
	}
	plan.Arenas = arenas
	return plan, true
}
