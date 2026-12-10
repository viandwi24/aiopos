package http

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	broadcast "pos/api/internal/modules/broadcast/api"
)

// The agree link goes only to broadcast.manage (wave 8 review, m1): a cashier who could read it could press
// "Saya setuju" on the customer's behalf and leave a record that looks like the customer's own.
func TestBroadcastConsentLinksAreForManagersOnly(t *testing.T) {
	wa := "https://wa.me/6281?text=x"
	c := broadcast.Consent{CustomerID: uuid.New(), Status: broadcast.StatusNone, OptInLink: "https://web.test/promo/k1.a.b.c", WaOptInLink: &wa}

	hidden, _ := json.Marshal(toBroadcastConsent(c, false))
	if strings.Contains(string(hidden), "promo/") || strings.Contains(string(hidden), "wa.me") {
		t.Fatalf("links leaked to a caller without broadcast.manage: %s", hidden)
	}
	var back map[string]any
	_ = json.Unmarshal(hidden, &back)
	if back["opt_in_link"] != nil || back["wa_opt_in_link"] != nil {
		t.Fatalf("links must be null: %v", back)
	}
	shown, _ := json.Marshal(toBroadcastConsent(c, true))
	if !strings.Contains(string(shown), "promo/k1.a.b.c") || !strings.Contains(string(shown), "wa.me") {
		t.Fatalf("a manager lost the links: %s", shown)
	}
}
