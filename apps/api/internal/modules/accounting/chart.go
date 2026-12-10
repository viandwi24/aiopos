package accounting

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/accounting/api"
	"pos/api/internal/modules/accounting/store"
)

// defaultAccount is one account of the chart every business starts with.
type defaultAccount struct {
	Key, Code, Name, Type string
}

// defaultChart is a simple chart for a small business. Names are plain Indonesian; the owner may rename
// them. The tax account is deliberately generic: how a tax is booked is for the owner's consultant to
// confirm (docs/PROJECT.md, assumptions of MOD-09), it is not decided here.
var defaultChart = []defaultAccount{
	{api.KeyCash, "1-1000", "Kas", api.TypeAsset},
	{api.KeyBank, "1-1100", "Bank / QRIS / EDC", api.TypeAsset},
	{api.KeyReceivable, "1-1200", "Piutang (kasbon pelanggan)", api.TypeAsset},
	{api.KeyInventory, "1-1300", "Persediaan", api.TypeAsset},
	{api.KeyPayable, "2-1000", "Hutang supplier", api.TypeLiability},
	{api.KeyTaxPayable, "2-1100", "Pajak keluaran / pajak terutang", api.TypeLiability},
	{api.KeyServicePayable, "2-1200", "Biaya layanan terutang", api.TypeLiability},
	{api.KeyEquity, "3-1000", "Modal pemilik", api.TypeEquity},
	{api.KeySales, "4-1000", "Pendapatan penjualan", api.TypeRevenue},
	{api.KeyDiscount, "4-1100", "Diskon penjualan", api.TypeRevenue},
	{api.KeyReturns, "4-1200", "Retur penjualan (refund)", api.TypeRevenue},
	{api.KeyCOGS, "5-1000", "Harga pokok penjualan (HPP)", api.TypeCOGS},
	{api.KeyOpex, "6-1000", "Beban operasional", api.TypeExpense},
	{api.KeyReturnLoss, "6-1100", "Beban barang retur tidak kembali ke stok", api.TypeExpense},
	{api.KeyBadDebt, "6-1200", "Beban piutang tak tertagih", api.TypeExpense},
	{api.KeyCashVariance, "6-1300", "Selisih kas shift", api.TypeExpense},
	{api.KeyRounding, "6-1400", "Pembulatan dan selisih pembayaran", api.TypeExpense},
}

// books is what every writer needs: when recording started and the id of each system account.
type books struct {
	start time.Time
	ids   map[string]uuid.UUID
}

// id returns the account of a system key; a missing one is a bug or a half-seeded chart.
func (b *books) id(key string) (uuid.UUID, error) {
	id, ok := b.ids[key]
	if !ok {
		return uuid.Nil, fmt.Errorf("accounting: system account %q is missing", key)
	}
	return id, nil
}

// accountID derives the id of a seeded account, so two transactions seeding at once agree.
func accountID(businessID uuid.UUID, key string) uuid.UUID {
	return uuid.NewSHA1(businessID, []byte("finance.accounting:account:"+key))
}

// setup returns the books of a business, creating the settings row and seeding the chart on first
// use. It must run in a write transaction. start_at is the moment the module was switched on
// (business_modules.enabled_at the first time), or now when that is unknown: events before it are
// not journaled (spec "Mulai dicatat").
func setup(ctx context.Context, q *store.Queries, businessID uuid.UUID, now time.Time) (*books, error) {
	st, err := q.GetSettings(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		start, eerr := q.ModuleEnabledAt(ctx, store.ModuleEnabledAtParams{BusinessID: businessID, ModuleKey: api.Key})
		if eerr != nil {
			start = now
		}
		if err := q.InsertSettings(ctx, store.InsertSettingsParams{BusinessID: businessID, StartAt: start}); err != nil {
			return nil, fmt.Errorf("accounting: settings: %w", err)
		}
		st, err = q.GetSettings(ctx, businessID)
	}
	if err != nil {
		return nil, fmt.Errorf("accounting: settings: %w", err)
	}
	ids, err := systemIDs(ctx, q, businessID)
	if err != nil {
		return nil, err
	}
	if len(ids) < len(defaultChart) {
		for _, a := range defaultChart {
			if err := q.SeedAccount(ctx, store.SeedAccountParams{
				ID: accountID(businessID, a.Key), BusinessID: businessID, Code: a.Code, Name: a.Name, Type: a.Type,
				SystemKey: textOf(a.Key),
			}); err != nil {
				return nil, fmt.Errorf("accounting: seed %s: %w", a.Key, err)
			}
		}
		if ids, err = systemIDs(ctx, q, businessID); err != nil {
			return nil, err
		}
	}
	return &books{start: st.StartAt, ids: ids}, nil
}

func systemIDs(ctx context.Context, q *store.Queries, businessID uuid.UUID) (map[string]uuid.UUID, error) {
	rows, err := q.SystemAccounts(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("accounting: system accounts: %w", err)
	}
	ids := make(map[string]uuid.UUID, len(rows))
	for _, r := range rows {
		ids[r.SystemKey.String] = r.ID
	}
	return ids, nil
}
