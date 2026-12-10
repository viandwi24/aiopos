package recipes

import (
	"fmt"
	"math"
	"math/big"
	"strings"

	"pos/api/internal/modules/recipes/api"
)

// parseMilli reads a quantity text of numeric(12,3), such as "2.500" or "3", as thousandths.
func parseMilli(s string) (int64, error) {
	whole, frac, _ := strings.Cut(strings.TrimSpace(s), ".")
	if whole == "" || len(frac) > 3 {
		return 0, fmt.Errorf("quantity %q", s)
	}
	frac += strings.Repeat("0", 3-len(frac))
	var w, f int64
	if _, err := fmt.Sscanf(whole, "%d", &w); err != nil {
		return 0, fmt.Errorf("quantity %q: %w", s, err)
	}
	if _, err := fmt.Sscanf(frac, "%d", &f); err != nil {
		return 0, fmt.Errorf("quantity %q: %w", s, err)
	}
	return w*1000 + f, nil
}

// mulDivRound returns round_half_up(a*b/c) for non-negative a, b and positive c, without overflow.
func mulDivRound(a, b, c int64) int64 {
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Mul(n, big.NewInt(2))
	n.Add(n, big.NewInt(c))
	n.Quo(n, new(big.Int).Mul(big.NewInt(c), big.NewInt(2)))
	if !n.IsInt64() {
		return math.MaxInt64
	}
	return n.Int64()
}

// consumption is what a recipe line takes for a sold line: recipeQty (per portion) times the line
// quantity in thousandths, rounded half up to a whole unit.
// It never exceeds MaxQty: the quantity of a sold line comes from the device, and a movement that large is
// nonsense that would otherwise overflow the balance and stall the subscription.
func consumption(recipeQty, lineMilli int64) int64 {
	return min(mulDivRound(recipeQty, lineMilli, 1000), api.MaxQty)
}

// giveBack is the part of what a line consumed that a refund of refundMilli out of lineMilli returns,
// never more than what is still out (consumed minus returned before).
func giveBack(consumed, returned, refundMilli, lineMilli int64) int64 {
	if lineMilli <= 0 {
		return 0
	}
	n := mulDivRound(consumed, refundMilli, lineMilli)
	if left := consumed - returned; n > left {
		n = left
	}
	if n < 0 {
		return 0
	}
	return n
}
