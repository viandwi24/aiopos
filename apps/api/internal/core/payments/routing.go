// Route admin (PKG-03): which provider serves a QRIS method of a business, and the optional fallback.

package payments

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/payments/api"
	"pos/api/internal/core/payments/provider"
	"pos/api/internal/core/payments/store"
)

// providerInfos lists the registered providers; an account-bound one says whether this business has an
// active account for it (the route screen offers it only then).
func (s *IntentService) providerInfos(ctx context.Context, tx pgx.Tx, businessID uuid.UUID) []api.ProviderInfo {
	out := make([]api.ProviderInfo, 0, len(s.reg.byCode))
	for _, code := range s.reg.codes() {
		p := s.reg.get(code)
		_, settles := p.(provider.SettlementSource)
		_, bound := p.(provider.AccountBound)
		info := api.ProviderInfo{Code: code, QRIS: p.Capabilities().QRISDynamic, Cancel: p.Capabilities().Cancel,
			Settlement: settles, Default: s.reg.def != nil && s.reg.def.Code() == code, AccountBound: bound, AccountReady: true}
		if bound {
			bp, err := s.bind(ctx, tx, businessID, code)
			info.AccountReady = err == nil && bp != nil
		}
		out = append(out, info)
	}
	return out
}

func (s *IntentService) routeOf(m store.ListQRISMethodsRow, rows []store.ListRoutesRow) api.Route {
	r := api.Route{MethodCode: m.Code, MethodName: m.Name, MethodEnabled: m.Enabled, FallbackOn: api.FallbackOnFailure}
	for _, x := range rows {
		if x.MethodCode != m.Code {
			continue
		}
		if x.Priority <= 1 {
			r.Primary, r.FallbackOn = x.ProviderCode, x.FallbackOn
		} else {
			r.Fallback = x.ProviderCode
		}
	}
	switch {
	case r.Primary == "" && s.reg.def != nil:
		r.Effective = s.reg.def.Code()
	default:
		for _, code := range []string{r.Primary, r.Fallback} {
			if p := s.reg.get(code); p != nil && p.Capabilities().QRISDynamic {
				r.Effective = code
				break
			}
		}
	}
	return r
}

// Routes implements api.Routing.
func (s *IntentService) Routes(ctx context.Context, businessID uuid.UUID) (api.RoutesView, error) {
	view := api.RoutesView{}
	if s.reg.def != nil {
		view.DefaultProvider = s.reg.def.Code()
	}
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		view.Providers = s.providerInfos(ctx, tx, businessID)
		methods, err := q.ListQRISMethods(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list qris methods: %w", err)
		}
		rows, err := q.ListRoutes(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list routes: %w", err)
		}
		for _, m := range methods {
			view.Routes = append(view.Routes, s.routeOf(m, rows))
		}
		return nil
	})
	return view, err
}

func (s *IntentService) checkRouteProvider(field, code string) error {
	p := s.reg.get(code)
	if p == nil {
		return api.ErrRouteInvalid.WithDetail("Penyedia %q tidak terdaftar di server ini.", code).WithField(field, "unknown_provider", "Penyedia tidak terdaftar.")
	}
	if !p.Capabilities().QRISDynamic {
		return api.ErrRouteInvalid.WithDetail("Penyedia %q tidak mendukung QRIS dinamis.", code).WithField(field, "no_qris", "Tidak mendukung QRIS dinamis.")
	}
	return nil
}

// SetRoute implements api.Routing.
func (s *IntentService) SetRoute(ctx context.Context, businessID uuid.UUID, methodCode string, in api.RouteSet, by api.Actor) (api.Route, error) {
	if in.FallbackOn == "" {
		in.FallbackOn = api.FallbackOnFailure
	}
	if in.FallbackOn != api.FallbackOnFailure && in.FallbackOn != api.FallbackOnTimeout {
		return api.Route{}, api.ErrRouteInvalid.WithField("fallback_on", "invalid", "fallback_on: failure atau failure_or_timeout.")
	}
	if in.Primary == "" && in.Fallback != "" {
		return api.Route{}, api.ErrRouteInvalid.WithField("primary", "required", "Cadangan butuh penyedia utama.")
	}
	if in.Primary != "" {
		if err := s.checkRouteProvider("primary", in.Primary); err != nil {
			return api.Route{}, err
		}
	}
	if in.Fallback != "" {
		if err := s.checkRouteProvider("fallback", in.Fallback); err != nil {
			return api.Route{}, err
		}
		if in.Fallback == in.Primary {
			return api.Route{}, api.ErrRouteInvalid.WithField("fallback", "same_as_primary", "Cadangan harus berbeda dari penyedia utama.")
		}
	}
	if in.Fallback != "" && in.FallbackOn == api.FallbackOnTimeout && in.Primary != "" && !timeoutFallbackSafe(s.reg.get(in.Primary)) {
		return api.Route{}, api.ErrRouteInvalid.WithField("fallback_on", "timeout_unsafe",
			"Penyedia utama tidak menjamin pembatalan tagihan yang belum terbuat; pakai failure.")
	}
	var out api.Route
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		methods, err := q.ListQRISMethods(ctx, businessID)
		if err != nil {
			return fmt.Errorf("list qris methods: %w", err)
		}
		var m *store.ListQRISMethodsRow
		for i := range methods {
			if methods[i].Code == methodCode {
				m = &methods[i]
			}
		}
		if m == nil {
			return api.ErrMethodUnsupported.WithDetail("Metode %q bukan metode QRIS.", methodCode)
		}
		// A provider that works through the business's own account can be routed to only once that account is active.
		for _, code := range []string{in.Primary, in.Fallback} {
			if _, bound := s.reg.get(code).(provider.AccountBound); code != "" && bound {
				if _, err := s.bind(ctx, tx, businessID, code); err != nil {
					return err
				}
			}
		}
		if err := q.DeleteRoutesForMethod(ctx, store.DeleteRoutesForMethodParams{BusinessID: businessID, MethodCode: methodCode}); err != nil {
			return fmt.Errorf("clear routes: %w", err)
		}
		for i, code := range []string{in.Primary, in.Fallback} {
			if code == "" {
				continue
			}
			if err := q.InsertRoute(ctx, store.InsertRouteParams{BusinessID: businessID, MethodCode: methodCode,
				ProviderCode: code, Priority: int16(i + 1), FallbackOn: in.FallbackOn}); err != nil {
				return fmt.Errorf("insert route: %w", err)
			}
		}
		raw, err := json.Marshal(map[string]any{"method_code": methodCode, "primary": in.Primary, "fallback": in.Fallback, "fallback_on": in.FallbackOn})
		if err != nil {
			return err
		}
		if err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: api.AuditRouteChanged,
			TargetType: pgtype.Text{String: api.EntityPaymentMethod, Valid: true}, Data: raw,
		}); err != nil {
			return fmt.Errorf("audit: %w", err)
		}
		rows, err := q.ListRoutes(ctx, businessID)
		if err != nil {
			return err
		}
		out = s.routeOf(*m, rows)
		return nil
	})
	return out, err
}
