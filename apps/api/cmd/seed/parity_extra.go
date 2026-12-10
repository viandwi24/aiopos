package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/platform"
	platformapi "pos/api/internal/core/platform/api"
	"pos/api/internal/core/stock"
	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/accounting"
	"pos/api/internal/modules/accounting/accountingsync"
	acc "pos/api/internal/modules/accounting/api"
	"pos/api/internal/modules/purchasing"
	papi "pos/api/internal/modules/purchasing/api"
	"pos/api/internal/modules/purchasing/invoiceai"
	"pos/api/internal/platform/tenant"
)

// The last parity demo pieces that go through a module's own service instead of plain SQL: the mock accounting
// connection (its key is sealed by the module), two invoice scans read by the mock reader, and a stock transfer between
// two outlets. Each step checks its own rows first and says why when it is skipped.

// seedModules answers which modules a business has on, straight from business_modules, so the module services of
// this command need none of the registry the API starts. Only ActiveKeys is used.
type seedModules struct{ platformapi.Modules }

func (seedModules) ActiveKeys(ctx context.Context, tx pgx.Tx) (map[string]bool, error) {
	rows, err := tx.Query(ctx, `select module_key from business_modules where status in ('active', 'trial')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// ensureAccountingDemo connects the sandbox accounting provider and maps the chart, so the Integrasi screen has a
// working connection. The key is sealed by the module with ACCOUNTING_SYNC_SECRET; without it nothing is stored.
func (s *Seeder) ensureAccountingDemo(ctx context.Context, b business, biz uuid.UUID) error {
	if !slices.Contains(b.modules, "finance.accounting") {
		return nil
	}
	if len(s.AccountingSecret) == 0 {
		s.say("%s: sambungan akuntansi tiruan dilewati (ACCOUNTING_SYNC_SECRET belum diatur)", b.name)
		return nil
	}
	keyID := s.AccountingKeyID
	if keyID == "" {
		keyID = "k1"
	}
	svc, err := accounting.NewService(s.Runner, seedModules{}, s.Now).WithSync(accounting.SyncOptions{
		Provider: accountingsync.Mock{Secret: []byte("seed-demo-references")}, Secret: s.AccountingSecret, KeyID: keyID,
	})
	if err != nil {
		return fmt.Errorf("accounting service: %w", err)
	}
	bctx := tenant.WithBusiness(ctx, biz)
	if _, err := svc.SyncStatus(bctx, biz); err != nil {
		return fmt.Errorf("accounting status: %w", err)
	}
	var have int
	if err := s.Runner.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from accounting_sync_connections where business_id = $1`, biz).Scan(&have)
	}); err != nil {
		return err
	}
	if have == 0 {
		actor := acc.Actor{MembershipID: uuid.NullUUID{UUID: sid(b.key, "member", b.owner), Valid: true}}
		// A demo key, not a credential of anything: the sandbox accepts any key of eight characters or more.
		if _, err := svc.SyncConnect(bctx, biz, actor, acc.SyncConnect{Label: "Akuntansi tiruan (demo)", Key: "demo-" + sid(b.key, "accounting-key").String()}); err != nil {
			return fmt.Errorf("accounting connect: %w", err)
		}
		accounts, err := svc.Accounts(bctx, biz, false) // also makes the chart of accounts
		if err != nil {
			return fmt.Errorf("accounting chart: %w", err)
		}
		puts := make([]acc.SyncMappingPut, 0, len(accounts))
		for _, a := range accounts {
			puts = append(puts, acc.SyncMappingPut{AccountID: a.ID, ExternalCode: "EXT-" + a.Code})
		}
		if len(puts) > 0 {
			if _, err := svc.SyncSetMappings(bctx, biz, puts); err != nil {
				return fmt.Errorf("accounting mappings: %w", err)
			}
		}
	}
	s.say("%s: sambungan akuntansi tiruan siap", b.name)
	return nil
}

// ensureInvoiceScans reads two sample purchase invoices with the mock reader. They stay as drafts to review: nothing is
// converted into a purchase order, so the tester does that step.
func (s *Seeder) ensureInvoiceScans(ctx context.Context, b business, biz uuid.UUID) error {
	if b.parity != "kopi" || !slices.Contains(b.modules, "inventory.purchasing") {
		return nil
	}
	if s.Files == nil || s.Blobs == nil {
		s.say("%s: faktur AI contoh dilewati (STORAGE_DRIVER belum diatur)", b.name)
		return nil
	}
	svc := purchasing.NewService(s.Runner, seedModules{}, platform.Business{}, stock.Purchases{}, nil, s.Now).
		WithInvoiceAI(invoiceai.Mock{}, s.Blobs, s.Files, 0)
	bctx := tenant.WithBusiness(ctx, biz)
	actor := papi.Actor{MembershipID: uuid.NullUUID{UUID: sid(b.key, "member", b.owner), Valid: true}}
	for i, name := range []string{"Faktur Kopi Jaya", "Faktur Gula Manis"} {
		id := sid(b.key, "invoice-scan", fmt.Sprint(i+1))
		var have int
		if err := s.Runner.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from purchasing_invoice_scans where business_id = $1 and id = $2`, biz, id).Scan(&have)
		}); err != nil {
			return err
		}
		if have > 0 {
			continue
		}
		png := demoPNG(400+i*40, palette[(i+2)%len(palette)], name)
		if _, err := svc.UploadInvoice(bctx, biz, papi.InvoiceUpload{ID: id, FileName: fmt.Sprintf("faktur-contoh-%d.png", i+1), Data: png}, actor); err != nil {
			return fmt.Errorf("invoice scan %d: %w", i+1, err)
		}
	}
	s.say("%s: dua faktur AI contoh siap (pembaca tiruan)", b.name)
	return nil
}

// ensureStockTransfer moves a little stock between the two outlets of the wholesale shop and finishes the transfer
// (sent and received), so the transfer list and both outlets' stock have something to show.
func (s *Seeder) ensureStockTransfer(ctx context.Context, b business, biz uuid.UUID) error {
	if b.parity != "grosir" {
		return nil
	}
	from, to := sid(b.key, "outlet", "TGP"), sid(b.key, "outlet", "TGC")
	id := sid(b.key, "transfer", "1")
	svc := stock.New(s.Runner)
	bctx := tenant.WithBusiness(ctx, biz)
	actor := stockapi.Actor{MembershipID: uuid.NullUUID{UUID: sid(b.key, "member", b.owner), Valid: true}}
	var have int
	if err := s.Runner.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from stock_transfers where business_id = $1 and id = $2`, biz, id).Scan(&have)
	}); err != nil {
		return err
	}
	if have > 0 {
		return nil
	}
	var lines []stockapi.TransferLineInput
	for _, l := range []struct{ key, qty string }{{"d1", "48"}, {"d4", "24"}, {"d9", "12"}} {
		var v uuid.UUID
		if err := s.Runner.Tx(ctx, biz, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select id from product_variants where business_id = $1 and product_id = $2 and is_default`,
				biz, sid(b.key, "product", l.key)).Scan(&v)
		}); err != nil {
			return fmt.Errorf("variant %s: %w", l.key, err)
		}
		lines = append(lines, stockapi.TransferLineInput{VariantID: v, Qty: l.qty})
	}
	if _, err := svc.CreateTransfer(bctx, biz, stockapi.TransferInput{ID: id, FromOutletID: from, ToOutletID: to, Note: "Stok awal cabang (demo)", Lines: lines}, nil, actor); err != nil {
		return fmt.Errorf("create transfer: %w", err)
	}
	if _, err := svc.SendReceiveTransfer(bctx, biz, id, nil, actor); err != nil {
		return fmt.Errorf("send and receive transfer: %w", err)
	}
	s.say("%s: satu transfer stok antar outlet selesai", b.name)
	return nil
}
