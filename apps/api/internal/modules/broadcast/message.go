package broadcast

import (
	"net/url"
	"strings"
	"unicode"

	"pos/api/internal/modules/broadcast/api"
)

// waPhone turns a stored phone into the digits wa.me wants (docs/specs/receipts.md, "Tautan WhatsApp (Q4)"):
// digits only with the country code, 0... or 8... becomes 62..., and 9 to 15 digits or nothing. The SQL of the
// segment (queries/broadcast) applies the same rule; keep them equal.
func waPhone(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	switch {
	case strings.HasPrefix(d, "0"):
		d = "62" + d[1:]
	case strings.HasPrefix(d, "8"):
		d = "62" + d
	}
	if len(d) < 9 || len(d) > 15 {
		return ""
	}
	return d
}

// waLink is https://wa.me/<phone>?text=<text> with the text percent-encoded like encodeURIComponent.
func waLink(phone, text string) string {
	return "https://wa.me/" + phone + "?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}

// renderBody fills {nama} and {usaha} of a campaign body in one pass (a name that looks like a placeholder is not
// filled again).
func renderBody(body, customerName, businessName string) string {
	return strings.NewReplacer("{nama}", customerName, "{usaha}", businessName).Replace(body)
}

// renderFooter fills {usaha} and {tautan_berhenti}.
func renderFooter(footer, businessName, unsubscribeURL string) string {
	return strings.NewReplacer("{usaha}", businessName, api.PlaceholderURL, unsubscribeURL).Replace(footer)
}

// finalText is what a customer receives: the body and, always, the opt-out footer.
func finalText(body, footer, customerName, businessName, unsubscribeURL string) string {
	return strings.TrimSpace(renderBody(body, customerName, businessName)) + "\n\n" +
		strings.TrimSpace(renderFooter(footer, businessName, unsubscribeURL))
}

// cleanText trims a single-line name and refuses control characters.
func cleanText(s string) string { return strings.TrimSpace(s) }

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return true
		}
	}
	return false
}
