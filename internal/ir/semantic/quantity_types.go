package semantic

import (
	"fmt"
	"math/big"
	"sort"
	"strings"

	"sec/internal/sema"
)

// QuantityFacts are the resolved unit facts a quantity type keeps in
// Semantic IR (semantic_ir.md § 20(2)): unit identity, structural factors,
// dimension, categories, Kind, transform, exact scale and offset, origin,
// logarithmic parameters, point/difference role and the conversion policy.
// Rationals are exact "p/q" strings; an absent fact is empty.
//
// Rules: rules/compiler/semantic_ir.md — § 20(2)-(4); rules/types/units.md — §§ 19-22.
type QuantityFacts struct {
	Unit         string
	IdentityKind string
	Named        string   `json:",omitempty"`
	Factors      []string `json:",omitempty"`
	Dimension    []string `json:",omitempty"`
	Categories   []string `json:",omitempty"`
	Kind         string   `json:",omitempty"`
	Transform    string   `json:",omitempty"`
	Scale        string   `json:",omitempty"`
	Offset       string   `json:",omitempty"`
	Origin       string   `json:",omitempty"`
	LogBase      string   `json:",omitempty"`
	LogFactor    string   `json:",omitempty"`
	Reference    string   `json:",omitempty"`
	// ReferenceCanonical, ReferenceDimension and ReferenceKind are the exact
	// linear reference domain of a level (units.md § 22.4(1)-(2)); a ratio
	// without Reference has none.
	ReferenceCanonical string   `json:",omitempty"`
	ReferenceDimension []string `json:",omitempty"`
	ReferenceKind      string   `json:",omitempty"`
	Role               string   `json:",omitempty"`
	ConversionRequired bool     `json:",omitempty"`
	ConversionExact    bool     `json:",omitempty"`
}

// isQuantitySemaType reports a unit-bearing Sema type. A plain structural
// dimensionless result (decimal<s> / decimal<s>: no unit spelling, no
// factors, linear scale 1) is the carrier itself, exactly as Sema's type
// identity treats it, so it is not a separate quantity type.
// Rules: rules/compiler/semantic_ir.md — § 20(1); rules/types/units.md — § 8.
func isQuantitySemaType(t sema.Type) bool {
	return t.Unit != "" || !t.Dimension.IsZero() || t.UnitSemantics.Identity != "" && !plainStructuralDimensionless(t.UnitSemantics)
}

// plainStructuralDimensionless reports the canonical structural <1> with no
// named identity, factor, scale, offset, origin, reference or logarithmic
// transform: a value carrying it is numerically and nominally the carrier.
// Rules: rules/types/units.md — § 8(1)-(4).
func plainStructuralDimensionless(u sema.UnitSemantics) bool {
	return u.Identity == sema.StructuralUnitIdentity && u.Named == "" && len(u.Factors) == 0 &&
		(u.Transform == "" || u.Transform == sema.LinearUnitTransform) &&
		(u.Scale == nil || u.Scale.Cmp(big.NewRat(1, 1)) == 0) && (u.Offset == nil || u.Offset.Sign() == 0) &&
		u.Kind == "" && u.Origin == "" && u.Reference == "" && u.LogBase == nil && u.LogFactor == nil
}

// internQuantityType represents an unnamed unit quantity as a named type over
// its numeric carrier. The identity is the carrier and unit spelling Sema
// compares (same carrier, same unit), so distinct units stay distinct types
// and the facts travel with the type instead of being erased (§ 20(3)-(4)).
// Values change unit only through an explicit conversion plan; carrier
// operations keep the identity exactly as for any named scalar.
//
// Rules: rules/compiler/semantic_ir.md — § 20(1)-(4); rules/types/units.md — § 30.
func (b *builder) internQuantityType(t sema.Type) (TypeID, error) {
	carrier := t
	carrier.Unit, carrier.Dimension, carrier.UnitSemantics = "", sema.Dimension{}, sema.UnitSemantics{}
	if carrier.Name == "" || carrier.Kind == sema.InvalidType {
		return 0, &UnsupportedFeatureError{Feature: "unit quantity without a numeric carrier", Package: b.maxPackage}
	}
	switch carrier.Kind {
	case sema.IntType, sema.UintType, sema.FloatType, sema.DecimalType:
	default:
		return 0, &UnsupportedFeatureError{Feature: "unit quantity over " + carrier.Name, Package: b.maxPackage}
	}
	baseID, err := b.internType(carrier)
	if err != nil {
		return 0, err
	}
	facts := quantityFactsOf(t)
	name := carrier.Name + "<" + facts.Unit + ">"
	identity := "unit::" + name
	return b.module.Types.Intern(Type{Kind: TypeNamed, Name: name, Module: "unit", Identity: identity, Base: baseID, Quantity: facts}), nil
}

// quantityFactsOf copies Sema's resolved unit descriptor into exact,
// deterministically ordered Semantic IR facts.
// Rules: rules/compiler/semantic_ir.md — § 20(2).
func quantityFactsOf(t sema.Type) *QuantityFacts {
	u := t.UnitSemantics
	unit := t.Unit
	if unit == "" {
		unit = "[" + strings.Join(dimensionFacts(t.Dimension), ",") + "]"
	}
	facts := &QuantityFacts{
		Unit:               unit,
		IdentityKind:       string(u.Identity),
		Named:              u.Named,
		Dimension:          dimensionFacts(t.Dimension),
		Kind:               u.Kind,
		Transform:          string(u.Transform),
		Scale:              ratFact(u.Scale),
		Offset:             ratFact(u.Offset),
		Origin:             u.Origin,
		LogBase:            ratFact(u.LogBase),
		LogFactor:          ratFact(u.LogFactor),
		Reference:          u.Reference,
		Role:               string(u.Role),
		ConversionRequired: u.ConversionRequired,
		ConversionExact:    u.ConversionExact,
	}
	if reference := u.LogReference; reference != nil {
		facts.ReferenceCanonical = ratFact(reference.Canonical)
		facts.ReferenceDimension = dimensionFacts(reference.Dimension)
		facts.ReferenceKind = reference.Kind
	}
	for name, power := range u.Factors {
		facts.Factors = append(facts.Factors, fmt.Sprintf("%s^%d", name, power))
	}
	sort.Strings(facts.Factors)
	for category, present := range u.Categories {
		if present {
			facts.Categories = append(facts.Categories, string(category))
		}
	}
	sort.Strings(facts.Categories)
	return facts
}

// dimensionFacts orders the nonzero base-dimension powers.
// Rules: rules/compiler/semantic_ir.md — § 20(2).
func dimensionFacts(d sema.Dimension) []string {
	var out []string
	for name, power := range d.Base {
		if power != 0 {
			out = append(out, fmt.Sprintf("%s^%d", name, power))
		}
	}
	sort.Strings(out)
	return out
}

// ratFact spells an exact rational fact; nil is absent.
// Rules: rules/compiler/semantic_ir.md — § 20(5).
func ratFact(r *big.Rat) string {
	if r == nil {
		return ""
	}
	return r.RatString()
}

// formatQuantityFacts prints the facts of a quantity type for the textual IR.
// Rules: rules/compiler/semantic_ir.md — § 20(2).
func formatQuantityFacts(q *QuantityFacts) string {
	parts := []string{"unit=" + q.Unit}
	add := func(key, value string) {
		if value != "" {
			parts = append(parts, key+"="+value)
		}
	}
	add("identity", q.IdentityKind)
	add("named", q.Named)
	add("factors", strings.Join(q.Factors, "*"))
	add("dimension", strings.Join(q.Dimension, "*"))
	add("categories", strings.Join(q.Categories, ","))
	add("kind", q.Kind)
	add("transform", q.Transform)
	add("scale", q.Scale)
	add("offset", q.Offset)
	add("origin", q.Origin)
	add("log-base", q.LogBase)
	add("log-factor", q.LogFactor)
	add("reference", q.Reference)
	add("reference-canonical", q.ReferenceCanonical)
	add("reference-dimension", strings.Join(q.ReferenceDimension, "*"))
	add("reference-kind", q.ReferenceKind)
	add("role", q.Role)
	return "quantity(" + strings.Join(parts, " ") + ")"
}

// verifyQuantityType checks that a quantity type is a well-formed named type
// over a numeric carrier whose identity is its unit spelling.
//
// Rules: rules/compiler/semantic_ir.md — § 20(2)-(4).
func verifyQuantityType(types *TypeTable, id TypeID, t Type) error {
	if t.Quantity == nil {
		return nil
	}
	if t.Kind != TypeNamed || t.Quantity.Unit == "" {
		return fmt.Errorf("type !%d: quantity facts require a named type with a unit", id)
	}
	base, ok := types.Lookup(t.Base)
	if !ok {
		return fmt.Errorf("type !%d: quantity has no carrier", id)
	}
	switch base.Kind {
	case TypeInt, TypeUint, TypeFloat, TypeDecimal, TypeDecimal128:
	default:
		return fmt.Errorf("type !%d: quantity carrier !%d is not numeric", id, t.Base)
	}
	if want := "unit::" + base.Name + "<" + t.Quantity.Unit + ">"; t.Identity != want {
		return fmt.Errorf("type !%d: quantity identity %q does not match carrier and unit %q", id, t.Identity, want)
	}
	if t.Quantity.Transform == string(sema.AffineUnitTransform) && t.Quantity.Role == "" {
		return fmt.Errorf("type !%d: affine quantity has no point/difference role", id)
	}
	return verifyLogarithmicQuantity(id, t.Quantity)
}

// verifyLogarithmicQuantity requires the exact parameters of a logarithmic
// coordinate: base and factor, and for a declared Reference its positive
// canonical value. Source text alone is no plan identity.
//
// Rules: rules/types/units.md — §§ 22.1(1), 22.4(1)-(2), 40(4).
func verifyLogarithmicQuantity(id TypeID, facts *QuantityFacts) error {
	if facts.Transform != string(sema.LogarithmicUnitTransform) {
		if facts.ReferenceCanonical != "" {
			return fmt.Errorf("type !%d: only a logarithmic quantity has a Reference", id)
		}
		return nil
	}
	base, okBase := parseUnitRational(facts.LogBase)
	factor, okFactor := parseUnitRational(facts.LogFactor)
	if !okBase || base.Sign() <= 0 || base.Cmp(big.NewRat(1, 1)) == 0 || !okFactor || factor.Sign() == 0 {
		return fmt.Errorf("type !%d: logarithmic quantity has base %q and factor %q", id, facts.LogBase, facts.LogFactor)
	}
	reference, okReference := parseUnitRational(facts.ReferenceCanonical)
	if (facts.Reference != "") != okReference || okReference && reference.Sign() <= 0 {
		return fmt.Errorf("type !%d: logarithmic quantity with Reference %q has canonical value %q", id, facts.Reference, facts.ReferenceCanonical)
	}
	return nil
}
