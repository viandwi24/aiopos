package purchasing

import (
	"fmt"
	"strconv"
	"strings"

	"pos/api/internal/modules/purchasing/api"
)

// Quantities are thousandths of a unit in an int64 and travel as decimal text with up to three
// decimals ("2.5"). No float touches a quantity or an amount.

// parseQty reads a positive decimal quantity.
func parseQty(s string) (int64, error) {
	s = strings.TrimSpace(s)
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" || len(whole) > 7 || (hasDot && (frac == "" || len(frac) > 3)) || !digits(whole) || !digits(frac) {
		return 0, fmt.Errorf("jumlah %q bukan angka dengan paling banyak tiga desimal", s)
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	frac += strings.Repeat("0", 3-len(frac))
	f, _ := strconv.ParseInt(frac, 10, 64)
	v := w*1000 + f
	if v <= 0 || v > api.MaxQtyMilli {
		return 0, fmt.Errorf("jumlah %q harus lebih dari 0 dan paling banyak %d", s, api.MaxQtyMilli/1000)
	}
	return v, nil
}

func digits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// formatQty writes thousandths as the shortest decimal text: 12000 -> "12", 2500 -> "2.5".
func formatQty(v int64) string {
	s := strconv.FormatInt(v/1000, 10)
	if f := v % 1000; f != 0 {
		s += strings.TrimRight(fmt.Sprintf(".%03d", f), "0")
	}
	return s
}

// lineTotal is unitCost x qty in whole rupiah: qty is thousandths, so divide by 1000 and round half up.
// With the limits of the api package the product stays below 1e18.
func lineTotal(unitCost, qtyMilli int64) int64 {
	return (unitCost*qtyMilli + 500) / 1000
}
