package sema

import (
	"math"
	"math/big"
	"strings"
)

// ContractDomainRelation compares the values a source type admits, after the
// conversion's successful intrinsic mapping, with those the target admits.
// Rules: rules/analysis/pitfall_analysis.md — § 76(3).
type ContractDomainRelation string

const (
	ContractDomainUnknown  ContractDomainRelation = "unknown"
	ContractDomainSubset   ContractDomainRelation = "subset"
	ContractDomainOverlap  ContractDomainRelation = "partial-overlap"
	ContractDomainDisjoint ContractDomainRelation = "disjoint"
)

// contractDomain is the set of values a scalar type admits. Each part admits at
// least every value of the type, so an empty intersection of two domains is a
// proof; exact says that it admits no other value either.
// Rules: rules/analysis/pitfall_analysis.md — §§ 76(2)-(4).
type contractDomain struct {
	carrier Type
	// contracts are the decidable contracts, each able to test one value.
	contracts []Contract
	// values lists the members when a membership contract names them.
	values []DefaultConstant
	listed bool
	// low and high bound a numeric domain; nil is an open side.
	low, high *big.Rat
	highOpen  bool
	// An integer domain holds the values equal to rest modulo step.
	step, rest *big.Int
	exact      bool
}

// contractDomainOf reads a type's domain from its resolved contracts alone. A
// contract this analysis cannot decide leaves the domain larger than the type.
// Rules: rules/analysis/pitfall_analysis.md — §§ 76(2), 76(4).
func (a *Analyzer) contractDomainOf(typ Type) (contractDomain, bool) {
	domain := contractDomain{carrier: a.namedRepresentation(typ), step: big.NewInt(1), rest: new(big.Int), exact: true}
	carrier := domain.carrier
	integer := isIntegerType(carrier)
	switch {
	case hasUnitSemantics(typ) || hasUnitSemantics(carrier) || !typ.Dimension.IsZero():
		return domain, false
	case integer:
		if carrier.MinInteger == nil || carrier.MaxInteger == nil {
			return domain, false
		}
		domain.low, domain.high = new(big.Rat).SetInt(carrier.MinInteger), new(big.Rat).SetInt(carrier.MaxInteger)
	case carrier.Kind != FloatType && carrier.Kind != DecimalType && carrier.Kind != StringType && carrier.Kind != EnumType && !payloadlessUnion(carrier):
		return domain, false
	}
	for _, contract := range typ.Contracts {
		decidable := false
		switch c := contract.(type) {
		case RangeContract:
			if c, decidable = a.decidableRange(c, carrier); decidable {
				contract = c
				domain.narrow(c)
			}
		case MembershipContract:
			if c, decidable = a.decidableMembership(c, carrier); decidable {
				contract = c
				if !domain.listed {
					domain.values, domain.listed = c.Values, true
				}
			}
		case MultipleOfContract:
			if decidable = integer && c.Value != nil && c.Value.Sign() != 0; decidable {
				decidable = domain.congruent(new(big.Int).Abs(c.Value), new(big.Int))
			}
		case MarkerContract:
			switch {
			case integer && (c.Name == "odd" || c.Name == "even"):
				rest := new(big.Int)
				if c.Name == "odd" {
					rest.SetInt64(1)
				}
				decidable = domain.congruent(big.NewInt(2), rest)
			case carrier.Kind == StringType:
				decidable = c.Name == "notEmpty"
			}
		case LengthContract:
			decidable = carrier.Kind == StringType && c.Value != nil
		}
		if !decidable {
			domain.exact = false
			continue
		}
		domain.contracts = append(domain.contracts, contract)
	}
	if domain.listed {
		admitted := make([]DefaultConstant, 0, len(domain.values))
		for _, value := range domain.values {
			if domain.admits(value) {
				admitted = append(admitted, value)
			}
		}
		domain.values = admitted
	}
	return domain, true
}

// decidableRange is a range whose bounds are known, in the carrier's own
// format: two bounds that differ may be the same binary float.
// Rules: rules/types/contracts.md — §§ 4, 6(2).
func (a *Analyzer) decidableRange(contract RangeContract, carrier Type) (RangeContract, bool) {
	if isIntegerType(carrier) {
		if contract.Min == nil && contract.MinLexeme != "" || contract.Max == nil && contract.MaxLexeme != "" {
			return contract, false
		}
		contract.ExactMin, contract.ExactMax = nil, nil
		if contract.Min != nil {
			contract.ExactMin = new(big.Rat).SetInt(contract.Min)
		}
		if contract.Max != nil {
			contract.ExactMax = new(big.Rat).SetInt(contract.Max)
		}
		return contract, true
	}
	if !isNumericType(carrier) || contract.ExactMin == nil && contract.MinLexeme != "" || contract.ExactMax == nil && contract.MaxLexeme != "" {
		return contract, false
	}
	for _, bound := range []**big.Rat{&contract.ExactMin, &contract.ExactMax} {
		if *bound == nil {
			continue
		}
		rounded, ok := a.carrierValue(*bound, carrier)
		if !ok {
			return contract, false
		}
		*bound = rounded
	}
	return contract, true
}

// decidableMembership is a list whose values have a static equality here.
// Rules: rules/types/contracts.md — §§ 5, 6(2).
func (a *Analyzer) decidableMembership(contract MembershipContract, carrier Type) (MembershipContract, bool) {
	if contract.Pending || len(contract.Values) == 0 {
		return contract, false
	}
	values := make([]DefaultConstant, len(contract.Values))
	for index, value := range contract.Values {
		if value.Aggregate != nil {
			return contract, false
		}
		if isNumericType(carrier) {
			exact := value.Exact
			if value.Integer != nil {
				exact = new(big.Rat).SetInt(value.Integer)
			}
			if exact == nil {
				return contract, false
			}
			if isIntegerType(carrier) {
				if value.Integer == nil {
					return contract, false
				}
			} else if rounded, ok := a.carrierValue(exact, carrier); ok {
				value.Integer, value.Exact = nil, rounded
			} else {
				return contract, false
			}
		}
		values[index] = value
	}
	contract.Values = values
	return contract, true
}

// carrierValue is an exact value as its carrier stores it.
// Rules: rules/types/contracts.md — § 6(2).
func (a *Analyzer) carrierValue(value *big.Rat, carrier Type) (*big.Rat, bool) {
	if carrier.Kind != FloatType {
		return value, true
	}
	var stored float64
	switch bits := a.ScalarPlanWidthBits(); {
	case carrier.Name == "float32" || carrier.Name != "float64" && bits == 32:
		narrow, _ := value.Float32()
		stored = float64(narrow)
	case carrier.Name == "float64" || bits == 64:
		stored, _ = value.Float64()
	default:
		return nil, false
	}
	if math.IsInf(stored, 0) {
		return nil, false
	}
	return new(big.Rat).SetFloat64(stored), true
}

// narrow intersects the bounds with a range.
// Rules: rules/types/contracts.md — § 4.
func (d *contractDomain) narrow(contract RangeContract) {
	if contract.ExactMin != nil && (d.low == nil || contract.ExactMin.Cmp(d.low) > 0) {
		d.low = contract.ExactMin
	}
	if contract.ExactMax == nil {
		return
	}
	order := -1
	if d.high != nil {
		order = contract.ExactMax.Cmp(d.high)
	}
	if order < 0 {
		d.high, d.highOpen = contract.ExactMax, contract.Exclusive
	} else if order == 0 {
		d.highOpen = d.highOpen || contract.Exclusive
	}
}

// congruent intersects an integer domain with the values equal to rest modulo
// step. Two conditions that exclude each other leave the domain as it is.
// Rules: rules/types/contracts.md — §§ 7, 8.
func (d *contractDomain) congruent(step, rest *big.Int) bool {
	value, both, possible := commonResidue(d.step, d.rest, step, rest)
	if possible {
		d.step, d.rest = both, value
	}
	return possible
}

// commonResidue solves x = restA (mod stepA) and x = restB (mod stepB).
// Rules: rules/analysis/pitfall_analysis.md — § 76(4).
func commonResidue(stepA, restA, stepB, restB *big.Int) (rest, step *big.Int, possible bool) {
	inverse := new(big.Int)
	shared := new(big.Int).GCD(inverse, nil, stepA, stepB)
	distance := new(big.Int).Sub(restB, restA)
	if new(big.Int).Mod(distance, shared).Sign() != 0 {
		return nil, nil, false
	}
	step = new(big.Int).Mul(stepA, new(big.Int).Div(stepB, shared))
	rest = distance.Div(distance, shared)
	rest.Mul(rest, inverse).Mul(rest, stepA).Add(rest, restA)
	return rest.Mod(rest, step), step, true
}

// admits tests one value against the decidable contracts and the carrier.
// Rules: rules/types/contracts.md — §§ 4–9, 12.
func (d contractDomain) admits(value DefaultConstant) bool {
	if value.Integer != nil && isIntegerType(d.carrier) && (value.Integer.Cmp(d.carrier.MinInteger) < 0 || value.Integer.Cmp(d.carrier.MaxInteger) > 0) {
		return false
	}
	typ := d.carrier
	for _, contract := range d.contracts {
		typ.Contracts = []Contract{contract}
		if !defaultConstantSatisfies(typ, value) {
			return false
		}
	}
	return true
}

// endpoints are the first and last integers of an unlisted integer domain.
// Rules: rules/analysis/pitfall_analysis.md — § 76(2), endpoint inclusivity.
func (d contractDomain) endpoints() (first, last *big.Int, occupied bool) {
	// Integer bounds are whole numbers.
	first, last = new(big.Int).Set(d.low.Num()), new(big.Int).Set(d.high.Num())
	if d.highOpen {
		last.Sub(last, big.NewInt(1))
	}
	up := new(big.Int).Sub(d.rest, first)
	first.Add(first, up.Mod(up, d.step))
	down := new(big.Int).Sub(last, d.rest)
	last.Sub(last, down.Mod(down, d.step))
	return first, last, first.Cmp(last) <= 0
}

// relateContractDomains compares the image of source with target. Only a
// mapping that keeps the value is supported: an integer into an integer or a
// decimal, or the same carrier. A source without a value in the target's
// carrier fails intrinsically, which is not a statement about contracts.
// Rules: rules/analysis/pitfall_analysis.md — §§ 76(2)-(4).
func (a *Analyzer) relateContractDomains(source, target Type) ContractDomainRelation {
	from, known := a.contractDomainOf(source)
	to, supported := a.contractDomainOf(target)
	if !known || !supported || len(to.contracts) == 0 {
		return ContractDomainUnknown
	}
	integers := isIntegerType(from.carrier) && isIntegerType(to.carrier)
	if !integers && !sameConcreteType(from.carrier, to.carrier) && (!isIntegerType(from.carrier) || to.carrier.Kind != DecimalType) {
		return ContractDomainUnknown
	}
	if from.listed {
		return relateListedDomain(from, to)
	}
	if integers {
		return relateIntegerDomains(from, to)
	}
	if !isNumericType(from.carrier) {
		return ContractDomainUnknown
	}
	if to.listed {
		for _, value := range to.values {
			exact := value.Exact
			if value.Integer != nil {
				exact = new(big.Rat).SetInt(value.Integer)
			}
			if from.contains(exact) {
				return ContractDomainUnknown
			}
		}
		return disjointUnlessEmpty(from, to)
	}
	if before(from, to) || before(to, from) {
		return disjointUnlessEmpty(from, to)
	}
	return ContractDomainUnknown
}

// disjointUnlessEmpty refuses a proof about a type without any value.
// Rules: rules/analysis/pitfall_analysis.md — § 76(1).
func disjointUnlessEmpty(from, to contractDomain) ContractDomainRelation {
	for _, domain := range []contractDomain{from, to} {
		if domain.listed && len(domain.values) == 0 || !domain.listed && before(domain, domain) {
			return ContractDomainUnknown
		}
	}
	return ContractDomainDisjoint
}

// before reports that every value of left is below every value of right.
// Rules: rules/analysis/pitfall_analysis.md — § 76(2), endpoint inclusivity.
func before(left, right contractDomain) bool {
	if left.high == nil || right.low == nil {
		return false
	}
	order := left.high.Cmp(right.low)
	return order < 0 || order == 0 && left.highOpen
}

// contains tests a value against the bounds of a domain.
// Rules: rules/types/contracts.md — § 4.
func (d contractDomain) contains(value *big.Rat) bool {
	if d.low != nil && value.Cmp(d.low) < 0 {
		return false
	}
	if d.high == nil {
		return true
	}
	order := value.Cmp(d.high)
	return order < 0 || order == 0 && !d.highOpen
}

// relateListedDomain tests each value of a listed source with the target.
// Rules: rules/analysis/pitfall_analysis.md — §§ 76(3)-(4).
func relateListedDomain(from, to contractDomain) ContractDomainRelation {
	representable, accepted := 0, 0
	for _, value := range from.values {
		if value.Integer != nil && isIntegerType(to.carrier) && (value.Integer.Cmp(to.carrier.MinInteger) < 0 || value.Integer.Cmp(to.carrier.MaxInteger) > 0) {
			continue
		}
		representable++
		if to.admits(value) {
			accepted++
		}
	}
	switch {
	case representable == 0:
		return ContractDomainUnknown
	case accepted == 0:
		return ContractDomainDisjoint
	case accepted == representable:
		if to.exact {
			return ContractDomainSubset
		}
	case from.exact && to.exact:
		return ContractDomainOverlap
	}
	return ContractDomainUnknown
}

// relateIntegerDomains compares an unlisted integer source with a target: the
// intersection of two ranges with congruences is again one, so every relation
// is decided exactly.
// Rules: rules/analysis/pitfall_analysis.md — §§ 76(3)-(4).
func relateIntegerDomains(from, to contractDomain) ContractDomainRelation {
	from.narrow(RangeContract{ExactMin: new(big.Rat).SetInt(to.carrier.MinInteger), ExactMax: new(big.Rat).SetInt(to.carrier.MaxInteger)})
	first, last, occupied := from.endpoints()
	if !occupied {
		return ContractDomainUnknown
	}
	size := func(first, last, step *big.Int) *big.Int {
		count := new(big.Int).Sub(last, first)
		return count.Div(count, step).Add(count, big.NewInt(1))
	}
	shared := new(big.Int)
	if to.listed {
		if len(to.values) == 0 {
			return ContractDomainUnknown
		}
		for _, value := range to.values {
			if from.admits(value) && from.contains(new(big.Rat).SetInt(value.Integer)) {
				shared.Add(shared, big.NewInt(1))
			}
		}
	} else {
		if _, _, some := to.endpoints(); !some {
			return ContractDomainUnknown
		}
		both := to
		both.narrow(RangeContract{ExactMin: from.low, ExactMax: from.high, Exclusive: from.highOpen})
		if both.congruent(from.step, from.rest) {
			if low, high, some := both.endpoints(); some {
				shared = size(low, high, both.step)
			}
		}
	}
	switch {
	case shared.Sign() == 0:
		return ContractDomainDisjoint
	case !to.exact:
		return ContractDomainUnknown
	case shared.Cmp(size(first, last, from.step)) == 0:
		return ContractDomainSubset
	case from.exact:
		return ContractDomainOverlap
	}
	return ContractDomainUnknown
}

// describe names the contracts a proof used, for its explanation.
// Rules: rules/analysis/pitfall_analysis.md — § 76(5).
func (d contractDomain) describe() string {
	parts := []string{}
	for _, contract := range d.contracts {
		switch c := contract.(type) {
		case RangeContract:
			separator := ".."
			if c.Exclusive {
				separator = "..<"
			}
			parts = append(parts, "range "+boundText(c.ExactMin, c.MinLexeme)+separator+boundText(c.ExactMax, c.MaxLexeme))
		case MembershipContract:
			listed := []string{}
			for index, value := range c.Values {
				if index == 8 {
					listed = append(listed, "...")
					break
				}
				listed = append(listed, membershipValueText(value))
			}
			parts = append(parts, "in ["+strings.Join(listed, ", ")+"]")
		case MultipleOfContract:
			parts = append(parts, "multipleOf "+c.Value.String())
		case MarkerContract:
			parts = append(parts, c.Name)
		case LengthContract:
			parts = append(parts, c.Name+" "+c.Value.String())
		}
	}
	if len(parts) == 0 {
		return "no contract"
	}
	return strings.Join(parts, " ")
}

// boundText spells a range bound as written, or its value; an open side is empty.
// Rules: rules/types/contracts.md — § 4.
func boundText(bound *big.Rat, lexeme string) string {
	if lexeme != "" || bound == nil {
		return lexeme
	}
	return bound.RatString()
}

// membershipValueText spells one listed value.
// Rules: rules/types/contracts.md — § 5.
func membershipValueText(value DefaultConstant) string {
	switch {
	case value.Nominal.Member != "":
		return value.Nominal.Member
	case value.Lexeme != "":
		return value.Lexeme
	case value.Integer != nil:
		return value.Integer.String()
	case value.Exact != nil:
		return value.Exact.RatString()
	}
	return value.String
}
