package testsupport

import (
	"math"
	"math/big"
	"math/rand"
)

// DecimalOracleResult is the reference outcome of one checked decimal
// operation: a coefficient × 10^-Scale value, or the ArithmeticError variant
// it fails with. Decided is false when the case lies outside the oracle's
// bounded search (the caller then skips it rather than guessing).
type DecimalOracleResult struct {
	Coefficient *big.Int
	Scale       int64
	Failure     string
	Decided     bool
}

// DecimalOracle evaluates `a op b` for op in + - * / % independently of the
// compiler's constant engine, directly from the MD-066/MD-067 text: exact
// mathematics on rationals, then
//   - an exact result takes, among all legal representations (signed
//     bits-wide coefficient, int32 scale), the scale closest to the preferred
//     one (max of the operand scales; their sum for a nonzero product);
//   - an exact zero keeps the preferred scale clamped to int32;
//   - % is the truncating remainder;
//   - a quotient without such a representation rounds once, nearest-even, at
//     the finest non-negative scale whose coefficient fits, and fails when
//     even scale 0 does not fit (its whole-number part cannot be kept);
//   - an unrepresentable exact result fails PrecisionExhausted when its
//     minimal coefficient does not fit, else ScaleOverflow.
//
// It is a test oracle only: it enumerates candidate scales and is meant for
// operand scales of moderate magnitude.
//
// Rules:
//   - rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 3, 5, 7
//   - rules/foundations/operators.md — "Decimal arithmetic", "Decimal division"
func DecimalOracle(op string, aCoefficient *big.Int, aScale int64, bCoefficient *big.Int, bScale int64, bits int) DecimalOracleResult {
	a, b := oracleValue(aCoefficient, aScale), oracleValue(bCoefficient, bScale)
	preferred := max(aScale, bScale)
	var exact *big.Rat
	switch op {
	case "+":
		exact = new(big.Rat).Add(a, b)
	case "-":
		exact = new(big.Rat).Sub(a, b)
	case "*":
		exact = new(big.Rat).Mul(a, b)
		if exact.Sign() != 0 {
			preferred = aScale + bScale
		}
	case "/", "%":
		if b.Sign() == 0 {
			return DecimalOracleResult{Failure: "DivisionByZero", Decided: true}
		}
		quotient := new(big.Rat).Quo(a, b)
		if op == "/" {
			exact = quotient
			break
		}
		// Truncation toward zero: big.Int.Quo truncates.
		whole := new(big.Int).Quo(quotient.Num(), quotient.Denom())
		exact = new(big.Rat).Sub(a, new(big.Rat).Mul(new(big.Rat).SetInt(whole), b))
	default:
		return DecimalOracleResult{}
	}
	if exact.Sign() == 0 {
		return DecimalOracleResult{Coefficient: new(big.Int), Scale: min(max(preferred, math.MinInt32), math.MaxInt32), Decided: true}
	}
	minimalCoefficient, minimalScale, terminating := oracleMinimal(exact)
	if terminating {
		// Every legal representation is minimalCoefficient × 10^k at scale
		// minimalScale + k for k >= 0 while the coefficient fits.
		low, high := minimalScale, minimalScale-1
		for coefficient := new(big.Int).Set(minimalCoefficient); oracleFits(coefficient, bits); coefficient.Mul(coefficient, big.NewInt(10)) {
			high++
			if high-low > 80 {
				break
			}
		}
		low, high = max(low, math.MinInt32), min(high, math.MaxInt32)
		if low <= high {
			scale := min(max(preferred, low), high)
			coefficient := new(big.Int).Mul(minimalCoefficient, new(big.Int).Exp(big.NewInt(10), big.NewInt(scale-minimalScale), nil))
			return DecimalOracleResult{Coefficient: coefficient, Scale: scale, Decided: true}
		}
		if op != "/" {
			if !oracleFits(minimalCoefficient, bits) {
				return DecimalOracleResult{Failure: "PrecisionExhausted", Decided: true}
			}
			return DecimalOracleResult{Failure: "ScaleOverflow", Decided: true}
		}
	}
	// An inexact or unrepresentable quotient: the finest scale >= 0 whose
	// nearest-even coefficient fits.
	best := int64(-1)
	var bestCoefficient *big.Int
	for scale := int64(0); scale <= 200; scale++ {
		scaled := new(big.Rat).Mul(exact, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(scale), nil)))
		rounded := oracleNearestEven(scaled)
		if !oracleFits(rounded, bits) {
			break
		}
		best, bestCoefficient = scale, rounded
	}
	switch {
	case best < 0:
		return DecimalOracleResult{Failure: "PrecisionExhausted", Decided: true}
	case best == 200:
		return DecimalOracleResult{}
	}
	return DecimalOracleResult{Coefficient: bestCoefficient, Scale: best, Decided: true}
}

func oracleValue(coefficient *big.Int, scale int64) *big.Rat {
	power := new(big.Int).Exp(big.NewInt(10), big.NewInt(abs64(scale)), nil)
	if scale >= 0 {
		return new(big.Rat).SetFrac(coefficient, power)
	}
	return new(big.Rat).SetInt(new(big.Int).Mul(coefficient, power))
}

// oracleMinimal returns the coefficient without trailing zeros and its scale
// for a terminating value; terminating is false for any other denominator.
func oracleMinimal(value *big.Rat) (*big.Int, int64, bool) {
	denominator := new(big.Int).Set(value.Denom())
	twos, fives := int64(0), int64(0)
	for new(big.Int).Rem(denominator, big.NewInt(2)).Sign() == 0 {
		denominator.Quo(denominator, big.NewInt(2))
		twos++
	}
	for new(big.Int).Rem(denominator, big.NewInt(5)).Sign() == 0 {
		denominator.Quo(denominator, big.NewInt(5))
		fives++
	}
	if denominator.Cmp(big.NewInt(1)) != 0 {
		return nil, 0, false
	}
	scale := max(twos, fives)
	scaled := new(big.Rat).Mul(value, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(scale), nil)))
	coefficient := new(big.Int).Set(scaled.Num())
	for coefficient.Sign() != 0 && new(big.Int).Rem(coefficient, big.NewInt(10)).Sign() == 0 {
		coefficient.Quo(coefficient, big.NewInt(10))
		scale--
	}
	return coefficient, scale, true
}

func oracleNearestEven(value *big.Rat) *big.Int {
	floor := new(big.Int).Div(value.Num(), value.Denom()) // Euclidean: floor for positive denominators
	fraction := new(big.Rat).Sub(value, new(big.Rat).SetInt(floor))
	switch fraction.Cmp(big.NewRat(1, 2)) {
	case 1:
		return floor.Add(floor, big.NewInt(1))
	case 0:
		if floor.Bit(0) == 1 {
			return floor.Add(floor, big.NewInt(1))
		}
	}
	return floor
}

func oracleFits(coefficient *big.Int, bits int) bool {
	limit := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
	return coefficient.Cmp(new(big.Int).Neg(limit)) >= 0 && coefficient.Cmp(limit) < 0
}

func abs64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// DecimalOracleCase is one generated operation with its oracle outcome.
type DecimalOracleCase struct {
	Op             string
	A, B           *big.Int
	AScale, BScale int64
	Bits           int
	Want           DecimalOracleResult
}

// GenerateDecimalOracleCases draws count decided cases for a coefficient
// width (64 or 128) from a fixed seed: coefficients of every digit length,
// boundary magnitudes (the maximum, powers of ten, values with trailing
// zeros), zero, both signs, and scales in -24..30. The most negative
// coefficient is excluded because a source literal cannot spell it.
//
// Rules: rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md — §§ 3, 5, 7.
func GenerateDecimalOracleCases(seed int64, count, bits int) []DecimalOracleCase {
	random := rand.New(rand.NewSource(seed))
	limit := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
	maximum := new(big.Int).Sub(limit, big.NewInt(1))
	digits := len(maximum.String())
	coefficient := func() *big.Int {
		var value *big.Int
		switch random.Intn(8) {
		case 0:
			value = new(big.Int)
		case 1:
			value = new(big.Int).Sub(maximum, big.NewInt(random.Int63n(3)))
		case 2:
			value = new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(random.Intn(digits))), nil)
		case 3:
			value = new(big.Int).Mul(big.NewInt(random.Int63n(999)+1), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(random.Intn(digits-3))), nil))
		default:
			value = new(big.Int).Rand(random, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(random.Intn(digits)+1)), nil))
			if value.Cmp(maximum) > 0 {
				value.Set(maximum)
			}
		}
		if random.Intn(2) == 0 {
			value.Neg(value)
		}
		return value
	}
	operators := []string{"+", "-", "*", "/", "%"}
	var cases []DecimalOracleCase
	for len(cases) < count {
		test := DecimalOracleCase{Op: operators[random.Intn(len(operators))], A: coefficient(), B: coefficient(), AScale: int64(random.Intn(55) - 24), BScale: int64(random.Intn(55) - 24), Bits: bits}
		test.Want = DecimalOracle(test.Op, test.A, test.AScale, test.B, test.BScale, bits)
		if test.Want.Decided {
			cases = append(cases, test)
		}
	}
	return cases
}
