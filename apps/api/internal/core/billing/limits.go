package billing

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/billing/api"
	"pos/api/internal/core/billing/store"
)

// planFor reads the effective plan of the business and its limits.
func (s *Service) planFor(ctx context.Context, tx pgx.Tx, businessID uuid.UUID) (plan, *store.Queries, error) {
	q := store.New(tx)
	plans, err := loadPlans(ctx, q)
	if err != nil {
		return plan{}, nil, err
	}
	st, err := standingOf(ctx, q, businessID, s.now())
	if err != nil {
		return plan{}, nil, err
	}
	return plans[st.plan], q, nil
}

// Check implements api.Limits.
func (s *Service) Check(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, res api.Resource, outletID uuid.UUID) error {
	if !s.opt.Enforce {
		return nil // limits only inform: the usage is shown on Langganan, nothing is refused
	}
	p, q, err := s.planFor(ctx, tx, businessID)
	if err != nil {
		return err
	}
	switch res {
	case api.ResourceOutlet:
		if p.limits.MaxOutlets == nil {
			return nil
		}
		n, err := q.CountActiveOutlets(ctx, businessID)
		if err != nil {
			return fmt.Errorf("count outlets: %w", err)
		}
		if int(n) >= *p.limits.MaxOutlets {
			return api.ErrOutletLimit.WithDetail("Paket %s hanya untuk %d outlet aktif. Naikkan ke paket Tumbuh di menu Langganan untuk menambah outlet.", p.name, *p.limits.MaxOutlets)
		}
	case api.ResourceUser:
		if p.limits.MaxUsers == nil {
			return nil
		}
		// Two owners adding a user at once must not both pass: serialise on the business row, as outlets do.
		if err := q.LockBusiness(ctx, businessID); err != nil {
			return fmt.Errorf("lock business: %w", err)
		}
		n, err := q.CountActiveUsers(ctx, businessID)
		if err != nil {
			return fmt.Errorf("count users: %w", err)
		}
		if int(n) >= *p.limits.MaxUsers {
			return api.ErrUserLimit.WithDetail("Paket %s hanya untuk %d pengguna aktif, termasuk pemilik. Naikkan ke paket Tumbuh di menu Langganan, atau nonaktifkan pengguna yang tidak dipakai.", p.name, *p.limits.MaxUsers)
		}
	case api.ResourceDevice:
		if p.limits.MaxDevicesPerOutlet == nil {
			return nil
		}
		if err := q.LockBusiness(ctx, businessID); err != nil {
			return fmt.Errorf("lock business: %w", err)
		}
		n, err := q.CountCashierDevices(ctx, store.CountCashierDevicesParams{BusinessID: businessID, OutletID: outletID})
		if err != nil {
			return fmt.Errorf("count devices: %w", err)
		}
		if int(n) >= *p.limits.MaxDevicesPerOutlet {
			return api.ErrDeviceLimit.WithDetail("Paket %s hanya untuk %d perangkat kasir per outlet. Naikkan ke paket Tumbuh di menu Langganan, atau cabut perangkat yang tidak dipakai.", p.name, *p.limits.MaxDevicesPerOutlet)
		}
	default:
		return fmt.Errorf("billing: unknown resource %q", res)
	}
	return nil
}

// CheckReportFrom implements api.Limits. One day of slack absorbs the business time zone.
func (s *Service) CheckReportFrom(ctx context.Context, tx pgx.Tx, businessID uuid.UUID, from time.Time) error {
	if !s.opt.Enforce {
		return nil
	}
	p, _, err := s.planFor(ctx, tx, businessID)
	if err != nil {
		return err
	}
	if p.limits.ReportMonths == nil {
		return nil
	}
	earliest := s.now().AddDate(0, -*p.limits.ReportMonths, 0)
	if from.Before(earliest.AddDate(0, 0, -1)) {
		return api.ErrReportRange.WithDetail("Paket %s menampilkan laporan %d bulan terakhir (sejak %s). Data yang lebih lama tetap tersimpan dan bisa diekspor; naikkan ke paket Tumbuh di menu Langganan untuk melihatnya di laporan.",
			p.name, *p.limits.ReportMonths, earliest.Format("2006-01-02"))
	}
	return nil
}
