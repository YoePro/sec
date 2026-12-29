package constant

import "math/big"

// maximumExactPowerBits bounds the size of an exact power or root evaluated at
// compile time. A larger one is reported as unresolved, never approximated.
const maximumExactPowerBits = 1 << 20

// maximumEnclosurePrecision bounds the refinement of a certified enclosure.
const maximumEnclosurePrecision = 1 << 14

// Exactness classifies an attempt to evaluate a transcendental expression as
// an exact rational number.
//
// Rules: rules/types/units.md — § 22.5(1)–(2).
type Exactness int

const (
	// ExactRational: the returned rational is the mathematical value.
	ExactRational Exactness = iota
	// Irrational: the mathematical value is proven not to be rational.
	Irrational
	// ExactnessUnresolved: the proof exceeds the compile-time size bound.
	ExactnessUnresolved
)

// RationalLogarithm decides whether log_base(value) is rational and returns
// it exactly. value and base are positive and base is not 1. Powers g^m and
// g^n of one rational g share the prime factors of numerator and denominator,
// so the Euclidean algorithm on the exponents strictly shrinks the numerator;
// the first step that does not proves the logarithm irrational.
//
// Rules: rules/types/units.md — §§ 22.1(2)–(4), 22.5(1)–(2).
func RationalLogarithm(value, base *big.Rat) (*big.Rat, Exactness) {
	one := big.NewRat(1, 1)
	if value.Sign() <= 0 || base.Sign() <= 0 || base.Cmp(one) == 0 {
		return nil, ExactnessUnresolved
	}
	if value.Cmp(one) == 0 {
		return new(big.Rat), ExactRational
	}
	if value.Num().BitLen()+value.Denom().BitLen() > maximumExactPowerBits {
		return nil, ExactnessUnresolved
	}
	sign := int64(1)
	x, b := new(big.Rat).Set(value), new(big.Rat).Set(base)
	if x.Cmp(one) < 0 {
		x.Inv(x)
		sign = -sign
	}
	if b.Cmp(one) < 0 {
		b.Inv(b)
		sign = -sign
	}
	// x = b^(p/q): with x = b^a * r, log_b(x) = a + 1/log_r(b).
	var quotients []int64
	for {
		quotient := int64(0)
		numerator, denominator := new(big.Int).Set(x.Num()), new(big.Int).Set(x.Denom())
		remainder := new(big.Int)
		for {
			next, rest := new(big.Int).QuoRem(numerator, b.Num(), remainder)
			nextDenominator, restDenominator := new(big.Int).QuoRem(denominator, b.Denom(), new(big.Int))
			if rest.Sign() != 0 || restDenominator.Sign() != 0 {
				break
			}
			numerator, denominator = next, nextDenominator
			quotient++
		}
		x = new(big.Rat).SetFrac(numerator, denominator)
		quotients = append(quotients, quotient)
		if x.Cmp(one) == 0 {
			break
		}
		if x.Cmp(one) < 0 || quotient == 0 && len(quotients) > 1 || x.Num().Cmp(b.Num()) >= 0 && len(quotients) > 1 {
			return nil, Irrational
		}
		x, b = b, x
	}
	result := new(big.Rat).SetInt64(quotients[len(quotients)-1])
	for index := len(quotients) - 2; index >= 0; index-- {
		if result.Sign() == 0 {
			return nil, Irrational
		}
		result.Inv(result)
		result.Add(result, new(big.Rat).SetInt64(quotients[index]))
	}
	return result.Mul(result, new(big.Rat).SetInt64(sign)), ExactRational
}

// RationalPower evaluates base^exponent for a positive rational base. In
// lowest terms p/q the power is rational exactly when numerator and
// denominator of the base are perfect q-th powers.
//
// Rules: rules/types/units.md — §§ 22.1(2)–(4), 22.5(1)–(2).
func RationalPower(base, exponent *big.Rat) (*big.Rat, Exactness) {
	one := big.NewRat(1, 1)
	if base.Sign() <= 0 {
		return nil, ExactnessUnresolved
	}
	if exponent.Sign() == 0 || base.Cmp(one) == 0 {
		return one, ExactRational
	}
	numerator, denominator := base.Num(), base.Denom()
	bits := max(numerator.BitLen(), denominator.BitLen())
	if !exponent.IsInt() {
		if !exponent.Denom().IsInt64() || exponent.Denom().Int64() > int64(bits) {
			// 2^q already exceeds the larger part, which is at least 2.
			return nil, Irrational
		}
		degree := int(exponent.Denom().Int64())
		var okNumerator, okDenominator bool
		numerator, okNumerator = perfectRoot(numerator, degree)
		denominator, okDenominator = perfectRoot(denominator, degree)
		if !okNumerator || !okDenominator {
			return nil, Irrational
		}
		bits = max(numerator.BitLen(), denominator.BitLen())
	}
	power := new(big.Int).Abs(exponent.Num())
	if !power.IsInt64() || power.Int64() > maximumExactPowerBits/int64(bits) {
		return nil, ExactnessUnresolved
	}
	result := new(big.Rat).SetFrac(new(big.Int).Exp(numerator, power, nil), new(big.Int).Exp(denominator, power, nil))
	if exponent.Sign() < 0 {
		result.Inv(result)
	}
	return result, ExactRational
}

// perfectRoot returns the exact degree-th root of a positive integer.
//
// Rules: rules/types/units.md — § 22.5(1).
func perfectRoot(value *big.Int, degree int) (*big.Int, bool) {
	low, high := big.NewInt(1), new(big.Int).Lsh(big.NewInt(1), uint(value.BitLen()/degree+1))
	exponent := big.NewInt(int64(degree))
	for low.Cmp(high) <= 0 {
		middle := new(big.Int).Add(low, high)
		middle.Rsh(middle, 1)
		switch new(big.Int).Exp(middle, exponent, nil).Cmp(value) {
		case 0:
			return middle, true
		case -1:
			low = middle.Add(middle, big.NewInt(1))
		default:
			high = middle.Sub(middle, big.NewInt(1))
		}
	}
	return nil, false
}

// Enclosure is a closed rational interval certified to contain one real
// number. Every operation rounds its endpoints outward.
//
// Rules: rules/types/units.md — § 22.5(1)–(2): certified routines, never an
// uncertified host log or exp.
type Enclosure struct{ Low, High *big.Rat }

// NewEnclosure is the exact interval of one rational number.
// Rules: rules/types/units.md — § 22.5(1).
func NewEnclosure(value *big.Rat) Enclosure {
	return Enclosure{Low: new(big.Rat).Set(value), High: new(big.Rat).Set(value)}
}

// outward rounds both endpoints outward to multiples of 2^-precision.
// Rules: rules/types/units.md — § 22.5(2).
func (e Enclosure) outward(precision uint) Enclosure {
	return Enclosure{Low: fixedRat(fixedFloor(e.Low, precision), precision), High: fixedRat(fixedCeil(e.High, precision), precision)}
}

// Add encloses the sum. Rules: rules/types/units.md — § 22.5(2).
func (e Enclosure) Add(other Enclosure) Enclosure {
	return Enclosure{Low: new(big.Rat).Add(e.Low, other.Low), High: new(big.Rat).Add(e.High, other.High)}
}

// Scale encloses the product with an exact rational.
// Rules: rules/types/units.md — § 22.5(2).
func (e Enclosure) Scale(factor *big.Rat) Enclosure {
	low, high := new(big.Rat).Mul(e.Low, factor), new(big.Rat).Mul(e.High, factor)
	if factor.Sign() < 0 {
		low, high = high, low
	}
	return Enclosure{Low: low, High: high}
}

// Quotient encloses e/divisor; it fails while the divisor may be zero.
// Rules: rules/types/units.md — § 22.5(2).
func (e Enclosure) Quotient(divisor Enclosure) (Enclosure, bool) {
	if divisor.Low.Sign() <= 0 && divisor.High.Sign() >= 0 {
		return Enclosure{}, false
	}
	var result Enclosure
	for _, numerator := range []*big.Rat{e.Low, e.High} {
		for _, denominator := range []*big.Rat{divisor.Low, divisor.High} {
			value := new(big.Rat).Quo(numerator, denominator)
			if result.Low == nil || value.Cmp(result.Low) < 0 {
				result.Low = value
			}
			if result.High == nil || value.Cmp(result.High) > 0 {
				result.High = value
			}
		}
	}
	return result, true
}

// fixedRat reads a fixed-point integer with the given binary fraction.
// Rules: rules/types/units.md — § 22.5(2).
func fixedRat(value *big.Int, precision uint) *big.Rat {
	return new(big.Rat).SetFrac(value, new(big.Int).Lsh(big.NewInt(1), precision))
}

// fixedFloor rounds down to fixed point.
// Rules: rules/types/units.md — § 22.5(2).
func fixedFloor(value *big.Rat, precision uint) *big.Int {
	return new(big.Int).Div(new(big.Int).Lsh(value.Num(), precision), value.Denom())
}

// fixedCeil rounds up to fixed point.
// Rules: rules/types/units.md — § 22.5(2).
func fixedCeil(value *big.Rat, precision uint) *big.Int {
	return new(big.Int).Neg(fixedFloor(new(big.Rat).Neg(value), precision))
}

// atanhEnclosure encloses atanh(z) for |z| <= 1/3 by its power series: each
// term is truncated in the outward direction and the upper bound adds the
// geometric remainder.
//
// Rules: rules/types/units.md — § 22.5(1)–(2).
func atanhEnclosure(z *big.Rat, precision uint) Enclosure {
	if z.Sign() < 0 {
		positive := atanhEnclosure(new(big.Rat).Neg(z), precision)
		return Enclosure{Low: new(big.Rat).Neg(positive.High), High: new(big.Rat).Neg(positive.Low)}
	}
	bound := func(up bool) *big.Int {
		shift := func(value *big.Int) *big.Int {
			if up {
				value.Add(value, new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), precision), big.NewInt(1)))
			}
			return value.Rsh(value, precision)
		}
		term := fixedFloor(z, precision)
		if up {
			term = fixedCeil(z, precision)
		}
		square := shift(new(big.Int).Mul(term, term))
		sum := new(big.Int)
		for divisor := int64(1); ; divisor += 2 {
			part, rest := new(big.Int).QuoRem(term, big.NewInt(divisor), new(big.Int))
			if up && rest.Sign() != 0 {
				part.Add(part, big.NewInt(1))
			}
			sum.Add(sum, part)
			if term.Cmp(big.NewInt(1)) <= 0 {
				break
			}
			term = shift(new(big.Int).Mul(term, square))
		}
		if up {
			// The rest is below term * z^2/(1-z^2) <= term, with term <= 1.
			sum.Add(sum, big.NewInt(1))
		}
		return sum
	}
	return Enclosure{Low: fixedRat(bound(false), precision), High: fixedRat(bound(true), precision)}
}

// naturalLogarithmOfTwo encloses ln 2 = 2*atanh(1/3).
// Rules: rules/types/units.md — § 22.5(1)–(2).
func naturalLogarithmOfTwo(precision uint) Enclosure {
	return atanhEnclosure(big.NewRat(1, 3), precision).Scale(big.NewRat(2, 1))
}

// NaturalLogarithm encloses ln(value) for a positive rational value:
// value = m*2^k with m in [2/3, 4/3], ln(value) = k*ln 2 + 2*atanh((m-1)/(m+1)).
//
// Rules: rules/types/units.md — § 22.5(1)–(2).
func NaturalLogarithm(value *big.Rat, precision uint) Enclosure {
	exponent := value.Num().BitLen() - value.Denom().BitLen()
	mantissa := scaleByPowerOfTwo(value, -exponent)
	for mantissa.Cmp(big.NewRat(4, 3)) > 0 {
		mantissa.Mul(mantissa, big.NewRat(1, 2))
		exponent++
	}
	for mantissa.Cmp(big.NewRat(2, 3)) < 0 {
		mantissa.Mul(mantissa, big.NewRat(2, 1))
		exponent--
	}
	one := big.NewRat(1, 1)
	z := new(big.Rat).Quo(new(big.Rat).Sub(mantissa, one), new(big.Rat).Add(mantissa, one))
	return atanhEnclosure(z, precision).Scale(big.NewRat(2, 1)).
		Add(naturalLogarithmOfTwo(precision).Scale(big.NewRat(int64(exponent), 1)))
}

// Exponential encloses e^x for every x of the enclosure. It fails when the
// binary exponent of the result exceeds the compile-time size bound; the
// returned sign then tells whether the result is beyond (+1) or below (-1)
// every representable magnitude within that bound.
//
// Rules: rules/types/units.md — § 22.5(1)–(2).
func Exponential(x Enclosure, precision uint) (Enclosure, int, bool) {
	limit := big.NewRat(maximumExactPowerBits/2, 1)
	if x.Low.Cmp(limit) > 0 {
		return Enclosure{}, 1, false
	}
	if x.High.Cmp(new(big.Rat).Neg(limit)) < 0 {
		return Enclosure{}, -1, false
	}
	bound := func(value *big.Rat, up bool) *big.Rat {
		logarithm := naturalLogarithmOfTwo(precision)
		quotient := new(big.Rat).Quo(value, logarithm.Low)
		k := fixedFloor(new(big.Rat).Add(quotient, big.NewRat(1, 2)), 0)
		rest := NewEnclosure(value).Add(logarithm.Scale(new(big.Rat).SetInt(new(big.Int).Neg(k))))
		reduced := fixedFloor(rest.Low, precision)
		if up {
			reduced = fixedCeil(rest.High, precision)
		}
		// |reduced| < 1: the terms shrink at least by 1/n and every
		// truncation loses less than one unit, damped by the next factor.
		term := new(big.Int).Lsh(big.NewInt(1), precision)
		sum := new(big.Int).Set(term)
		steps := int64(1)
		for ; new(big.Int).Abs(term).Cmp(big.NewInt(1)) > 0; steps++ {
			term = new(big.Int).Mul(term, reduced)
			term.Div(term, new(big.Int).Lsh(big.NewInt(steps), precision))
			sum.Add(sum, term)
		}
		radius := big.NewInt(4*steps + 8)
		if up {
			sum.Add(sum, radius)
		} else {
			sum.Sub(sum, radius)
			if sum.Sign() < 0 {
				sum.SetInt64(0)
			}
		}
		return scaleByPowerOfTwo(fixedRat(sum, precision), int(k.Int64()))
	}
	return Enclosure{Low: bound(x.Low, false), High: bound(x.High, true)}, 0, true
}

// scaleByPowerOfTwo is the exact value*2^exponent.
// Rules: rules/types/units.md — § 22.5(1).
func scaleByPowerOfTwo(value *big.Rat, exponent int) *big.Rat {
	if exponent < 0 {
		return new(big.Rat).SetFrac(value.Num(), new(big.Int).Lsh(value.Denom(), uint(-exponent)))
	}
	return new(big.Rat).SetFrac(new(big.Int).Lsh(value.Num(), uint(exponent)), value.Denom())
}

// SeparateBoundaries refines an enclosure of a number proven irrational until
// no multiple of 1/divisor lies inside it, so every such boundary is on a
// known side of the number. The returned rational has the same position as the
// number relative to all those boundaries: comparing or rounding it gives the
// result for the exact number.
//
// Rules: rules/types/units.md — § 22.5(2)–(3): one certified final rounding.
func SeparateBoundaries(divisor int64, enclose func(precision uint) (Enclosure, bool)) (*big.Rat, bool) {
	for precision := uint(128); precision <= maximumEnclosurePrecision; precision *= 2 {
		interval, ok := enclose(precision)
		if !ok {
			return nil, false
		}
		scale := new(big.Rat).SetInt64(divisor)
		low, high := new(big.Rat).Mul(interval.Low, scale), new(big.Rat).Mul(interval.High, scale)
		next := new(big.Int).Add(fixedFloor(low, 0), big.NewInt(1))
		if new(big.Rat).SetInt(next).Cmp(high) >= 0 {
			middle := new(big.Rat).Add(interval.Low, interval.High)
			return middle.Mul(middle, big.NewRat(1, 2)), true
		}
	}
	return nil, false
}

// SettleRounding refines an enclosure of a number proven irrational until round
// gives both of its ends the same result, which is then the rounding of the
// number itself: rounding is monotonic, and an irrational number lies on no
// rounding boundary. It reports false when enclose fails or the bound on the
// refinement is reached.
//
// Rules: rules/types/units.md — § 22.5(2)–(3): one certified final rounding.
func SettleRounding(enclose func(precision uint) (Enclosure, bool), settled func(low, high *big.Rat) bool) bool {
	for precision := uint(256); precision <= maximumEnclosurePrecision; precision *= 2 {
		interval, ok := enclose(precision)
		if !ok {
			return false
		}
		if settled(interval.Low, interval.High) {
			return true
		}
	}
	return false
}
