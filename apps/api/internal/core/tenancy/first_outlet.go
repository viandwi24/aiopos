package tenancy

import (
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"pos/api/internal/core/tenancy/api"
)

// defaultOutletName is the name of the first outlet when the business has no usable name for it.
const defaultOutletName = "Outlet utama"

// fallbackOutletCode is used when the name has too few letters to derive a code from.
const fallbackOutletCode = "UTM"

// firstOutlet fills what a sign-up that sent no outlet (or an empty one) left out: the outlet is named after the
// business (cut to MaxOutletName letters), and its code is derived from that name. The code only has to be unique
// inside the new business, which has no other outlet yet.
func firstOutlet(o api.OutletInput, businessName string, newID func() uuid.UUID) api.OutletInput {
	if strings.TrimSpace(o.Name) == "" {
		o.Name = strings.TrimSpace(businessName)
		if r := []rune(o.Name); len(r) > api.MaxOutletName {
			o.Name = strings.TrimSpace(string(r[:api.MaxOutletName]))
		}
		if o.Name == "" {
			o.Name = defaultOutletName
		}
	}
	if strings.TrimSpace(o.Code) == "" {
		o.Code = suggestOutletCode(o.Name)
	}
	if o.ID == uuid.Nil {
		o.ID = newID()
	}
	return o
}

// suggestOutletCode mirrors the web form's guess (apps/web/src/lib/onboarding/rules.ts): initials of several words
// ("Kemang Raya" is KR), else the first letter and the next consonants ("Kemang" is KMN). Two to five capital letters.
func suggestOutletCode(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		if r >= 'A' && r <= 'Z' || r == ' ' {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	words := strings.Fields(b.String())
	if len(words) == 0 {
		return fallbackOutletCode
	}
	if len(words) > 1 {
		var ini []byte
		for _, w := range words {
			ini = append(ini, w[0])
		}
		if len(ini) > 5 {
			ini = ini[:5]
		}
		if len(ini) >= 2 {
			return string(ini)
		}
	}
	word := strings.Join(words, "")
	if utf8.RuneCountInString(word) < 2 {
		return fallbackOutletCode
	}
	var cons []byte
	for i := 1; i < len(word) && len(cons) < 2; i++ {
		if !strings.ContainsRune("AEIOU", rune(word[i])) {
			cons = append(cons, word[i])
		}
	}
	code := string(word[0]) + string(cons)
	if len(code) >= 2 {
		return code
	}
	if len(word) > 3 {
		return word[:3]
	}
	return word
}
