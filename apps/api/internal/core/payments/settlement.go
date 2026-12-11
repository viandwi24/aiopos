// Settlement import (PKG-03): a provider's settlement lines, from a CSV file or the adapter's API,
// stored as they came. The fee is always the provider's number; this file never computes one.

package payments

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
)

// settlementColumns is the header of the CSV file (docs/specs/payments.md PKG-03); the order is free.
var settlementColumns = []string{"provider_ref", "paid_at", "settlement_date", "gross", "fee", "net"}

func invalidLine(n int, format string, a ...any) error {
	return api.ErrSettlementInvalid.WithDetail("Baris %d: %s", n, fmt.Sprintf(format, a...))
}

// checkLine enforces what the database cannot: net is exactly gross minus fee.
func checkLine(n int, l provider.SettlementLine) error {
	switch {
	case l.ProviderRef == "" || len(l.ProviderRef) > 100:
		return invalidLine(n, "provider_ref wajib, paling panjang 100 karakter.")
	case l.Gross <= 0 || l.Gross > 2_000_000_000:
		return invalidLine(n, "gross harus lebih dari 0.")
	case l.Fee < 0 || l.Fee > l.Gross:
		return invalidLine(n, "fee harus antara 0 dan gross.")
	case l.Net != l.Gross-l.Fee:
		return invalidLine(n, "net harus sama dengan gross dikurangi fee.")
	case l.PaidAt.IsZero() || l.SettlementDate.IsZero():
		return invalidLine(n, "paid_at dan settlement_date wajib.")
	case l.PaidAt.After(time.Now().Add(24*time.Hour)) || l.PaidAt.Before(time.Now().AddDate(-1, 0, 0)):
		return invalidLine(n, "paid_at harus dalam 1 tahun terakhir dan tidak di masa depan.")
	}
	return nil
}

func parseSettlementCSV(data []byte) ([]provider.SettlementLine, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		return nil, api.ErrSettlementInvalid.WithDetail("Berkas kosong atau judul kolom tidak terbaca.")
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, name := range settlementColumns {
		if _, ok := col[name]; !ok {
			return nil, api.ErrSettlementInvalid.WithDetail("Kolom %q tidak ada. Judul yang dibutuhkan: %s.", name, strings.Join(settlementColumns, ", "))
		}
	}
	var out []provider.SettlementLine
	for line := 2; ; line++ {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, invalidLine(line, "tidak terbaca sebagai CSV.")
		}
		if len(rec) == 1 && strings.TrimSpace(rec[0]) == "" {
			continue
		}
		get := func(name string) string {
			if i := col[name]; i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		var l provider.SettlementLine
		l.ProviderRef = get("provider_ref")
		if l.PaidAt, err = time.Parse(time.RFC3339, get("paid_at")); err != nil {
			return nil, invalidLine(line, "paid_at harus berformat RFC 3339, misalnya 2026-12-08T10:15:00+07:00.")
		}
		l.PaidAt = l.PaidAt.UTC()
		if l.SettlementDate, err = time.Parse(time.DateOnly, get("settlement_date")); err != nil {
			return nil, invalidLine(line, "settlement_date harus berformat YYYY-MM-DD.")
		}
		for name, dst := range map[string]*int64{"gross": &l.Gross, "fee": &l.Fee, "net": &l.Net} {
			v := get(name)
			if v == "" || strings.Trim(v, "0123456789") != "" {
				return nil, invalidLine(line, "%s harus bilangan bulat rupiah tanpa pemisah.", name)
			}
			if *dst, err = strconv.ParseInt(v, 10, 64); err != nil {
				return nil, invalidLine(line, "%s terlalu besar.", name)
			}
		}
		if err := checkLine(line, l); err != nil {
			return nil, err
		}
		out = append(out, l)
		if len(out) > api.MaxSettlementLines {
			return nil, api.ErrSettlementInvalid.WithDetail("Paling banyak %d baris per impor.", api.MaxSettlementLines)
		}
	}
	if len(out) == 0 {
		return nil, api.ErrSettlementInvalid.WithDetail("Berkas tidak punya baris data.")
	}
	return out, nil
}

// ImportCSV implements api.Reconciliation.
func (s *IntentService) ImportCSV(ctx context.Context, businessID uuid.UUID, in api.SettlementImport, by api.Actor) (api.ImportResult, error) {
	if len(in.Data) > api.MaxSettlementBytes {
		return api.ImportResult{}, api.ErrSettlementInvalid.WithDetail("Berkas terlalu besar (paling banyak 1 MB).")
	}
	lines, err := parseSettlementCSV(in.Data)
	if err != nil {
		return api.ImportResult{}, err
	}
	return s.importLines(ctx, businessID, in.ProviderCode, api.SourceFile, lines, nil, nil, by)
}

// Pull implements api.Reconciliation: the adapter lists its own settlement for the days asked.
func (s *IntentService) Pull(ctx context.Context, businessID uuid.UUID, in api.SettlementPull, by api.Actor) (api.ImportResult, error) {
	p := s.reg.get(in.ProviderCode)
	if p == nil {
		return api.ImportResult{}, api.ErrSettlementInvalid.WithDetail("Penyedia %q tidak terdaftar.", in.ProviderCode)
	}
	if _, ok := p.(provider.SettlementSource); !ok {
		return api.ImportResult{}, api.ErrPullUnsupported
	}
	if in.From.IsZero() || in.To.IsZero() || in.To.Before(in.From) || in.To.Sub(in.From) > 92*24*time.Hour {
		return api.ImportResult{}, api.ErrSettlementInvalid.WithDetail("Rentang tanggal tidak valid (paling lama 93 hari).")
	}
	var loc *time.Location
	if err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		loc, err = businessLocation(ctx, store.New(tx), businessID)
		if err != nil {
			return err
		}
		// A provider that works through the business's account is pulled with that account (CORE-38).
		p, err = s.bind(ctx, tx, businessID, in.ProviderCode)
		return err
	}); err != nil {
		return api.ImportResult{}, err
	}
	src := p.(provider.SettlementSource)
	from := time.Date(in.From.Year(), in.From.Month(), in.From.Day(), 0, 0, 0, 0, loc).UTC()
	to := time.Date(in.To.Year(), in.To.Month(), in.To.Day()+1, 0, 0, 0, 0, loc).UTC()
	lines, err := src.FetchSettlement(ctx, provider.SettlementRequest{BusinessID: businessID, From: from, To: to})
	if err != nil {
		return api.ImportResult{}, fmt.Errorf("fetch settlement from %s: %w", in.ProviderCode, err)
	}
	for i, l := range lines {
		if err := checkLine(i+1, l); err != nil {
			return api.ImportResult{}, err
		}
	}
	if len(lines) > api.MaxSettlementLines {
		return api.ImportResult{}, api.ErrSettlementInvalid.WithDetail("Paling banyak %d baris per impor.", api.MaxSettlementLines)
	}
	end := to.Add(-time.Microsecond)
	return s.importLines(ctx, businessID, in.ProviderCode, api.SourcePull, lines, &from, &end, by)
}

func businessLocation(ctx context.Context, q *store.Queries, businessID uuid.UUID) (*time.Location, error) {
	name, err := q.GetBusinessTimezone(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("business timezone: %w", err)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.FixedZone("WIB", 7*3600), nil
	}
	return loc, nil
}

// importLines stores the lines that are new. Idempotent per (provider, provider_ref): a line already
// stored with the same numbers is a duplicate, with other numbers a conflict; neither is overwritten.
// period (from, to) is the paid_at window the import covers; nil: the earliest to the latest line.
func (s *IntentService) importLines(ctx context.Context, businessID uuid.UUID, code, source string, lines []provider.SettlementLine, from, to *time.Time, by api.Actor) (api.ImportResult, error) {
	if !by.MembershipID.Valid {
		return api.ImportResult{}, api.ErrReconActorRequired
	}
	if s.reg.get(code) == nil {
		return api.ImportResult{}, api.ErrSettlementInvalid.WithDetail("Penyedia %q tidak terdaftar di server ini.", code)
	}
	seen := map[string]provider.SettlementLine{}
	refs := make([]string, 0, len(lines))
	var minAt, maxAt time.Time
	for i, l := range lines {
		if prev, dup := seen[l.ProviderRef]; dup {
			if prev.Gross != l.Gross || prev.Fee != l.Fee || prev.Net != l.Net || !prev.SettlementDate.Equal(l.SettlementDate) {
				return api.ImportResult{}, invalidLine(i+2, "provider_ref %s muncul dua kali dengan angka berbeda.", l.ProviderRef)
			}
			continue
		}
		seen[l.ProviderRef] = l
		refs = append(refs, l.ProviderRef)
		if minAt.IsZero() || l.PaidAt.Before(minAt) {
			minAt = l.PaidAt
		}
		if l.PaidAt.After(maxAt) {
			maxAt = l.PaidAt
		}
	}
	if from == nil || to == nil {
		if maxAt.Sub(minAt) > 93*24*time.Hour {
			return api.ImportResult{}, api.ErrSettlementInvalid.WithDetail("Baris pada satu berkas harus berada dalam rentang 93 hari.")
		}
		from, to = &minAt, &maxAt
	}
	res := api.ImportResult{}
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		existing, err := q.ExistingSettlementLines(ctx, store.ExistingSettlementLinesParams{BusinessID: businessID, ProviderCode: code, Refs: refs})
		if err != nil {
			return fmt.Errorf("read settlement lines: %w", err)
		}
		have := map[string]store.ExistingSettlementLinesRow{}
		for _, e := range existing {
			have[e.ProviderRef] = e
		}
		var fresh []provider.SettlementLine
		for _, ref := range refs {
			l := seen[ref]
			e, ok := have[ref]
			switch {
			case !ok:
				fresh = append(fresh, l)
			case e.Gross == l.Gross && e.Fee == l.Fee && e.Net == l.Net && e.SettlementDate.Time.Equal(l.SettlementDate):
				res.Duplicates++
			default:
				res.Conflicts = append(res.Conflicts, ref)
			}
		}
		res.Inserted = len(fresh)
		if len(fresh) == 0 {
			return nil
		}
		batch, _ := uuid.NewV7()
		var gross, fee, net int64
		for _, l := range fresh {
			gross, fee, net = gross+l.Gross, fee+l.Fee, net+l.Net
		}
		if err := q.InsertSettlementBatch(ctx, store.InsertSettlementBatchParams{
			ID: batch, BusinessID: businessID, ProviderCode: code, Source: source, PeriodFrom: from.UTC(), PeriodTo: to.UTC(),
			LineCount: int32(len(fresh)), GrossTotal: gross, FeeTotal: fee, NetTotal: net, ImportedBy: by.MembershipID.UUID,
		}); err != nil {
			return fmt.Errorf("insert settlement batch: %w", err)
		}
		for _, l := range fresh {
			id, _ := uuid.NewV7()
			if err := q.InsertSettlementLine(ctx, store.InsertSettlementLineParams{
				ID: id, BusinessID: businessID, BatchID: batch, ProviderCode: code, ProviderRef: l.ProviderRef, PaidAt: l.PaidAt,
				SettlementDate: pgtype.Date{Time: l.SettlementDate, Valid: true}, Gross: l.Gross, Fee: l.Fee, Net: l.Net,
			}); err != nil {
				return fmt.Errorf("insert settlement line: %w", err)
			}
		}
		res.BatchID = &batch
		raw, _ := json.Marshal(map[string]any{"provider_code": code, "source": source, "inserted": res.Inserted,
			"duplicates": res.Duplicates, "conflicts": len(res.Conflicts)})
		return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: api.AuditSettlementImported,
			TargetType: pgtype.Text{String: "payment_settlement_batch", Valid: true}, TargetID: uuid.NullUUID{UUID: batch, Valid: true}, Data: raw,
		})
	})
	return res, err
}

// Batches implements api.Reconciliation.
func (s *IntentService) Batches(ctx context.Context, businessID uuid.UUID, providerCode string) ([]api.Batch, error) {
	var out []api.Batch
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		p := store.ListSettlementBatchesParams{BusinessID: businessID}
		if providerCode != "" {
			p.ProviderCode = pgtype.Text{String: providerCode, Valid: true}
		}
		rows, err := store.New(tx).ListSettlementBatches(ctx, p)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, api.Batch{ID: r.ID, ProviderCode: r.ProviderCode, Source: r.Source, PeriodFrom: r.PeriodFrom, PeriodTo: r.PeriodTo,
				LineCount: int(r.LineCount), GrossTotal: r.GrossTotal, FeeTotal: r.FeeTotal, NetTotal: r.NetTotal,
				ImportedBy: r.ImportedBy, ImportedAt: r.ImportedAt})
		}
		return nil
	})
	return out, err
}
