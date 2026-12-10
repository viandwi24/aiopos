// Package money holds the rupiah type the domain uses.
//
// Amounts are whole rupiah in an int64 (docs/engineering/coding-standards.md rule 6). The named type
// stops a price from being added to a quantity by accident, and every operation that can overflow
// says so instead of wrapping silently.
//
// Order totals are computed by core/sales/money, which uses plain int64 because it mirrors the JSON
// test vectors shared with TypeScript. Convert at that edge with IDR(n) and v.Int64().
package money

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// IDR is an amount in whole rupiah. Negative values exist (variance, adjustments); fields that must
// not be negative are guarded by the database (check (amount >= 0)) and by Valid.
type IDR int64

// ErrOverflow is returned when an operation would not fit in int64.
var ErrOverflow = errors.New("money: amount overflows int64")

// Int64 returns the raw rupiah, for sqlc parameters and sales/money.
func (a IDR) Int64() int64 { return int64(a) }

// IsZero reports a == 0.
func (a IDR) IsZero() bool { return a == 0 }

// Valid reports a >= 0, the rule for prices, payments and totals.
func (a IDR) Valid() bool { return a >= 0 }

// Add returns a+b or ErrOverflow.
func (a IDR) Add(b IDR) (IDR, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, ErrOverflow
	}
	return a + b, nil
}

// Sub returns a-b or ErrOverflow.
func (a IDR) Sub(b IDR) (IDR, error) {
	if (b < 0 && a > math.MaxInt64+b) || (b > 0 && a < math.MinInt64+b) {
		return 0, ErrOverflow
	}
	return a - b, nil
}

// MulInt returns a*n or ErrOverflow. n is a whole count (not a decimal quantity: use
// core/sales/money for quantity maths, which rounds by the documented rules).
func (a IDR) MulInt(n int64) (IDR, error) {
	if a == 0 || n == 0 {
		return 0, nil
	}
	p := a * IDR(n)
	if p/IDR(n) != a || (a == -1 && n == math.MinInt64) || (n == -1 && a == math.MinInt64) {
		return 0, ErrOverflow
	}
	return p, nil
}

// Sum adds amounts, stopping at the first overflow.
func Sum(xs ...IDR) (IDR, error) {
	var total IDR
	for _, x := range xs {
		var err error
		if total, err = total.Add(x); err != nil {
			return 0, err
		}
	}
	return total, nil
}

// Min and Max of two amounts.
func Min(a, b IDR) IDR {
	if a < b {
		return a
	}
	return b
}

func Max(a, b IDR) IDR {
	if a > b {
		return a
	}
	return b
}

// String formats for logs and errors: "Rp 1.234.567", "-Rp 500". Receipts and screens format in
// the client with formatIDR (packages/ui); this exists so a log line is readable.
func (a IDR) String() string {
	neg := a < 0
	// -MinInt64 overflows; format through uint64.
	u := uint64(a)
	if neg {
		u = -u
	}
	digits := strconv.FormatUint(u, 10)
	var b strings.Builder
	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-Rp " + b.String()
	}
	return "Rp " + b.String()
}

// MarshalJSON writes a plain integer, as the API contract says (`"total": 79920`).
func (a IDR) MarshalJSON() ([]byte, error) { return []byte(strconv.FormatInt(int64(a), 10)), nil }

// UnmarshalJSON accepts only whole numbers: no strings, no decimals, no exponents. A price sent as
// 79920.5 or "79920" is a client bug and is rejected instead of rounded.
func (a *IDR) UnmarshalJSON(b []byte) error {
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("money: %q is not a whole number of rupiah", string(b))
	}
	if len(b) > 0 && b[0] == '"' {
		return fmt.Errorf("money: amount must be a JSON number, got a string")
	}
	v, err := strconv.ParseInt(n.String(), 10, 64)
	if err != nil {
		return fmt.Errorf("money: %q is not a whole number of rupiah", n.String())
	}
	*a = IDR(v)
	return nil
}
