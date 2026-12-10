package reports

import (
	"context"
	"fmt"
	"math/big"
	"sort"

	"github.com/google/uuid"

	"pos/api/internal/core/reports/api"
	"pos/api/internal/core/reports/store"
)

var _ api.Mdr = (*Service)(nil)

// MdrOf is the estimated MDR of one payment: amount x pctBP / 10000 rounded half up to a whole rupiah, plus the
// fixed fee per transaction. The rounding is per payment (the fee is charged per transaction) and the product is
// computed wide, so it cannot overflow. A payment of zero or less costs nothing.
func MdrOf(amount int64, pctBP int32, fixed int64) int64 {
	if amount <= 0 {
		return 0
	}
	p := new(big.Int).Mul(big.NewInt(amount), big.NewInt(int64(pctBP)))
	p.Add(p, big.NewInt(5000))
	p.Quo(p, big.NewInt(10000))
	return p.Int64() + fixed
}

// MdrReport implements api.Mdr. Payments are the captured ones of the range by the local day they were made on,
// for every method that can carry a fee; the rate of a day is the latest row of the owner's table not after it.
func (s *Service) MdrReport(ctx context.Context, businessID uuid.UUID, sq api.SalesQuery) (api.MdrReport, error) {
	var out api.MdrReport
	h, err := s.inRange(ctx, businessID, sq.From, sq.To, sq.Outlets, func(ctx context.Context, q *store.Queries, w window) error {
		rows, err := q.MdrPaymentGroups(ctx, store.MdrPaymentGroupsParams{BusinessID: businessID, FromTs: w.from, ToTs: w.to, OutletIds: sq.Outlets})
		if err != nil {
			return fmt.Errorf("mdr payments: %w", err)
		}
		type key struct{ day, code string }
		days := map[key]*api.MdrRow{}
		methods := map[string]*api.MdrRow{}
		order := map[string]int32{}
		add := func(row *api.MdrRow, n, gross, mdr, unrated int64) {
			row.PaymentCount += n
			row.Gross += gross
			row.Mdr += mdr
			row.Net += gross - mdr
			row.UnratedAmount += unrated
		}
		for _, r := range rows {
			day := r.Day.Time.Format("2006-01-02")
			gross := r.Amount * r.N
			var mdr, unrated int64
			if r.RateSet {
				mdr = MdrOf(r.Amount, r.PctBp, r.FixedAmount) * r.N
			} else {
				unrated = gross
			}
			k := key{day, r.MethodCode}
			d := days[k]
			if d == nil {
				d = &api.MdrRow{Date: day, MethodCode: r.MethodCode, MethodName: r.MethodName}
				days[k] = d
			}
			m := methods[r.MethodCode]
			if m == nil {
				m = &api.MdrRow{MethodCode: r.MethodCode, MethodName: r.MethodName}
				methods[r.MethodCode] = m
				order[r.MethodCode] = r.MethodSort
			}
			add(d, r.N, gross, mdr, unrated)
			add(m, r.N, gross, mdr, unrated)
			add(&out.Totals, r.N, gross, mdr, unrated)
		}
		out.Days = make([]api.MdrRow, 0, len(days))
		for _, d := range days {
			out.Days = append(out.Days, *d)
		}
		sort.Slice(out.Days, func(i, j int) bool {
			a, b := out.Days[i], out.Days[j]
			if a.Date != b.Date {
				return a.Date < b.Date
			}
			if order[a.MethodCode] != order[b.MethodCode] {
				return order[a.MethodCode] < order[b.MethodCode]
			}
			return a.MethodCode < b.MethodCode
		})
		out.Methods = make([]api.MdrRow, 0, len(methods))
		for _, m := range methods {
			out.Methods = append(out.Methods, *m)
		}
		sort.Slice(out.Methods, func(i, j int) bool {
			a, b := out.Methods[i], out.Methods[j]
			if order[a.MethodCode] != order[b.MethodCode] {
				return order[a.MethodCode] < order[b.MethodCode]
			}
			return a.MethodCode < b.MethodCode
		})
		return nil
	})
	out.Header = h
	return out, err
}
