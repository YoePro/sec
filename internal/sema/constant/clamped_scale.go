package constant

import "math/big"

// ScaleClamped returns a value that relates to every integer of at most
// digits decimal digits exactly as value × 10^scale does: it is less than,
// equal to or greater than the same integers, and it is an integer inside
// that domain only when the product is. A product below one unit becomes ±1/2
// and one beyond the domain becomes ±10^(digits+1), so no power that cannot
// matter is ever materialized (T51 and T52 need 10^2147483648).
// Rules: rules/types/contracts.md — § 16(3)-(4); rules/types/default_values.md — § 65A(2);
// rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md — § 5(2).
func ScaleClamped(value *big.Rat, scale int64, digits int) *big.Rat {
	if value.Sign() == 0 || scale == 0 {
		return new(big.Rat).Set(value)
	}
	// 10^(magnitude-1) < |value| < 10^(magnitude+1).
	magnitude := int64(len(new(big.Int).Abs(value.Num()).String()) - len(value.Denom().String()))
	switch {
	case magnitude+1+scale <= 0:
		return big.NewRat(int64(value.Sign()), 2)
	case magnitude-1+scale > int64(digits):
		beyond := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(digits)+1), nil)
		if value.Sign() < 0 {
			beyond.Neg(beyond)
		}
		return new(big.Rat).SetInt(beyond)
	}
	power := new(big.Int)
	if scale > 0 {
		power.Exp(big.NewInt(10), big.NewInt(scale), nil)
		return new(big.Rat).Mul(value, new(big.Rat).SetInt(power))
	}
	power.Exp(big.NewInt(10), big.NewInt(-scale), nil)
	return new(big.Rat).Quo(value, new(big.Rat).SetInt(power))
}
