package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/billing/api"
	"pos/api/internal/core/billing/provider"
	"pos/api/internal/core/billing/store"
	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/platform/apperr"
)

// maxAmount keeps an invoice inside what a provider and an int64 sum can carry.
const maxAmount = 2_000_000_000

func (s *Service) audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by platform.Actor, action, target string, targetID uuid.UUID, data map[string]any) error {
	raw, _ := json.Marshal(data)
	t := pgtype.Text{String: target, Valid: target != ""}
	var tid uuid.NullUUID
	if targetID != uuid.Nil {
		tid = uuid.NullUUID{UUID: targetID, Valid: true}
	}
	if err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID,
		Action: action, TargetType: t, TargetID: tid, Data: raw,
	}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

// toInvoice converts a row; names maps a subject (plan or module key) to its display name.
func toInvoice(r store.BillingInvoice, names map[string]string) api.Invoice {
	inv := api.Invoice{
		ID: r.ID, Number: r.Number, Kind: r.Kind, Subject: r.Subject, SubjectName: names[r.Subject],
		UnitPrice: r.UnitPrice, Amount: r.Amount, Status: r.Status, Provider: r.Provider, ProviderRef: r.ProviderRef,
		IssuedAt: r.IssuedAt, PaidAt: r.PaidAt, VoidedAt: r.VoidedAt,
	}
	if inv.SubjectName == "" {
		inv.SubjectName = r.Subject
	}
	if r.Outlets.Valid {
		n := int(r.Outlets.Int32)
		inv.Outlets = &n
	}
	return inv
}

func (s *Service) invoices(rows []store.BillingInvoice, mods []platform.BusinessModule) []api.Invoice {
	names := map[string]string{api.PlanGrow: "Tumbuh"}
	for _, m := range mods {
		names[m.Key] = m.Name
	}
	out := make([]api.Invoice, 0, len(rows))
	for _, r := range rows {
		out = append(out, toInvoice(r, names))
	}
	return out
}

// subjectNames reads the module names (own transaction: call it outside Tx).
func (s *Service) subjectNames(ctx context.Context, businessID uuid.UUID) (map[string]string, error) {
	mods, err := s.modules.List(ctx, businessID)
	if err != nil {
		return nil, err
	}
	names := map[string]string{api.PlanGrow: "Tumbuh"}
	for _, m := range mods {
		names[m.Key] = m.Name
	}
	return names, nil
}

// ListInvoices implements api.Service.
func (s *Service) ListInvoices(ctx context.Context, businessID uuid.UUID) ([]api.Invoice, error) {
	names, err := s.subjectNames(ctx, businessID)
	if err != nil {
		return nil, err
	}
	var rows []store.BillingInvoice
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		rows, err = store.New(tx).ListInvoices(ctx, store.ListInvoicesParams{BusinessID: businessID, MaxRows: 50})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list invoices: %w", err)
	}
	out := make([]api.Invoice, 0, len(rows))
	for _, r := range rows {
		out = append(out, toInvoice(r, names))
	}
	return out, nil
}

// GetInvoice implements api.Service.
func (s *Service) GetInvoice(ctx context.Context, businessID, id uuid.UUID) (api.Invoice, error) {
	names, err := s.subjectNames(ctx, businessID)
	if err != nil {
		return api.Invoice{}, err
	}
	var row store.BillingInvoice
	err = s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		row, err = store.New(tx).GetInvoice(ctx, store.GetInvoiceParams{BusinessID: businessID, ID: id})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Invoice{}, api.ErrInvoiceNotFound
	}
	if err != nil {
		return api.Invoice{}, fmt.Errorf("get invoice: %w", err)
	}
	return toInvoice(row, names), nil
}

// VoidInvoice implements api.Service.
func (s *Service) VoidInvoice(ctx context.Context, businessID, id uuid.UUID, by platform.Actor) (api.Invoice, error) {
	names, err := s.subjectNames(ctx, businessID)
	if err != nil {
		return api.Invoice{}, err
	}
	var row store.BillingInvoice
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		var err error
		if row, err = q.GetInvoiceForUpdate(ctx, store.GetInvoiceForUpdateParams{BusinessID: businessID, ID: id}); err != nil {
			return err
		}
		if row.Status != api.InvoiceIssued {
			return api.ErrInvoiceNotOpen
		}
		now := s.now()
		if err := q.VoidInvoice(ctx, store.VoidInvoiceParams{BusinessID: businessID, ID: id, VoidedAt: &now}); err != nil {
			return fmt.Errorf("void invoice: %w", err)
		}
		row.Status, row.VoidedAt = api.InvoiceVoid, &now
		return s.audit(ctx, q, businessID, by, "billing.invoice_voided", "invoice", id, map[string]any{"number": row.Number})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Invoice{}, api.ErrInvoiceNotFound
	}
	if err != nil {
		return api.Invoice{}, err
	}
	return toInvoice(row, names), nil
}

// CheckoutPlan implements api.Service.
func (s *Service) CheckoutPlan(ctx context.Context, businessID uuid.UUID, by platform.Actor) (api.Invoice, bool, error) {
	return s.checkout(ctx, businessID, by, api.KindPlan, api.PlanGrow)
}

// CheckoutModule implements api.Service.
func (s *Service) CheckoutModule(ctx context.Context, businessID uuid.UUID, key string, by platform.Actor) (api.Invoice, bool, error) {
	return s.checkout(ctx, businessID, by, api.KindModule, key)
}

// invoiceTTL is how long an open invoice is honoured by checkout; after it a new checkout issues a fresh one.
const invoiceTTL = 14 * 24 * time.Hour

func (s *Service) checkout(ctx context.Context, businessID uuid.UUID, by platform.Actor, kind, subject string) (api.Invoice, bool, error) {
	if s.opt.Provider == nil {
		return api.Invoice{}, false, apperr.ErrUnavailable.WithDetail("Penagihan belum aktif di server ini.")
	}
	names, err := s.subjectNames(ctx, businessID)
	if err != nil {
		return api.Invoice{}, false, err
	}
	var (
		row     store.BillingInvoice
		created bool
	)
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		now := s.now()
		var unit int64
		var outlets pgtype.Int4
		switch kind {
		case api.KindPlan:
			plans, err := loadPlans(ctx, q)
			if err != nil {
				return err
			}
			if _, err := q.GetSubscriptionForUpdate(ctx, businessID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("lock subscription: %w", err)
			}
			st, err := standingOf(ctx, q, businessID, now)
			if err != nil {
				return err
			}
			if st.state == api.StateUnmetered {
				return api.ErrPlanActive.WithDetail("Paket Tumbuh usaha ini tidak ditagih lewat aplikasi.")
			}
			if plans[api.PlanGrow].price == nil {
				return api.ErrPriceNotSet
			}
			unit = *plans[api.PlanGrow].price
			n, err := q.CountActiveOutlets(ctx, businessID)
			if err != nil {
				return fmt.Errorf("count outlets: %w", err)
			}
			outlets = pgtype.Int4{Int32: max(n, 1), Valid: true}
		case api.KindModule:
			if err := s.modules.CheckDependencies(ctx, tx, businessID, subject); err != nil {
				return err
			}
			_, price, err := moduleTrialDays(ctx, q, subject)
			if err != nil {
				return err
			}
			if price == nil {
				return api.ErrPriceNotSet
			}
			unit = *price
		}
		count := int64(1)
		if outlets.Valid {
			count = int64(outlets.Int32)
		}
		if unit > maxAmount/count {
			return apperr.ErrValidation.WithDetail("Jumlah tagihan terlalu besar.")
		}
		// Asking again while an invoice is open returns it: one open invoice per thing bought.
		// Unless it is stale: older than invoiceTTL, or priced for another amount (the price or the outlet count
		// moved). Then it is voided and a fresh one follows; a payment that still arrives for the old one is kept
		// as an unmatched payment, never lost.
		if open, err := q.GetOpenInvoice(ctx, store.GetOpenInvoiceParams{BusinessID: businessID, Kind: kind, Subject: subject}); err == nil {
			if now.Sub(open.IssuedAt) < invoiceTTL && open.Amount == unit*count {
				row = open
				return nil
			}
			if err := q.VoidInvoice(ctx, store.VoidInvoiceParams{BusinessID: businessID, ID: open.ID, VoidedAt: &now}); err != nil {
				return fmt.Errorf("void stale invoice: %w", err)
			}
			if err := s.audit(ctx, q, businessID, by, "billing.invoice_expired", "invoice", open.ID,
				map[string]any{"number": open.Number, "amount": open.Amount, "new_amount": unit * count}); err != nil {
				return err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("open invoice: %w", err)
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		amount := unit * count
		pi, err := s.opt.Provider.CreateInvoice(ctx, provider.InvoiceRequest{InvoiceID: id, Amount: amount})
		if err != nil {
			return apperr.ErrUnavailable.WithDetail("Penyedia tagihan tidak menjawab. Coba lagi nanti.").Wrap(err)
		}
		hex := strings.ReplaceAll(id.String(), "-", "")
		number := "INV-" + now.Format("200601") + "-" + strings.ToUpper(hex[len(hex)-6:])
		_, err = q.InsertInvoice(ctx, store.InsertInvoiceParams{
			ID: id, BusinessID: businessID, Number: number, Kind: kind, Subject: subject, Outlets: outlets,
			UnitPrice: unit, Amount: amount, Provider: s.opt.Provider.Code(), ProviderRef: pi.ProviderRef, IssuedAt: now,
		})
		if errors.Is(err, pgx.ErrNoRows) { // lost a race with another checkout: that one is the open invoice
			row, err = q.GetOpenInvoice(ctx, store.GetOpenInvoiceParams{BusinessID: businessID, Kind: kind, Subject: subject})
			return err
		}
		if err != nil {
			return fmt.Errorf("insert invoice: %w", err)
		}
		if row, err = q.GetInvoice(ctx, store.GetInvoiceParams{BusinessID: businessID, ID: id}); err != nil {
			return err
		}
		created = true
		return s.audit(ctx, q, businessID, by, "billing.invoice_issued", "invoice", id,
			map[string]any{"number": number, "kind": kind, "subject": subject, "amount": amount})
	})
	if err != nil {
		return api.Invoice{}, false, err
	}
	return toInvoice(row, names), created, nil
}
