// Package money converts and rounds integer minor-unit amounts.
package money

import (
	"errors"
	"fmt"
	"math/big"
)

// ErrInvalidRate is returned when a rate is empty, non-numeric or non-positive.
var ErrInvalidRate = errors.New("invalid exchange rate")

// ErrOverflow is returned when a conversion does not fit in int64.
var ErrOverflow = errors.New("amount overflow")

// Convert converts amountMinor from a currency with fromExp decimals to one
// with toExp decimals using rate (1 unit of source = rate units of target).
// The result is rounded half away from zero exactly once.
func Convert(amountMinor int64, fromExp, toExp int, rate string) (int64, error) {
	r, ok := new(big.Rat).SetString(rate)
	if !ok || r.Sign() <= 0 {
		return 0, fmt.Errorf("%w: %q", ErrInvalidRate, rate)
	}
	v := new(big.Rat).SetInt64(amountMinor)
	v.Mul(v, r)

	switch diff := toExp - fromExp; {
	case diff > 0:
		v.Mul(v, new(big.Rat).SetInt(pow10(diff)))
	case diff < 0:
		v.Quo(v, new(big.Rat).SetInt(pow10(-diff)))
	}

	rounded := roundHalfAwayFromZero(v)
	if !rounded.IsInt64() {
		return 0, ErrOverflow
	}
	return rounded.Int64(), nil
}

func pow10(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

func roundHalfAwayFromZero(v *big.Rat) *big.Int {
	num := new(big.Int).Set(v.Num())
	den := new(big.Int).Set(v.Denom())
	neg := num.Sign() < 0
	num.Abs(num)
	q, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	rem.Lsh(rem, 1)
	if rem.Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if neg {
		q.Neg(q)
	}
	return q
}

// FormatMinor renders a minor-unit amount as a decimal string with exp digits.
func FormatMinor(amount int64, exp int) string {
	if exp <= 0 {
		return fmt.Sprintf("%d", amount)
	}
	neg := amount < 0
	// Magnitude as uint64 so math.MinInt64 does not overflow on negation.
	var mag uint64
	if neg {
		mag = uint64(-(amount + 1)) + 1
	} else {
		mag = uint64(amount)
	}
	div := uint64(1)
	for i := 0; i < exp; i++ {
		div *= 10
	}
	s := fmt.Sprintf("%d.%0*d", mag/div, exp, mag%div)
	if neg {
		return "-" + s
	}
	return s
}
