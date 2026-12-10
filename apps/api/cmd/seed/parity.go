package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	catalog "pos/api/internal/core/catalog/api"
	"pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/platform/tenant"
)

// The parity demo (PAR-25): the "## Data demo" sections of docs/specs and docs/specs/modules, made
// for the rich businesses ("kopi" is Kopi Senja Demo, "grosir" is Toko Grosir Demo).
//
// Pictures and the logo go through the files service and the catalog service, so they reach the
// devices. Everything else is plain SQL inside tenant.Tx (the domains have no seed-friendly service
// yet, or need services this command does not start). Every block checks whether its own rows are
// there and does nothing then, so running twice changes nothing and QA edits survive. Rows carry
// ids derived from names (sid), so reset finds exactly what apply made.
//
// No rate in here is a real tax, fee or MDR: sample values are labelled "contoh" and QRIS is the mock
// provider.

// sx runs statements and keeps the first error, so a block reads as a list.
type sx struct {
	ctx context.Context
	tx  pgx.Tx
	err error
}

func (x *sx) do(sql string, args ...any) {
	if x.err != nil {
		return
	}
	if _, err := x.tx.Exec(x.ctx, sql, args...); err != nil {
		x.err = fmt.Errorf("%s: %w", firstLine(sql), err)
	}
}

func firstLine(s string) string {
	for i, c := range s {
		if c == '\n' && i > 20 {
			return s[:i]
		}
	}
	if len(s) > 80 {
		return s[:80]
	}
	return s
}

// has reports whether a query returns a row.
func (x *sx) has(sql string, args ...any) bool {
	if x.err != nil {
		return true // stop quietly: the error is reported by the caller
	}
	var one int
	err := x.tx.QueryRow(x.ctx, "select 1 from ("+sql+") q limit 1", args...).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	if err != nil {
		x.err = fmt.Errorf("%s: %w", firstLine(sql), err)
		return true
	}
	return true
}

// uuidOf reads one id.
func (x *sx) uuidOf(sql string, args ...any) uuid.UUID {
	var id uuid.UUID
	if x.err != nil {
		return id
	}
	if err := x.tx.QueryRow(x.ctx, sql, args...).Scan(&id); err != nil {
		x.err = fmt.Errorf("%s: %w", firstLine(sql), err)
	}
	return id
}

// variant returns the default variant of a seed product.
func (x *sx) variant(b business, biz uuid.UUID, key string) uuid.UUID {
	return x.uuidOf(`select id from product_variants where business_id = $1 and product_id = $2 and is_default`,
		biz, sid(b.key, "product", key))
}

// applyParity makes the modules and the parity data of one business.
func (s *Seeder) applyParity(ctx context.Context, b business, biz uuid.UUID) error {
	if len(b.modules) > 0 {
		if err := s.Runner.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
			return ensureModules(ctx, tx, b, biz)
		}); err != nil {
			return fmt.Errorf("modules: %w", err)
		}
		s.say("%s: %d modul menyala", b.name, len(b.modules))
	}
	if b.parity == "" {
		return nil
	}
	if err := s.ensureImages(ctx, b, biz); err != nil {
		return fmt.Errorf("pictures: %w", err)
	}
	if err := s.Runner.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
		x := &sx{ctx: ctx, tx: tx}
		switch b.parity {
		case "kopi":
			if err := parityKopi(x, b, biz, s.Now()); err != nil {
				return err
			}
		case "grosir":
			if err := parityGrosir(x, b, biz, s.Now()); err != nil {
				return err
			}
		}
		return x.err
	}); err != nil {
		return fmt.Errorf("parity data: %w", err)
	}
	// The steps that go through a module's own service (each opens its own transaction).
	if err := s.ensureAccountingDemo(ctx, b, biz); err != nil {
		return err
	}
	if err := s.ensureInvoiceScans(ctx, b, biz); err != nil {
		return err
	}
	if err := s.ensureStockTransfer(ctx, b, biz); err != nil {
		return err
	}
	s.say("%s: data paritas siap", b.name)
	return nil
}

// ensureModules switches the modules on (active, not a trial) and tells the devices.
func ensureModules(ctx context.Context, tx pgx.Tx, b business, biz uuid.UUID) error {
	for _, key := range b.modules {
		tag, err := tx.Exec(ctx, `
			insert into business_modules (business_id, module_key, status, enabled_at) values ($1, $2, 'active', now())
			on conflict do nothing`, biz, key)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `insert into change_log (business_id, entity, entity_id, op) values ($1, $2, $3, 'upsert')`,
			biz, platform.ChangeEntity, platform.ChangeEntityID(biz, key)); err != nil {
			return fmt.Errorf("%s: change log: %w", key, err)
		}
	}
	return nil
}

// photoKeys are the products that get a picture (6 per business, platform spec).
func photoKeys(b business) []string {
	if b.parity == "grosir" {
		return []string{"d1", "d2", "d3", "d4", "d9", "d11"}
	}
	return []string{"p1", "p2", "p3", "p4", "p12", "p15"}
}

// ensureImages uploads the logo and six product pictures through the files service. Without a file
// store (STORAGE_DRIVER unset) there is nothing to keep them in, so the step says so and moves on.
func (s *Seeder) ensureImages(ctx context.Context, b business, biz uuid.UUID) error {
	if s.Files == nil {
		s.say("%s: foto dan logo dilewati (STORAGE_DRIVER belum diatur)", b.name)
		return nil
	}
	owner := sid(b.key, "member", b.owner)
	actor := platformapi.Actor{MembershipID: uuid.NullUUID{UUID: owner, Valid: true}}
	exists := func(id uuid.UUID) (bool, error) {
		var n int
		err := s.Runner.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from files where business_id = $1 and id = $2`, biz, id).Scan(&n)
		})
		return n > 0, err
	}

	logoID := sid(b.key, "file", "logo")
	if ok, err := exists(logoID); err != nil {
		return err
	} else if !ok {
		if _, err := s.Files.Upload(ctx, biz, platformapi.UploadFile{ID: logoID, Kind: platformapi.FileLogo, Data: demoPNG(300, palette[0], b.name)}, actor); err != nil {
			return fmt.Errorf("logo: %w", err)
		}
		if _, err := s.Files.SetLogo(ctx, biz, &logoID, actor); err != nil {
			return fmt.Errorf("set logo: %w", err)
		}
	}

	bctx := tenant.WithBusiness(ctx, biz)
	for i, key := range photoKeys(b) {
		fid := sid(b.key, "file", "product", key)
		ok, err := exists(fid)
		if err != nil {
			return err
		}
		if !ok {
			name := key
			for _, it := range b.items {
				if it.key == key {
					name = it.name
				}
			}
			if _, err := s.Files.Upload(ctx, biz, platformapi.UploadFile{ID: fid, Kind: platformapi.FileProductImage, Data: demoPNG(600, palette[(i+1)%len(palette)], name)}, actor); err != nil {
				return fmt.Errorf("picture of %s: %w", key, err)
			}
		}
		pid := sid(b.key, "product", key)
		p, err := s.Catalog.GetProduct(bctx, pid)
		if err != nil {
			return fmt.Errorf("product %s: %w", key, err)
		}
		if p.ImageFileID == nil {
			if _, err := s.Catalog.UpdateProduct(bctx, pid, "", catalog.UpdateProduct{ImageFileID: catalog.Some(&fid)}); err != nil {
				return fmt.Errorf("attach picture to %s: %w", key, err)
			}
		}
	}
	return nil
}

// daysAgo is the calendar day n days before today in Jakarta, at 00:00 (the shops of the demo are in WIB).
func daysAgo(now time.Time, n int) time.Time {
	loc := time.FixedZone("WIB", 7*3600)
	t := now.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day()-n, 0, 0, 0, 0, loc)
}
