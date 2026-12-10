package stock

import (
	"fmt"
	"strconv"
	"strings"
)

// Quantities are decimal text with at most three decimals (numeric(14,3) in the database). Inside
// Go they are thousandths in an int64, so no float ever touches a quantity.

// maxQty is the largest quantity (in units) one movement or count may carry.
const maxQty = 1_000_000_000

// parseQty reads a decimal quantity: an optional sign, digits, and up to three decimals after a dot.
func parseQty(s string) (int64, error) {
	s = strings.TrimSpace(s)
	neg := false
	switch {
	case strings.HasPrefix(s, "-"):
		neg, s = true, s[1:]
	case strings.HasPrefix(s, "+"):
		s = s[1:]
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" || len(whole) > 10 || (hasDot && (frac == "" || len(frac) > 3)) || !digits(whole) || !digits(frac) {
		return 0, fmt.Errorf("jumlah %q bukan angka dengan paling banyak tiga desimal", s)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > maxQty {
		return 0, fmt.Errorf("jumlah %q terlalu besar", s)
	}
	frac += strings.Repeat("0", 3-len(frac))
	f, _ := strconv.ParseInt(frac, 10, 64)
	v := w*1000 + f
	if neg {
		v = -v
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

// formatQty writes thousandths as the shortest decimal text: 12000 -> "12", -3500 -> "-3.5".
func formatQty(v int64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	s := sign + strconv.FormatInt(v/1000, 10)
	if f := v % 1000; f != 0 {
		s += strings.TrimRight(fmt.Sprintf(".%03d", f), "0")
	}
	return s
}

// tidyQty normalises a quantity read from the database ("12.000" -> "12"). Text that does not
// parse is returned as it is; the database never produces such text.
func tidyQty(s string) string {
	v, err := parseQty(s)
	if err != nil {
		return s
	}
	return formatQty(v)
}
