package auth

import (
	"errors"
	"net/mail"
	"strings"

	"pos/api/internal/platform/logx"
)

// ContactKind is how an account is reached.
type ContactKind string

const (
	ContactPhone ContactKind = "phone"
	ContactEmail ContactKind = "email"
)

// Contact is a normalized phone number (+62...) or email (lower case).
type Contact struct {
	Kind  ContactKind
	Value string
}

// Masked is safe to log and to show back to the person.
func (c Contact) Masked() string {
	if c.Kind == ContactPhone {
		return logx.MaskPhone(c.Value)
	}
	at := strings.IndexByte(c.Value, '@')
	if at < 1 {
		return "****"
	}
	return c.Value[:1] + "***" + c.Value[at:]
}

var errContact = errors.New("auth: not a phone number or email")

// ParseLogin accepts what a person types in the login box: a phone number in any common Indonesian
// shape (0812..., 62812..., +62 812-...) or an email.
func ParseLogin(s string) (Contact, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "@") {
		return ParseEmail(s)
	}
	return ParsePhone(s)
}

// ParseEmail validates and lower-cases an address.
func ParseEmail(s string) (Contact, error) {
	s = strings.TrimSpace(s)
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 {
		return Contact{}, errContact
	}
	return Contact{Kind: ContactEmail, Value: strings.ToLower(s)}, nil
}

// ParsePhone normalizes an Indonesian mobile number to E.164 (+628...). Only mobile numbers are
// accepted: an OTP has to reach a handset.
func ParsePhone(s string) (Contact, error) {
	var d strings.Builder
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			d.WriteRune(r)
		case r == '+' && i == 0, r == ' ', r == '-', r == '(', r == ')', r == '.':
		default:
			return Contact{}, errContact
		}
	}
	digits := d.String()
	switch {
	case strings.HasPrefix(digits, "62"):
		digits = digits[2:]
	case strings.HasPrefix(digits, "0"):
		digits = digits[1:]
	default:
		return Contact{}, errContact
	}
	// Mobile numbers start with 8 and have 9 to 12 digits after the country code.
	if len(digits) < 9 || len(digits) > 12 || digits[0] != '8' {
		return Contact{}, errContact
	}
	return Contact{Kind: ContactPhone, Value: "+62" + digits}, nil
}
