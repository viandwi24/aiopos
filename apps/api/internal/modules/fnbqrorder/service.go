package fnbqrorder

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	paymentsapi "pos/api/internal/core/payments/api"
	platform "pos/api/internal/core/platform/api"
	salesapi "pos/api/internal/core/sales/api"
	"pos/api/internal/modules/fnbqrorder/api"
	"pos/api/internal/modules/fnbqrorder/store"
	"pos/api/internal/platform/tenant"
)

// Service is the guest side and the admin side of the module. It implements api.Public and api.Admin.
type Service struct {
	run     *tenant.Runner
	modules platform.Modules
	now     func() time.Time
	// For "bayar sekarang" (PAR-11); all nil when the wiring has no payment provider, which turns the mode off.
	charges  paymentsapi.GuestCharges
	intents  paymentsapi.Intents
	settings platform.Settings
}

// Option wires the optional collaborators of the service.
type Option func(*Service)

// WithPayments gives the service the QRIS flow of core/payments for pay-now orders (charges makes the intent, intents
// reads and simulates it) and the settings that give the rates a total needs.
func WithPayments(charges paymentsapi.GuestCharges, intents paymentsapi.Intents, settings platform.Settings) Option {
	return func(s *Service) { s.charges, s.intents, s.settings = charges, intents, settings }
}

var (
	_ api.Public = (*Service)(nil)
	_ api.Admin  = (*Service)(nil)
)

// NewService returns the service; now may be nil.
func NewService(run *tenant.Runner, modules platform.Modules, now func() time.Time, opts ...Option) *Service {
	if now == nil {
		now = time.Now
	}
	s := &Service{run: run, modules: modules, now: now}
	for _, o := range opts {
		o(s)
	}
	return s
}

// payNowReady says the pay-now mode can be used: a provider is configured and the wiring is complete.
func (s *Service) payNowReady() bool {
	return s.charges != nil && s.intents != nil && s.settings != nil && s.charges.Enabled()
}

// effectivePayMode is the mode a guest gets: "now" only while it can work (a provider that went away turns it back to later).
func (s *Service) effectivePayMode(saved string) string {
	if saved == api.PayNow && s.payNowReady() {
		return api.PayNow
	}
	return api.PayLater
}

// ttlExpired says whether a token rotated at `rotated` is past a lifetime of ttl hours (0: never).
func ttlExpired(ttl int, rotated, now time.Time) bool {
	return ttl > 0 && now.After(rotated.Add(time.Duration(ttl)*time.Hour))
}

var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// NewToken makes a QR token: 16 random bytes as 22 characters of base64url.
func NewToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

// clean trims, drops control and invisible format characters and cuts nothing: a too long text is an error of the caller.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		// Control characters, and format characters (zero width, bidi overrides: U+200B-200F, 202A-202E, 2066-2069)
		// that would reorder the label the cashier reads.
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func tooLong(s string, max int) bool { return utf8.RuneCountInString(s) > max }

// place is where a token leads.
type place struct {
	businessID uuid.UUID
	tableID    uuid.UUID
	rotatedAt  time.Time
}

// find resolves a token to its table. Format first (no database for junk), then the lookup policy.
// Unknown, rotated away: ErrNotFound.
func (s *Service) find(ctx context.Context, token string) (place, error) {
	if !tokenPattern.MatchString(token) {
		return place{}, api.ErrNotFound
	}
	var p place
	err := s.run.LookupTx(ctx, tenant.Lookup{QRToken: token}, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).FindTableByToken(ctx, token)
		if err != nil {
			return err
		}
		p = place{businessID: row.BusinessID, tableID: row.TableID, rotatedAt: row.RotatedAt}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return place{}, api.ErrNotFound
	}
	return p, err
}

// on says whether the module (and the table module it needs) is on. Off looks like an unknown QR to a
// guest: nothing about the business leaks.
func (s *Service) on(ctx context.Context, tx pgx.Tx) error {
	keys, err := s.modules.ActiveKeys(ctx, tx)
	if err != nil {
		return err
	}
	if !keys[api.Key] || !keys[api.DependsOn] {
		return api.ErrNotActive
	}
	return nil
}

// Menu implements api.Public.
func (s *Service) Menu(ctx context.Context, token string) (api.Menu, error) {
	p, err := s.find(ctx, token)
	if err != nil {
		return api.Menu{}, err
	}
	ctx = tenant.WithBusiness(ctx, p.businessID)
	var out api.Menu
	err = s.run.ReadTx(ctx, p.businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.on(ctx, tx); err != nil {
			return api.ErrNotFound
		}
		q := store.New(tx)
		info, err := q.GetTableInfo(ctx, store.GetTableInfoParams{BusinessID: p.businessID, TableID: p.tableID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && info.Gone) {
			return api.ErrNotFound
		}
		if err != nil {
			return err
		}
		cfg, err := q.GetQrSettings(ctx, p.businessID)
		if err != nil {
			return err
		}
		if ttlExpired(int(cfg.TokenTtlHours), p.rotatedAt, s.now()) {
			return api.ErrExpired // before anything of the business is read
		}
		out = api.Menu{BusinessName: info.BusinessName, OutletName: info.OutletName, TableName: info.TableName,
			Accepting: cfg.Accepting, PayMode: s.effectivePayMode(cfg.PayMode)}
		if !cfg.Accepting {
			return nil // closed: the page says so; no need to send the catalog
		}
		return s.loadMenu(ctx, q, p.businessID, info.OutletID, cfg.CategoryFilter, &out)
	})
	return out, err
}

func (s *Service) loadMenu(ctx context.Context, q *store.Queries, businessID, outletID uuid.UUID, onlyChosen bool, out *api.Menu) error {
	cats, err := q.MenuCategories(ctx, store.MenuCategoriesParams{BusinessID: businessID, CategoryFilter: onlyChosen})
	if err != nil {
		return err
	}
	out.Categories = make([]api.MenuCategory, 0, len(cats))
	for _, c := range cats {
		out.Categories = append(out.Categories, api.MenuCategory{ID: c.ID, Name: c.Name})
	}
	prods, err := q.MenuProducts(ctx, store.MenuProductsParams{BusinessID: businessID, CategoryFilter: onlyChosen})
	if err != nil {
		return err
	}
	vars, err := q.MenuVariants(ctx, store.MenuVariantsParams{BusinessID: businessID, OutletID: outletID})
	if err != nil {
		return err
	}
	groups, err := q.MenuGroups(ctx, businessID)
	if err != nil {
		return err
	}
	mods, err := q.MenuModifiers(ctx, businessID)
	if err != nil {
		return err
	}
	options := map[uuid.UUID][]api.MenuOption{}
	for _, m := range mods {
		options[m.GroupID] = append(options[m.GroupID], api.MenuOption{ID: m.ID, Name: m.Name, PriceDelta: m.PriceDelta})
	}
	groupsOf := map[uuid.UUID][]api.MenuGroup{}
	for _, g := range groups {
		if len(options[g.ID]) == 0 {
			continue
		}
		groupsOf[g.ProductID] = append(groupsOf[g.ProductID], api.MenuGroup{
			ID: g.ID, Name: g.Name, MinSelect: int(g.MinSelect), MaxSelect: int(g.MaxSelect), Options: options[g.ID],
		})
	}
	variantsOf := map[uuid.UUID][]api.MenuVariant{}
	for _, v := range vars {
		variantsOf[v.ProductID] = append(variantsOf[v.ProductID], api.MenuVariant{ID: v.ID, Name: v.Name, Price: v.Price})
	}
	out.Products = make([]api.MenuProduct, 0, len(prods))
	for _, pr := range prods {
		if len(variantsOf[pr.ID]) == 0 {
			continue
		}
		mp := api.MenuProduct{ID: pr.ID, Name: pr.Name, Variants: variantsOf[pr.ID], Groups: groupsOf[pr.ID]}
		if mp.Groups == nil {
			mp.Groups = []api.MenuGroup{}
		}
		if pr.CategoryID.Valid {
			id := pr.CategoryID.UUID
			mp.CategoryID = &id
		}
		out.Products = append(out.Products, mp)
	}
	return nil
}

// validate checks the shape of a submitted order before the database is touched.
func validate(in *api.NewOrder) error {
	if in.ID == uuid.Nil {
		return api.ErrInvalid.WithDetail("id wajib.")
	}
	in.CustomerName, in.Note = clean(in.CustomerName), clean(in.Note)
	if tooLong(in.CustomerName, api.MaxCustomerName) || tooLong(in.Note, api.MaxOrderNote) {
		return api.ErrInvalid.WithDetail("Nama paling panjang %d dan catatan %d karakter.", api.MaxCustomerName, api.MaxOrderNote)
	}
	if len(in.Lines) == 0 || len(in.Lines) > api.MaxLines {
		return api.ErrInvalid.WithDetail("Pesanan harus berisi 1 sampai %d baris.", api.MaxLines)
	}
	total := 0
	for i := range in.Lines {
		l := &in.Lines[i]
		l.Note = clean(l.Note)
		if l.VariantID == uuid.Nil || l.Qty < 1 || l.Qty > api.MaxQtyPerLine || len(l.ModifierIDs) > api.MaxModifiers || tooLong(l.Note, api.MaxLineNote) {
			return api.ErrInvalid.WithDetail("Baris %d tidak valid (jumlah 1 sampai %d, catatan paling panjang %d karakter).", i+1, api.MaxQtyPerLine, api.MaxLineNote)
		}
		total += l.Qty
	}
	if total > api.MaxQtyTotal {
		return api.ErrInvalid.WithDetail("Paling banyak %d porsi sekali pesan.", api.MaxQtyTotal)
	}
	return nil
}

// Submit implements api.Public.
func (s *Service) Submit(ctx context.Context, token string, in api.NewOrder) (api.Placed, error) {
	if err := validate(&in); err != nil {
		return api.Placed{}, err
	}
	p, err := s.find(ctx, token)
	if err != nil {
		return api.Placed{}, err
	}
	ctx = tenant.WithBusiness(ctx, p.businessID)
	// The business rates for a pay-now total are read before the transaction (they come from another domain and
	// open their own); only needed while pay-now can work.
	var rates salesapi.Rates
	if s.payNowReady() {
		if rates, err = s.rates(ctx, p.businessID); err != nil {
			return api.Placed{}, err
		}
	}
	var (
		out    api.Placed
		charge *pendingCharge
	)
	err = s.run.Tx(ctx, p.businessID, func(ctx context.Context, tx pgx.Tx) error {
		charge = nil
		if err := s.on(ctx, tx); err != nil {
			return api.ErrNotFound
		}
		q := store.New(tx)
		info, err := q.GetTableInfo(ctx, store.GetTableInfoParams{BusinessID: p.businessID, TableID: p.tableID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && info.Gone) {
			return api.ErrNotFound
		}
		if err != nil {
			return err
		}
		// The same id again (a double tap, a retry after a lost answer) is the same request, even after the QR expired.
		if _, err := q.GetQrOrder(ctx, store.GetQrOrderParams{BusinessID: p.businessID, ID: in.ID}); err == nil {
			got, err := s.placed(ctx, q, p, in.ID)
			out = got
			return err
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		cfg, err := q.GetQrSettings(ctx, p.businessID)
		if err != nil {
			return err
		}
		if ttlExpired(int(cfg.TokenTtlHours), p.rotatedAt, s.now()) {
			return api.ErrExpired
		}
		if !cfg.Accepting {
			return api.ErrClosed
		}
		// One submit at a time per table, so two parallel requests cannot both see 4 waiting and both insert.
		if err := q.LockQrTable(ctx, store.LockQrTableParams{BusinessID: p.businessID, TableID: p.tableID}); err != nil {
			return err
		}
		waiting, err := q.CountPendingOfTable(ctx, store.CountPendingOfTableParams{
			BusinessID: p.businessID, TableID: nullUUID(p.tableID), Since: s.now().Add(-api.PendingWindow),
		})
		if err != nil {
			return err
		}
		if waiting >= api.MaxPendingPerTable {
			return api.ErrPendingLimit.WithDetail("Meja ini masih punya %d pesanan yang menunggu kasir. Tunggu atau panggil pelayan.", waiting)
		}
		lines, subtotal, err := priceLines(ctx, q, p.businessID, info.OutletID, in.Lines, true)
		if err != nil {
			return err
		}
		ins := store.InsertQrOrderParams{
			ID: in.ID, BusinessID: p.businessID, OutletID: info.OutletID, TableID: nullUUID(p.tableID),
			CustomerName: text(in.CustomerName), Note: text(in.Note), Subtotal: subtotal,
			PayMode: api.PayLater, PaymentStatus: api.PaymentNone,
		}
		if s.effectivePayMode(cfg.PayMode) == api.PayNow {
			if charge, err = s.quote(ctx, q, p.businessID, info.OutletID, lines, rates, &ins); err != nil {
				return err
			}
		}
		n, err := q.InsertQrOrder(ctx, ins)
		if err != nil {
			return err
		}
		if n == 0 { // the id belongs to a request of another place (a guessed or reused id): not ours
			return api.ErrInvalid.WithDetail("id sudah dipakai.")
		}
		for i, l := range lines {
			lineID, err := uuid.NewV7()
			if err != nil {
				return err
			}
			mods, err := marshalMods(l.modifiers)
			if err != nil {
				return err
			}
			if err := q.InsertQrLine(ctx, store.InsertQrLineParams{
				ID: lineID, BusinessID: p.businessID, QrOrderID: in.ID, LineNo: int32(i),
				VariantID: l.variant.ID, ProductID: l.variant.ProductID, ProductName: l.variant.ProductName,
				VariantName: l.variant.VariantName, CategoryID: l.variant.CategoryID, Qty: int32(l.in.Qty),
				UnitPrice: l.variant.Price, Modifiers: mods, ModifiersTotal: l.modTotal, Gross: l.gross,
				TaxExempt: l.variant.TaxExempt, Note: text(l.in.Note),
			}); err != nil {
				return err
			}
		}
		if charge == nil {
			// Last in the transaction: the change_log lock is held until commit (db/AGENTS.md). A pay-now request
			// is written to the log when it is paid (pay.go), not now: the till does not see it before.
			if err := q.InsertChangeLog(ctx, store.InsertChangeLogParams{
				BusinessID: p.businessID, OutletID: nullUUID(info.OutletID), Entity: api.EntityOrder, EntityID: in.ID, Op: "upsert",
			}); err != nil {
				return err
			}
		}
		out, err = s.placed(ctx, q, p, in.ID)
		return err
	})
	if err != nil {
		return api.Placed{}, err
	}
	if charge == nil {
		return out, nil
	}
	return s.startCharge(ctx, p, in.ID, *charge, out)
}

// Status implements api.Public.
func (s *Service) Status(ctx context.Context, token string, id uuid.UUID) (api.Placed, error) {
	p, err := s.find(ctx, token)
	if err != nil {
		return api.Placed{}, err
	}
	ctx = tenant.WithBusiness(ctx, p.businessID)
	return s.status(ctx, p, id)
}

func (s *Service) status(ctx context.Context, p place, id uuid.UUID) (api.Placed, error) {
	var head store.GetQrOrderRow
	err := s.run.ReadTx(ctx, p.businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.on(ctx, tx); err != nil {
			return api.ErrNotFound
		}
		o, err := store.New(tx).GetQrOrder(ctx, store.GetQrOrderParams{BusinessID: p.businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.TableID != nullUUID(p.tableID)) {
			return api.ErrOrderNotFound
		}
		head = o
		return err
	})
	if err != nil {
		return api.Placed{}, err
	}
	// A pay-now request that is still waiting for its money: ask the provider's intent, and move the request on.
	var intent *paymentsapi.Intent
	if head.PayMode == api.PayNow && head.Status == api.StatusPending && head.PaymentStatus == api.PaymentAwaiting && s.payNowReady() {
		if intent, err = s.syncPayment(ctx, p, awaitingRow{ID: head.ID, OutletID: head.OutletID, Total: head.Total, IntentID: head.IntentID}); err != nil {
			return api.Placed{}, err
		}
		s.reconcile(ctx, p, id)
	}
	var out api.Placed
	err = s.run.ReadTx(ctx, p.businessID, func(ctx context.Context, tx pgx.Tx) error {
		got, err := s.placed(ctx, store.New(tx), p, id)
		out = got
		return err
	})
	if err != nil {
		return out, err
	}
	if out.Payment != nil && out.Status == api.StatusPending {
		if intent == nil && s.intents != nil && out.Payment.Status == api.PaymentAwaiting {
			it, gerr := s.intents.Get(ctx, paymentsapi.Device{BusinessID: p.businessID}, head.IntentID.UUID)
			if gerr == nil {
				intent = &it
			}
		}
		s.fillCharge(out.Payment, intent)
	}
	return out, nil
}

// placed reads a request of this table back for the guest. A request of another table is not found.
func (s *Service) placed(ctx context.Context, q *store.Queries, p place, id uuid.UUID) (api.Placed, error) {
	o, err := q.GetQrOrder(ctx, store.GetQrOrderParams{BusinessID: p.businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && o.TableID != nullUUID(p.tableID)) {
		return api.Placed{}, api.ErrOrderNotFound
	}
	if err != nil {
		return api.Placed{}, err
	}
	info, err := q.GetTableInfo(ctx, store.GetTableInfoParams{BusinessID: p.businessID, TableID: p.tableID})
	if err != nil {
		return api.Placed{}, err
	}
	rows, err := q.QrOrderLines(ctx, store.QrOrderLinesParams{BusinessID: p.businessID, Ids: []uuid.UUID{id}})
	if err != nil {
		return api.Placed{}, err
	}
	out := api.Placed{ID: id, Status: o.Status, Subtotal: o.Subtotal, TableName: info.TableName, CreatedAt: o.CreatedAt, Lines: make([]api.PlacedLine, 0, len(rows))}
	if o.RejectReason.Valid {
		out.Reason = o.RejectReason.String
	}
	if o.PayMode == api.PayNow {
		out.Payment = &api.Payment{
			Status: o.PaymentStatus, ServiceCharge: o.ServiceCharge, Tax: o.Tax, Rounding: o.Rounding, Total: o.Total.Int64,
		}
	}
	for _, r := range rows {
		names, err := modifierNames(r.Modifiers)
		if err != nil {
			return api.Placed{}, err
		}
		pl := api.PlacedLine{Name: r.ProductName, Variant: r.VariantName, Qty: int(r.Qty), Modifiers: names, Amount: r.Gross}
		if r.Note.Valid {
			pl.Note = r.Note.String
		}
		out.Lines = append(out.Lines, pl)
	}
	return out, nil
}
