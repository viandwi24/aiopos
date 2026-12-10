// Package customers is the customers domain: customers (CORE-30) and their kasbon (CORE-20),
// docs/specs/customers.md. Devices create and change customers offline (customer.upsert) and record
// repayments (receivable.payment); the kasbon of a sale is opened by core/sales through
// customers/api. The admin reads, edits, repays and writes off through Service.
package customers

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/customers/api"
)

// NormalizePhone keeps the digits of an Indonesian phone number in one form, so one number is one
// customer however it was typed: "+62 812-3456-7890", "62812..." and "0812..." are all "0812...".
// ok is false for something that is not a phone number (fewer than 6 or more than 16 digits, or
// letters).
func NormalizePhone(s string) (phone string, ok bool) {
	var b strings.Builder
	for i, r := range strings.TrimSpace(s) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '.' || r == '(' || r == ')':
		case r == '+' && i == 0:
		default:
			return "", false
		}
	}
	d := b.String()
	if strings.HasPrefix(d, "62") {
		d = "0" + d[2:]
	}
	if len(d) < 6 || len(d) > 16 {
		return "", false
	}
	return d, true
}

// cleanName trims and checks a customer name.
func cleanName(s string) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	return s, s != "" && utf8.RuneCountInString(s) <= api.MaxNameLen
}

// cleanNote trims a note; empty means none.
func cleanNote(s string) (pgtype.Text, bool) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > api.MaxNoteLen {
		return pgtype.Text{}, false
	}
	return pgtype.Text{String: s, Valid: s != ""}, true
}

// fieldTimes is customers.field_at: when the value each column holds now was set.
type fieldTimes map[string]time.Time

func readFieldTimes(raw []byte) fieldTimes {
	ft := fieldTimes{}
	_ = json.Unmarshal(raw, &ft)
	return ft
}

func (ft fieldTimes) json() []byte {
	raw, _ := json.Marshal(ft)
	return raw
}

// newer reports whether a change made at `at` wins over the value of field (latest change wins,
// offline-sync.md section 5). A tie goes to the change that arrives later.
func (ft fieldTimes) newer(field string, at time.Time) bool {
	prev, ok := ft[field]
	return !ok || !at.Before(prev)
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	s := t.String
	return &s
}

func int8Ptr(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func datePtr(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	t := d.Time
	return &t
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func nullPtr(n uuid.NullUUID) *uuid.UUID {
	if !n.Valid {
		return nil
	}
	id := n.UUID
	return &id
}

// reviewOrder is the order of needs_review codes: the first that applies answers the mutation.
var reviewOrder = []string{
	api.ReviewRepaymentOver, api.ReviewReceivableClosed, api.ReviewCustomerMismatch, api.ReviewPhoneTaken,
	api.ReviewActorDisabled, api.ReviewActorPermission, api.ReviewMethodDisabled, api.ReviewCashInconsistent,
}

type flags []string

func (f *flags) add(code string) {
	for _, c := range *f {
		if c == code {
			return
		}
	}
	*f = append(*f, code)
}

func (f flags) sorted() []string {
	rank := map[string]int{}
	for i, c := range reviewOrder {
		rank[c] = i
	}
	out := append([]string{}, f...)
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i]] < rank[out[j]] })
	return out
}

// daysOverdue counts whole days from the due date to asOf (both dates); 0 when not yet due.
func daysOverdue(due, asOf time.Time) int {
	d := int(asOf.Sub(due).Hours() / 24)
	if d < 0 {
		return 0
	}
	return d
}
