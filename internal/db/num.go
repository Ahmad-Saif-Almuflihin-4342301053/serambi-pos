package db

import (
	"fmt"
	"math"
	"math/big"
	"strconv"

	"github.com/jackc/pgx/v5/pgtype"
)

// NumericFromFloat builds a pgtype.Numeric formatted to `scale` decimal digits.
func NumericFromFloat(v float64, scale int32) pgtype.Numeric {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		v = 0
	}
	s := strconv.FormatFloat(v, 'f', int(scale), 64)
	var n pgtype.Numeric
	_ = n.Scan(s)
	return n
}

// FloatFromNumeric converts pgtype.Numeric to float64 safely.
func FloatFromNumeric(n pgtype.Numeric) float64 {
	if !n.Valid || n.Int == nil {
		return 0
	}
	f, err := n.Float64Value()
	if err == nil && f.Valid {
		return f.Float64
	}
	r := new(big.Rat).SetInt(n.Int)
	if n.Exp < 0 {
		denom := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(-n.Exp)), nil)
		r.Quo(r, new(big.Rat).SetInt(denom))
	} else if n.Exp > 0 {
		mul := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n.Exp)), nil)
		r.Mul(r, new(big.Rat).SetInt(mul))
	}
	val, _ := r.Float64()
	return val
}

// ParseUUID parses a canonical UUID string into pgtype.UUID.
func ParseUUID(s string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(s); err != nil {
		return pgtype.UUID{}, fmt.Errorf("invalid uuid: %w", err)
	}
	return id, nil
}
