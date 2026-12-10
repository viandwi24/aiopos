// Package payments is the payments domain. Today: the payment methods a business offers at the
// till (CORE-18, docs/specs/payments.md) and how tablets receive them. Payments themselves are
// written by core/sales when a sale is pushed; QRIS intents, the provider webhook (CORE-17) and
// orphan payments (US-064) are intents.go, webhook.go and orphans.go.
package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Audit actions of the method admin (CORE-35).
const (
	AuditCreated   = "payment_method.created"
	AuditUpdated   = "payment_method.updated"
	AuditReordered = "payment_method.reordered"
)

// reserved codes belong to flows of their own (cash drawer, QRIS, receivables); a manual method
// never takes one, even when the business does not have it yet.
var reserved = map[string]bool{"cash": true, "qris": true, "receivable": true}

// Service implements api.Methods.
type Service struct {
	run *tenant.Runner
}

var _ api.Methods = (*Service)(nil)

// New returns the payment methods service.
func New(run *tenant.Runner) *Service { return &Service{run: run} }

func fromRow(id uuid.UUID, code, name, kind string, enabled bool, sort int32) api.Method {
	return api.Method{ID: id, Code: code, Name: name, Kind: kind, Enabled: enabled, Sort: sort}
}

// List implements api.Methods.
func (s *Service) List(ctx context.Context, businessID uuid.UUID) ([]api.Method, error) {
	var out []api.Method
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListMethods(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list payment methods: %w", err)
		}
		out = make([]api.Method, 0, len(rows))
		for _, r := range rows {
			out = append(out, fromRow(r.ID, r.Code, r.Name, r.Kind, r.Enabled, r.Sort))
		}
		return nil
	})
	return out, err
}

func locked(ctx context.Context, q *store.Queries, businessID uuid.UUID) ([]api.Method, error) {
	rows, err := q.ListMethodsForUpdate(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("lock payment methods: %w", err)
	}
	out := make([]api.Method, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r.ID, r.Code, r.Name, r.Kind, r.Enabled, r.Sort))
	}
	return out, nil
}

// Create implements api.Methods.
func (s *Service) Create(ctx context.Context, businessID uuid.UUID, name string, by api.Actor) (api.Method, error) {
	name, err := checkName(name)
	if err != nil {
		return api.Method{}, err
	}
	var out api.Method
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := locked(ctx, q, businessID)
		if err != nil {
			return err
		}
		if len(cur) >= api.MaxMethods {
			return api.ErrTooMany.WithDetail("Paling banyak %d metode bayar.", api.MaxMethods)
		}
		taken := map[string]bool{}
		var sort int32
		for _, m := range cur {
			taken[m.Code] = true
			sort = max(sort, m.Sort+1)
		}
		code := codeFor(name, taken)
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		n, err := q.InsertMethod(ctx, store.InsertMethodParams{ID: id, BusinessID: businessID, Code: code, Name: name, Sort: sort})
		if err != nil {
			return fmt.Errorf("insert payment method: %w", err)
		}
		if n == 0 {
			// A concurrent Create took the same code: the row lock above does not see rows inserted
			// after this statement's snapshot. Nothing was stored, so nothing may be reported.
			return apperr.ErrConflict.WithDetail("Metode bayar %q baru saja dibuat; muat ulang lalu coba lagi.", code)
		}
		out = api.Method{ID: id, Code: code, Name: name, Kind: api.KindManual, Enabled: true, Sort: sort}
		return record(ctx, q, businessID, by, AuditCreated, []api.Method{out}, map[string]any{"code": code, "name": name})
	})
	return out, err
}

// Update implements api.Methods.
func (s *Service) Update(ctx context.Context, businessID uuid.UUID, code string, patch api.MethodPatch, by api.Actor) (api.Method, error) {
	if patch.Name != nil {
		n, err := checkName(*patch.Name)
		if err != nil {
			return api.Method{}, err
		}
		patch.Name = &n
	}
	var out api.Method
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := locked(ctx, q, businessID)
		if err != nil {
			return err
		}
		at, enabled := -1, 0
		for i, m := range cur {
			if m.Code == code {
				at = i
			}
			if m.Enabled {
				enabled++
			}
		}
		if at < 0 {
			return api.ErrMethodNotFound
		}
		was := cur[at]
		next := was
		if patch.Name != nil {
			next.Name = *patch.Name
		}
		if patch.Enabled != nil {
			next.Enabled = *patch.Enabled
		}
		out = next
		if next == was {
			return nil // nothing changed: no change_log, no audit
		}
		if was.Enabled && !next.Enabled && enabled <= 1 {
			return api.ErrLastEnabled
		}
		if err := q.UpdateMethod(ctx, store.UpdateMethodParams{Name: next.Name, Enabled: next.Enabled, Sort: next.Sort, BusinessID: businessID, Code: code}); err != nil {
			return fmt.Errorf("update payment method %s: %w", code, err)
		}
		return record(ctx, q, businessID, by, AuditUpdated, []api.Method{next}, map[string]any{
			"code": code, "from": map[string]any{"name": was.Name, "enabled": was.Enabled},
			"to": map[string]any{"name": next.Name, "enabled": next.Enabled},
		})
	})
	return out, err
}

// Reorder implements api.Methods.
func (s *Service) Reorder(ctx context.Context, businessID uuid.UUID, codes []string, by api.Actor) ([]api.Method, error) {
	var out []api.Method
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := locked(ctx, q, businessID)
		if err != nil {
			return err
		}
		byCode := make(map[string]api.Method, len(cur))
		for _, m := range cur {
			byCode[m.Code] = m
		}
		if len(codes) != len(cur) {
			return api.ErrOrderMismatch
		}
		seen := map[string]bool{}
		out = make([]api.Method, 0, len(codes))
		var changed []api.Method
		for i, c := range codes {
			m, ok := byCode[c]
			if !ok || seen[c] {
				return api.ErrOrderMismatch
			}
			seen[c] = true
			if m.Sort != int32(i) {
				m.Sort = int32(i)
				if err := q.UpdateMethod(ctx, store.UpdateMethodParams{Name: m.Name, Enabled: m.Enabled, Sort: m.Sort, BusinessID: businessID, Code: c}); err != nil {
					return fmt.Errorf("reorder payment method %s: %w", c, err)
				}
				changed = append(changed, m)
			}
			out = append(out, m)
		}
		if len(changed) == 0 {
			return nil
		}
		return record(ctx, q, businessID, by, AuditReordered, changed, map[string]any{"codes": codes})
	})
	return out, err
}

// record tells the tablets (one change_log row per changed method, late in the transaction as
// 0005 asks) and writes the audit entry.
func record(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, changed []api.Method, data map[string]any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var target uuid.NullUUID
	if len(changed) == 1 {
		target = uuid.NullUUID{UUID: changed[0].ID, Valid: true}
	}
	if err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: pgtype.Text{String: api.EntityPaymentMethod, Valid: true}, TargetID: target, Data: raw,
	}); err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	for _, m := range changed {
		if err := q.InsertChangeLog(ctx, store.InsertChangeLogParams{
			BusinessID: businessID, Entity: api.EntityPaymentMethod, EntityID: m.ID, Op: "upsert",
		}); err != nil {
			return fmt.Errorf("change log: %w", err)
		}
	}
	return nil
}

func checkName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > api.MaxNameLength {
		return "", apperr.ErrValidation.WithDetail("Nama metode bayar tidak valid.").
			WithField("name", "invalid", fmt.Sprintf("Nama wajib, paling panjang %d karakter.", api.MaxNameLength))
	}
	return name, nil
}

// codeFor makes the code of a new manual method from its name: lower case letters, digits and
// underscores, starting with a letter (the payment_methods check), unique in the business.
func codeFor(name string, taken map[string]bool) string {
	var b strings.Builder
	under := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			under = false
		case !under && b.Len() > 0:
			b.WriteByte('_')
			under = true
		}
	}
	base := strings.Trim(b.String(), "_")
	if base == "" || base[0] < 'a' || base[0] > 'z' {
		base = "m_" + base
	}
	base = strings.TrimRight(base, "_")
	if len(base) < 2 {
		base = "metode"
	}
	if len(base) > 28 {
		base = strings.TrimRight(base[:28], "_")
	}
	code := base
	for i := 2; taken[code] || reserved[code]; i++ {
		code = fmt.Sprintf("%s_%d", base, i)
	}
	return code
}
