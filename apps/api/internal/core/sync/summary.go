package sync

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/core/sync/api"
)

// summarize keeps what the owner needs to recognise a rejected or flagged mutation (US-143): ids to
// link to, the receipt number, amounts and counts, reason codes. It reads well-known field names of
// the payloads (docs/architecture/offline-sync.md section 3) without knowing any business rule, and
// copies nothing else: names, notes, phone numbers and receipt tokens never reach the summary.
// A payload it cannot read gives an empty summary, not an error.
func summarize(m api.Mutation) api.Summary {
	s := api.Summary{ActorID: m.ActorID}
	if !m.CreatedAt.IsZero() {
		t := m.CreatedAt.UTC().Truncate(time.Millisecond)
		s.CreatedAt = &t
	}
	if len(m.Payload) == 0 {
		return s
	}
	dec := json.NewDecoder(bytes.NewReader(m.Payload))
	dec.UseNumber() // money stays an integer
	var p map[string]any
	if err := dec.Decode(&p); err != nil {
		return s
	}
	order := obj(p, "order")
	refund := obj(p, "refund")
	shift := obj(p, "shift")

	s.OrderID = firstID(str(order, "id"), str(p, "order_id"), str(refund, "order_id"))
	s.OrderNumber = clip(firstStr(str(order, "number"), str(p, "order_number")), 64)
	s.ShiftID = firstID(str(p, "shift_id"), str(order, "shift_id"), str(refund, "shift_id"), str(shift, "id"))
	s.RefundID = firstID(str(refund, "id"))
	s.CustomerID = firstID(str(p, "customer_id"), str(order, "customer_id"))
	s.VariantID = firstID(str(p, "variant_id"))
	switch m.Type {
	case "customer.upsert":
		s.CustomerID = firstID(str(p, "id"))
	case "cash.movement", "stock.adjust":
		s.EntityID = firstID(str(p, "id"))
	}

	s.Total = firstInt(num(order, "total"), num(refund, "total"), num(p, "amount"), num(p, "counted_cash"), num(shift, "opening_cash"))
	s.QtyDelta = shaped(qtyRe, str(p, "qty_delta"), 20)
	// Reason fields are codes in every known payload; a rejected payload may carry anything, so only a
	// code-shaped value is kept (free text such as a note typed into the wrong field is dropped).
	s.Reason = shaped(codeRe, firstStr(str(p, "reason_code"), str(refund, "reason_code"), str(p, "reason"), str(p, "kind")), 40)

	lines := firstLen(arr(p, "lines"), arr(p, "ops"), arr(p, "line_ids"), arr(p, "children"))
	if lines > 0 {
		s.Lines = &lines
	}
	pays := arr(p, "payments")
	if one := obj(p, "payment"); one != nil {
		pays = append(pays, one)
	}
	if len(pays) > 0 {
		n := len(pays)
		s.Payments = &n
		var paid int64
		ok := true
		methods := map[string]bool{}
		for _, raw := range pays {
			pm, _ := raw.(map[string]any)
			if v := num(pm, "amount"); v != nil {
				paid += *v
			} else {
				ok = false
			}
			if c := shaped(codeRe, str(pm, "method_code"), 40); c != "" {
				methods[c] = true
			}
		}
		if ok {
			s.Paid = &paid
		}
		for c := range methods {
			s.Methods = append(s.Methods, c)
		}
		sort.Strings(s.Methods)
	}
	return s
}

// encodeSummary is the summary column: json, never null for a new receipt.
func encodeSummary(m api.Mutation) []byte {
	b, err := json.Marshal(summarize(m))
	if err != nil {
		return nil
	}
	return b
}

func obj(m map[string]any, k string) map[string]any {
	if m == nil {
		return nil
	}
	v, _ := m[k].(map[string]any)
	return v
}

func arr(m map[string]any, k string) []any {
	if m == nil {
		return nil
	}
	v, _ := m[k].([]any)
	return v
}

func str(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	v, _ := m[k].(string)
	return v
}

func num(m map[string]any, k string) *int64 {
	if m == nil {
		return nil
	}
	n, ok := m[k].(json.Number)
	if !ok {
		return nil
	}
	v, err := n.Int64()
	if err != nil {
		return nil
	}
	return &v
}

func firstID(vs ...string) *uuid.UUID {
	for _, v := range vs {
		if id, err := uuid.Parse(v); err == nil && id != uuid.Nil {
			return &id
		}
	}
	return nil
}

func firstStr(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstInt(vs ...*int64) *int64 {
	for _, v := range vs {
		if v != nil {
			return v
		}
	}
	return nil
}

func firstLen(vs ...[]any) int {
	for _, v := range vs {
		if len(v) > 0 {
			return len(v)
		}
	}
	return 0
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

var (
	codeRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	qtyRe  = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
)

// shaped keeps s only when it matches re and is at most n bytes long; otherwise "".
func shaped(re *regexp.Regexp, s string, n int) string {
	if len(s) > n || !re.MatchString(s) {
		return ""
	}
	return s
}
