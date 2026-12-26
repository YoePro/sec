package constant

import (
	"math"
	"math/big"
	"testing"
)

func rational(t *testing.T, text string) *big.Rat {
	t.Helper()
	value, ok := new(big.Rat).SetString(text)
	if !ok {
		t.Fatalf("invalid rational %q", text)
	}
	return value
}

// TestRationalLogarithmDecides covers equal, inverse and shared-root bases and
// proven irrational logarithms.
// Rules: rules/types/units.md — §§ 22.1(4), 22.5(1)–(2).
func TestRationalLogarithmDecides(t *testing.T) {
	for _, tc := range []struct{ value, base, want string }{
		{"1000", "10", "3"}, {"1/1000", "10", "-3"}, {"8", "4", "3/2"}, {"4", "8", "2/3"},
		{"1/8", "1/2", "3"}, {"8", "1/2", "-3"}, {"1", "7", "0"}, {"9/4", "27/8", "2/3"},
		{"32", "8", "5/3"}, {"8", "32", "3/5"}, {"3/2", "9/4", "1/2"}, {"1048576", "1024", "2"},
		{"2", "10", ""}, {"20", "10", ""}, {"5", "10", ""}, {"6", "2", ""}, {"4/3", "2", ""}, {"12", "18", ""}, {"10/3", "10", ""},
	} {
		got, exactness := RationalLogarithm(rational(t, tc.value), rational(t, tc.base))
		if tc.want == "" {
			if exactness != Irrational {
				t.Errorf("log_%s(%s) = %v (%v), want irrational", tc.base, tc.value, got, exactness)
			}
			continue
		}
		if exactness != ExactRational || got.RatString() != tc.want {
			t.Errorf("log_%s(%s) = %v (%v), want %s", tc.base, tc.value, got, exactness, tc.want)
		}
	}
}

// TestRationalLogarithmInvertsPower checks log_(g^n)(g^m) = m/n for many
// roots and exponents, including negative ones.
// Rules: rules/types/units.md — § 22.1(2)–(4).
func TestRationalLogarithmInvertsPower(t *testing.T) {
	for _, root := range []string{"2", "10", "3/2", "7/5", "1/3", "12"} {
		for m := int64(-9); m <= 9; m++ {
			for n := int64(-9); n <= 9; n++ {
				if n == 0 {
					continue
				}
				value, _ := RationalPower(rational(t, root), big.NewRat(m, 1))
				base, _ := RationalPower(rational(t, root), big.NewRat(n, 1))
				got, exactness := RationalLogarithm(value, base)
				if exactness != ExactRational || got.Cmp(big.NewRat(m, n)) != 0 {
					t.Fatalf("log of (%s)^%d in base (%s)^%d = %v (%v)", root, m, root, n, got, exactness)
				}
			}
		}
	}
}

// TestRationalPowerDecides covers integral, root and irrational exponents and
// the size bound.
// Rules: rules/types/units.md — § 22.5(1)–(2).
func TestRationalPowerDecides(t *testing.T) {
	for _, tc := range []struct {
		base, exponent, want string
		exactness            Exactness
	}{
		{"10", "3", "1000", ExactRational}, {"10", "-3", "1/1000", ExactRational}, {"100", "1/2", "10", ExactRational},
		{"9/4", "-3/2", "8/27", ExactRational}, {"10", "0", "1", ExactRational}, {"10", "1/2", "", Irrational},
		{"8/9", "1/3", "", Irrational}, {"2", "1/1000000", "", Irrational}, {"10", "100000000", "", ExactnessUnresolved},
	} {
		got, exactness := RationalPower(rational(t, tc.base), rational(t, tc.exponent))
		if exactness != tc.exactness || tc.want != "" && got.RatString() != tc.want {
			t.Errorf("(%s)^(%s) = %v (%v), want %s (%v)", tc.base, tc.exponent, got, exactness, tc.want, tc.exactness)
		}
	}
}

// TestEnclosuresContainTheFunction compares the certified enclosures with the
// host functions as an independent plausibility check and with the exact
// identities exp(ln x) = x at high precision.
// Rules: rules/types/units.md — § 22.5(1)–(2).
func TestEnclosuresContainTheFunction(t *testing.T) {
	for _, text := range []string{"2", "10", "1/1000", "3/2", "2/3", "4/3", "1", "123456789", "1/123456789", "1e300", "1e-300"} {
		value := rational(t, text)
		interval := NaturalLogarithm(value, 256)
		width := new(big.Rat).Sub(interval.High, interval.Low)
		if width.Sign() < 0 || width.Cmp(fixedRat(big.NewInt(1), 230)) > 0 {
			t.Errorf("ln(%s) enclosure width %s", text, width.FloatString(80))
		}
		host, _ := value.Float64()
		middle, _ := interval.Low.Float64()
		if math.Abs(middle-math.Log(host)) > 1e-12*(1+math.Abs(middle)) {
			t.Errorf("ln(%s) = %g, host %g", text, middle, math.Log(host))
		}
		back, _, ok := Exponential(interval, 256)
		if !ok || back.Low.Cmp(value) > 0 || back.High.Cmp(value) < 0 {
			t.Errorf("exp(ln(%s)) does not contain the value", text)
		}
		relative := new(big.Rat).Quo(new(big.Rat).Sub(back.High, back.Low), value)
		if relative.Cmp(fixedRat(big.NewInt(1), 200)) > 0 {
			t.Errorf("exp(ln(%s)) relative width %s", text, relative.FloatString(80))
		}
	}
	if _, sign, ok := Exponential(NewEnclosure(big.NewRat(1<<30, 1)), 128); ok || sign != 1 {
		t.Error("huge exponential must report its direction")
	}
	if _, sign, ok := Exponential(NewEnclosure(big.NewRat(-1<<30, 1)), 128); ok || sign != -1 {
		t.Error("tiny exponential must report its direction")
	}
}

// TestSeparateBoundariesRoundsIrrational places 10*log10(2) = 3.0102... and a
// value next to an integer on the correct side of every half.
// Rules: rules/types/units.md — § 22.5(2)–(3).
func TestSeparateBoundariesRoundsIrrational(t *testing.T) {
	near := new(big.Rat).Add(big.NewRat(1000, 1), new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Exp(big.NewInt(10), big.NewInt(80), nil)))
	for _, tc := range []struct {
		value *big.Rat
		below int64
	}{{big.NewRat(2, 1), 0}, {near, 3}, {new(big.Rat).Inv(near), -4}} {
		got, ok := SeparateBoundaries(2, func(precision uint) (Enclosure, bool) {
			return NaturalLogarithm(tc.value, precision).Quotient(NaturalLogarithm(big.NewRat(10, 1), precision))
		})
		if !ok || fixedFloor(got, 0).Int64() != tc.below || got.IsInt() {
			t.Errorf("floor(log10(%s)) = %v (%v), want %d", tc.value.FloatString(90), got, ok, tc.below)
		}
	}
}
