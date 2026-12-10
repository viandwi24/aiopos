package sync

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"pos/api/internal/core/sync/api"
)

func TestSummaryKeepsOnlyWhitelistedFacts(t *testing.T) {
	order, shift, refund := uuid.New(), uuid.New(), uuid.New()
	cases := []struct {
		typ, payload string
		check        func(api.Summary) bool
	}{
		{"order.complete", `{"order":{"id":"` + order.String() + `","number":"K1-0001","total":9007199254740991,"shift_id":"` + shift.String() + `","label":"Pak Budi"},"lines":[{}],"payments":[{"method_code":"cash","amount":1}]}`,
			func(s api.Summary) bool {
				return *s.OrderID == order && *s.ShiftID == shift && *s.Total == 9007199254740991 && *s.Paid == 1 && *s.Lines == 1 && s.Methods[0] == "cash"
			}},
		{"refund.create", `{"refund":{"id":"` + refund.String() + `","order_id":"` + order.String() + `","total":5000,"reason_code":"returned","reason_note":"rusak"},"lines":[{},{}],"payments":[{"method_code":"cash","amount":5000}]}`,
			func(s api.Summary) bool {
				return *s.RefundID == refund && *s.OrderID == order && *s.Total == 5000 && s.Reason == "returned"
			}},
		{"cash.movement", `{"id":"` + refund.String() + `","shift_id":"` + shift.String() + `","kind":"pay_out","amount":20000,"note":"beli es"}`,
			func(s api.Summary) bool {
				return *s.EntityID == refund && *s.ShiftID == shift && *s.Total == 20000 && s.Reason == "pay_out"
			}},
		{"order.add_payment", `{"order_id":"` + order.String() + `","payment":{"method_code":"qris","amount":700}}`,
			func(s api.Summary) bool { return *s.OrderID == order && *s.Paid == 700 && *s.Payments == 1 }},
		{"customer.upsert", `{"id":"` + order.String() + `","name":"Ani","phone":"0812"}`,
			func(s api.Summary) bool { return *s.CustomerID == order }},
		{"receipt.link", `{"order_id":"` + order.String() + `","token":"secret-token-0123456789"}`,
			func(s api.Summary) bool { return *s.OrderID == order }},
		{"stock.adjust", `{"id":"` + refund.String() + `","qty_delta":"-2","reason":"Bu Sari ambil 2"}`,
			func(s api.Summary) bool { return *s.EntityID == refund && s.QtyDelta == "-2" && s.Reason == "" }},
		{"order.add_payment", `{"order_id":"` + order.String() + `","payment":{"method_code":"Transfer ke 0812","amount":5}}`,
			func(s api.Summary) bool { return *s.Payments == 1 && len(s.Methods) == 0 }},
		{"order.complete", `{"order":{"total":1.5}}`, func(s api.Summary) bool { return s.Total == nil }},
		{"order.complete", `not json`, func(s api.Summary) bool { return s.OrderID == nil }},
	}
	for _, c := range cases {
		s := summarize(api.Mutation{Type: c.typ, Payload: json.RawMessage(c.payload)})
		if !c.check(s) {
			t.Errorf("%s %s: summary %+v", c.typ, c.payload, s)
		}
		b, _ := json.Marshal(s)
		for _, secret := range []string{"Pak Budi", "rusak", "beli es", "Ani", "0812", "Bu Sari", "secret-token"} {
			if strings.Contains(string(b), secret) {
				t.Errorf("%s: summary copies %q: %s", c.typ, secret, b)
			}
		}
	}
}
