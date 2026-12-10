package imei

import (
	"strings"

	"pos/api/internal/modules/imei/api"
)

// Normalize trims a serial and removes inner spaces, then upper-cases it: the form that is stored and compared.
func Normalize(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

// LuhnValid reports whether a string of digits passes the Luhn check (the check digit of an IMEI).
func LuhnValid(digits string) bool {
	if digits == "" {
		return false
	}
	sum, double := 0, false
	for i := len(digits) - 1; i >= 0; i-- {
		c := digits[i]
		if c < '0' || c > '9' {
			return false
		}
		d := int(c - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// Check validates an already normalized serial for a variant of the given kind. It returns "" when the serial is
// good, else one of the api.Reject* codes. An IMEI is exactly 15 digits with a correct Luhn check digit; any other
// serial is 3 to 64 of letters, digits and . _ / -.
func Check(kind, serial string) string {
	if kind == api.KindIMEI {
		switch {
		case len(serial) != 15 || !allDigits(serial):
			return api.RejectInvalidFormat
		case !LuhnValid(serial):
			return api.RejectBadCheckDigit
		}
		return ""
	}
	if len(serial) < 3 || len(serial) > 64 {
		return api.RejectInvalidFormat
	}
	for i := 0; i < len(serial); i++ {
		c := serial[i]
		ok := c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '/' || c == '-'
		if !ok {
			return api.RejectInvalidFormat
		}
	}
	return ""
}
