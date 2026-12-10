package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	catalog "pos/api/internal/core/catalog/api"
	"pos/api/internal/core/customers"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/storage"
	"pos/api/internal/platform/tenant"
)

// PINArgon is the cost setting of staff PIN hashes (auth.PINArgon): the seed hashes like the API.
var PINArgon = auth.PINArgon

// Seeder creates the demo data through the same layers the application uses where a domain exists
// (the catalog service, so every product also lands in change_log for the devices) and with plain
// SQL where none exists yet (accounts, staff and stock, which later issues will own).
//
// Apply only creates what is missing: running it twice changes nothing, and a value QA edited is
// not overwritten. Reset (reset.go) is the way back to the starting state.
type Seeder struct {
	Runner  *tenant.Runner
	Catalog catalog.Service
	Files   platformapi.Files // nil: no file store, so the parity demo skips pictures and the logo
	Secrets Secrets
	Argon   auth.ArgonParams // account passwords
	Now     func() time.Time
	Out     io.Writer // counts only, never a secret
	// Blobs is the object store the invoice scans are written to (the same one as Files); nil skips the sample scans.
	Blobs storage.Store
	// AccountingSecret and AccountingKeyID seal the key of the mock accounting connection (ACCOUNTING_SYNC_SECRET);
	// without the secret the connection is skipped with a notice.
	AccountingSecret []byte
	AccountingKeyID  string
}

// Apply makes sure every business of the plan exists.
func (s *Seeder) Apply(ctx context.Context) error {
	if s.Now == nil {
		s.Now = time.Now
	}
	if err := s.ensureAccounts(ctx); err != nil {
		return fmt.Errorf("accounts: %w", err)
	}
	for _, b := range plan() {
		if err := s.applyBusiness(ctx, b); err != nil {
			return fmt.Errorf("business %s (%s): %w", b.key, b.name, err)
		}
	}
	return nil
}

func (s *Seeder) say(format string, a ...any) {
	if s.Out != nil {
		fmt.Fprintf(s.Out, format+"\n", a...)
	}
}

func accountByKey(key string) (account, bool) {
	for _, a := range accounts {
		if a.key == key {
			return a, true
		}
	}
	return account{}, false
}

// ensureAccounts creates the admin accounts, verified, and brings an existing one back to the
// password in the environment (so rotating SEED_ACCOUNT_PASSWORD and running again works).
func (s *Seeder) ensureAccounts(ctx context.Context) error {
	return s.Runner.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		for _, a := range accounts {
			id := sid("user", a.key)
			var email, phone *string
			if a.email != "" {
				c, err := auth.ParseEmail(a.email)
				if err != nil {
					return fmt.Errorf("%s: %w", a.key, err)
				}
				email = &c.Value
			}
			if a.phone != "" {
				c, err := auth.ParsePhone(a.phone)
				if err != nil {
					return fmt.Errorf("%s: %w", a.key, err)
				}
				phone = &c.Value
			}

			var current string
			err := tx.QueryRow(ctx, `select password_hash from users where id = $1`, id).Scan(&current)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				hash, err := auth.HashPassword(s.Argon, s.Secrets.AccountPassword)
				if err != nil {
					return err
				}
				var emailAt, phoneAt *time.Time
				now := s.Now()
				if email != nil {
					emailAt = &now
				}
				if phone != nil {
					phoneAt = &now
				}
				_, err = tx.Exec(ctx, `
					insert into users (id, email, phone, password_hash, full_name, email_verified_at, phone_verified_at)
					values ($1, $2, $3, $4, $5, $6, $7)`,
					id, email, phone, hash, a.name, emailAt, phoneAt)
				if isUnique(err) {
					return fmt.Errorf("account %s: the e-mail or phone number belongs to a user outside the seed; remove that user or choose reset", a.key)
				}
				if err != nil {
					return err
				}
			case err != nil:
				return err
			default:
				if ok, _, verr := auth.VerifyPassword(current, s.Secrets.AccountPassword); verr != nil || !ok {
					hash, err := auth.HashPassword(s.Argon, s.Secrets.AccountPassword)
					if err != nil {
						return err
					}
					if _, err := tx.Exec(ctx, `update users set password_hash = $2 where id = $1`, id, hash); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func (s *Seeder) applyBusiness(ctx context.Context, b business) error {
	biz := sid(b.key)
	if err := s.Runner.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
		return s.ensureBusiness(ctx, tx, b, biz)
	}); err != nil {
		return err
	}
	bctx := tenant.WithBusiness(ctx, biz)
	res, err := s.ensureCatalog(bctx, b)
	if err != nil {
		return fmt.Errorf("catalog: %w", err)
	}
	if err := s.ensureModifierGroups(bctx, b); err != nil {
		return fmt.Errorf("option groups: %w", err)
	}
	var touch []uuid.UUID
	if err := s.Runner.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
		touch, err = s.ensureCatalogExtras(ctx, tx, b, biz)
		return err
	}); err != nil {
		return fmt.Errorf("stock: %w", err)
	}
	// Warning levels are part of a product on the device; tell the devices.
	if err := s.touchProducts(bctx, touch); err != nil {
		return err
	}
	s.say("%s: %d produk baru dari %d, %d kategori baru", b.name, res.products, len(b.items), res.categories)
	return s.applyParity(ctx, b, biz)
}

func (s *Seeder) ensureBusiness(ctx context.Context, tx pgx.Tx, b business, biz uuid.UUID) error {
	owner := sid("user", b.owner)
	if _, err := tx.Exec(ctx, `
		insert into businesses (id, name, business_type, plan, created_by) values ($1, $2, $3, $4, $5)
		on conflict (id) do nothing`, biz, b.name, b.kind, b.plan, owner); err != nil {
		return err
	}
	st := b.settings
	if _, err := tx.Exec(ctx, `
		insert into business_settings (business_id, tax_rate_bp, tax_inclusive, tax_includes_service, service_charge_bp,
			rounding_mode, require_shift, cash_variance_note_threshold, auto_lock_minutes, receipt_auto_print, preset)
		values ($1, $2, false, false, $3, 'none', true, $4, 10, $5, $6)
		on conflict (business_id) do nothing`,
		biz, st.taxRateBP, st.serviceBP, thresholdOrDefault(st.varianceThreshold), st.autoPrint, st.preset); err != nil {
		return err
	}

	for _, m := range [][3]string{
		{"cash", "Tunai", "cash"}, {"qris", "QRIS", "qris"}, {"card", "Kartu (EDC)", "manual"},
		{"transfer", "Transfer", "manual"}, {"receivable", "Kasbon", "receivable"},
	} {
		if _, err := tx.Exec(ctx, `insert into payment_methods (business_id, code, name, kind, sort) values ($1, $2, $3, $4,
			(select count(*) from payment_methods where business_id = $1)) on conflict (business_id, code) do nothing`,
			biz, m[0], m[1], m[2]); err != nil {
			return err
		}
	}

	for _, o := range b.outlets {
		if _, err := tx.Exec(ctx, `
			insert into outlets (id, business_id, code, name, archived_at)
			values ($1, $2, $3, $4, case when $5 then now() end) on conflict (id) do nothing`,
			sid(b.key, "outlet", o.code), biz, o.code, o.name, o.archived); err != nil {
			return err
		}
	}

	for _, p := range b.people {
		if err := s.ensureMember(ctx, tx, b, biz, p); err != nil {
			return fmt.Errorf("%s: %w", p.key, err)
		}
	}
	if err := s.ensureDevice(ctx, tx, b, biz); err != nil {
		return fmt.Errorf("device: %w", err)
	}
	for _, c := range b.customers {
		// Customers keep the phone in the customers service's own form ("0899..."), not the account
		// form ("+62..."): the admin search, the conflict check and the tablets compare that text.
		phone, ok := customers.NormalizePhone(c.phone)
		if !ok {
			return fmt.Errorf("customer %s: phone %q is not a phone number", c.key, c.phone)
		}
		var limit *int64
		if c.limit > 0 {
			limit = &c.limit
		}
		if _, err := tx.Exec(ctx, `
			insert into customers (id, business_id, name, phone, receivable_limit, created_at)
			values ($1, $2, $3, $4, $5, now())
			on conflict (id) do update set phone = excluded.phone
			where customers.phone like '+62%'`, // an older seed stored "+62...": bring it to the service's form
			sid(b.key, "customer", c.key), biz, c.name, phone, limit); err != nil {
			return err
		}
	}
	return nil
}

func thresholdOrDefault(v int64) int64 {
	if v == 0 {
		return 5000 // the table default (0011_cash_close.sql)
	}
	return v
}

// ensureMember creates a membership and keeps its PIN equal to the environment value.
func (s *Seeder) ensureMember(ctx context.Context, tx pgx.Tx, b business, biz uuid.UUID, p person) error {
	pin := s.Secrets.PIN(p.pin)
	if pin == "" {
		if p.optional {
			return nil // its PIN variable is not set: leave the person out
		}
		return fmt.Errorf("no PIN value for role %s", p.role)
	}
	id := sid(b.key, "member", p.key)

	var user *uuid.UUID
	if p.account != "" {
		if _, ok := accountByKey(p.account); !ok {
			return fmt.Errorf("unknown account %q", p.account)
		}
		u := sid("user", p.account)
		user = &u
	}

	var current *string
	err := tx.QueryRow(ctx, `select pin_hash from memberships where id = $1`, id).Scan(&current)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		hash, err := auth.HashPassword(PINArgon, pin)
		if err != nil {
			return err
		}
		status := "active"
		if p.inactive {
			status = "disabled"
		}
		_, err = tx.Exec(ctx, `
			insert into memberships (id, business_id, user_id, display_name, role, pin_hash, pin_length, pin_updated_at,
				discount_limit_bp, all_outlets, status)
			values ($1, $2, $3, $4, $5, $6, $7, now(), $8, true, $9)`,
			id, biz, user, p.name, string(p.role), hash, len(pin), discountLimitBP(p.role), status)
		return err
	case err != nil:
		return err
	}
	if current != nil {
		if ok, _, verr := auth.VerifyPassword(*current, pin); verr == nil && ok {
			return nil
		}
	}
	hash, err := auth.HashPassword(PINArgon, pin)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update memberships set pin_hash = $2, pin_length = $3, pin_updated_at = now() where id = $1`,
		id, hash, len(pin))
	return err
}

// ensureDevice pairs the demo tablet when SEED_DEVICE_TOKEN is set: the same token goes into the
// tablet's browser, and only its SHA-256 is stored here, as the pairing flow does.
func (s *Seeder) ensureDevice(ctx context.Context, tx pgx.Tx, b business, biz uuid.UUID) error {
	if !b.demoDevice || s.Secrets.DeviceToken == "" {
		return nil
	}
	var first *outlet
	for i := range b.outlets {
		if !b.outlets[i].archived {
			first = &b.outlets[i]
			break
		}
	}
	if first == nil {
		return errors.New("no active outlet to pair the demo device to")
	}
	_, err := tx.Exec(ctx, `
		insert into devices (id, business_id, outlet_id, code, name, role, platform, token_hash, paired_by)
		values ($1, $2, $3, 'K1', 'Kasir 1 (demo)', 'cashier', 'web', $4, $5)
		on conflict (id) do update set token_hash = excluded.token_hash, revoked_at = null`,
		sid(b.key, "device", "K1"), biz, sid(b.key, "outlet", first.code), auth.HashDeviceToken(s.Secrets.DeviceToken),
		sid(b.key, "member", b.owner))
	return err
}
