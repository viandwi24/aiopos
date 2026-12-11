package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Settlement pull (docs/research/piti-gateway.md sections 3 and 5): GET /v1/settlements (cursor pages,
// limit 1..100, starting_after) and GET /v1/settlements/{id}/payments. Piti's numbers are copied, never
// computed: amount is the gross of a payment, fee is NEGATIVE in Piti ("fee: Negative") and positive in our
// SettlementLine, net is Piti's own amount + fee + refunded. A line whose booked refunds are not zero is
// reported without them (gross - fee): the refund is not part of the payment's settlement line in our model.
// Piti's settlement payment has no paid_at, so the time comes from GET /v1/payments?paid_gte&paid_lt.
// Unverified in the docs: whether the Piti-Merchant header scopes the settlement endpoints of a sub-merchant
// (the docs say the platform key acts for any sub-merchant with that header; settlements are not named).

const (
	pitiPageSize = 100
	pitiMaxPages = 50 // 5,000 rows per call; a bigger range is pulled in several calls
)

type pitiPage[T any] struct {
	Data    []T  `json:"data"`
	HasMore bool `json:"has_more"`
}

// FetchSettlement lists the settled payments whose payment time falls in [req.From, req.To).
func (p *Piti) FetchSettlement(ctx context.Context, req SettlementRequest) ([]SettlementLine, error) {
	if !p.bound {
		return nil, fmt.Errorf("%w: piti is not bound to an account", ErrNotConfigured)
	}
	// 1. When each payment of the range was paid.
	paidAt := map[string]time.Time{}
	after := ""
	for page := 0; ; page++ {
		if page >= pitiMaxPages {
			return nil, fmt.Errorf("piti: more than %d pages of payments; ask for a shorter range", pitiMaxPages)
		}
		q := url.Values{"status": {"paid"}, "limit": {strconv.Itoa(pitiPageSize)},
			"paid_gte": {req.From.UTC().Format(time.RFC3339)}, "paid_lt": {req.To.UTC().Format(time.RFC3339)}}
		if after != "" {
			q.Set("starting_after", after)
		}
		var pg pitiPage[pitiPayment]
		if err := p.do(ctx, call{method: http.MethodGet, path: "/v1/payments", query: q}, &pg); err != nil {
			return nil, err
		}
		for _, x := range pg.Data {
			if x.PaidAt != nil {
				paidAt[x.ID] = x.PaidAt.UTC()
			}
		}
		if !pg.HasMore || len(pg.Data) == 0 {
			break
		}
		after = pg.Data[len(pg.Data)-1].ID
	}
	if len(paidAt) == 0 {
		return nil, nil
	}

	// 2. The paid settlements, and the payments of each that belong to the range. Piti lists them newest first and has no
	// date filter; a payment is settled on or after the day it was paid, so a settlement dated before the earliest
	// paid day of the range (and every one after it in the list) cannot hold any of them: stop there.
	earliest := time.Time{}
	for _, at := range paidAt {
		if earliest.IsZero() || at.Before(earliest) {
			earliest = at
		}
	}
	earliest = time.Date(earliest.Year(), earliest.Month(), earliest.Day(), 0, 0, 0, 0, time.UTC)
	older := false
	var out []SettlementLine
	after = ""
	for page := 0; ; page++ {
		if page >= pitiMaxPages {
			return nil, fmt.Errorf("piti: more than %d pages of settlements", pitiMaxPages)
		}
		q := url.Values{"limit": {strconv.Itoa(pitiPageSize)}}
		if after != "" {
			q.Set("starting_after", after)
		}
		var pg pitiPage[struct {
			ID         string `json:"id"`
			Status     string `json:"status"`
			SettleDate string `json:"settle_date"`
		}]
		if err := p.do(ctx, call{method: http.MethodGet, path: "/v1/settlements", query: q}, &pg); err != nil {
			return nil, err
		}
		for _, st := range pg.Data {
			day, err := time.Parse(time.DateOnly, st.SettleDate)
			if err != nil {
				return nil, fmt.Errorf("piti: settlement %s has settle_date %q", st.ID, st.SettleDate)
			}
			if day.Before(earliest.AddDate(0, 0, -1)) { // a day of slack for the zone of settle_date
				older = true
				break
			}
			if st.Status != "paid" {
				continue // pending or failed: not settled money yet
			}
			lines, err := p.settlementPayments(ctx, st.ID, day, paidAt)
			if err != nil {
				return nil, err
			}
			out = append(out, lines...)
		}
		if older || !pg.HasMore || len(pg.Data) == 0 {
			break
		}
		after = pg.Data[len(pg.Data)-1].ID
	}
	return out, nil
}

func (p *Piti) settlementPayments(ctx context.Context, id string, day time.Time, paidAt map[string]time.Time) ([]SettlementLine, error) {
	var out []SettlementLine
	after := ""
	for page := 0; ; page++ {
		if page >= pitiMaxPages {
			return nil, fmt.Errorf("piti: more than %d pages in settlement %s", pitiMaxPages, id)
		}
		q := url.Values{"limit": {strconv.Itoa(pitiPageSize)}}
		if after != "" {
			q.Set("starting_after", after)
		}
		var pg pitiPage[struct {
			PaymentID string `json:"payment_id"`
			Amount    int64  `json:"amount"`
			Fee       int64  `json:"fee"`
		}]
		if err := p.do(ctx, call{method: http.MethodGet, path: "/v1/settlements/" + id + "/payments", query: q}, &pg); err != nil {
			return nil, err
		}
		for _, x := range pg.Data {
			at, ok := paidAt[x.PaymentID]
			if !ok || x.Amount <= 0 {
				continue // not in the range, or only a later refund is booked here
			}
			fee := -x.Fee
			out = append(out, SettlementLine{ProviderRef: x.PaymentID, PaidAt: at, SettlementDate: day, Gross: x.Amount, Fee: fee, Net: x.Amount - fee})
		}
		if !pg.HasMore || len(pg.Data) == 0 {
			break
		}
		after = pg.Data[len(pg.Data)-1].PaymentID
	}
	return out, nil
}
