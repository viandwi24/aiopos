package storefront

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	salesapi "pos/api/internal/core/sales/api"
	"pos/api/internal/modules/storefront/api"
	"pos/api/internal/modules/storefront/provider"
	"pos/api/internal/modules/storefront/store"
	"pos/api/internal/platform/tenant"
)

// settingsOf reads the shop of a business; the shop must be set up. enabled is checked by the callers that need it.
func settingsOf(ctx context.Context, q *store.Queries, businessID uuid.UUID) (store.StorefrontSetting, error) {
	st, err := q.GetSettings(ctx, businessID)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.StorefrontSetting{}, api.ErrShopNotFound
	}
	return st, err
}

func methodsOf(ctx context.Context, q *store.Queries, businessID uuid.UUID, st store.StorefrontSetting, s *Service) (api.Methods, error) {
	m := api.Methods{
		PayQRIS: st.PayQris && s.qrisReady(), PayTransfer: st.PayTransfer, PayCOD: st.PayCod, TransferInfo: textVal(st.TransferInfo),
		ShipPickup: st.ShipPickup, ShipCourier: st.ShipCourier && s.courier != nil, ShipOwn: st.ShipOwn,
		OwnCities: []api.City{}, CourierSample: s.mock != nil && st.ShipCourier,
	}
	if m.PayQRIS {
		if _, err := q.QuoteMethod(ctx, businessID); errors.Is(err, pgx.ErrNoRows) {
			m.PayQRIS = false
		} else if err != nil {
			return m, err
		}
	}
	if st.ShipOwn {
		rows, err := q.ListRates(ctx, businessID)
		if err != nil {
			return m, err
		}
		for _, r := range rows {
			m.OwnCities = append(m.OwnCities, api.City{Name: r.City, Fee: r.Fee, ETADays: intPtr(r.EtaDays)})
		}
	}
	return m, nil
}

func shopName(st store.StorefrontSetting, business string) string {
	if n := textVal(st.StoreName); n != "" {
		return n
	}
	return business
}

// Shop implements api.Public.
func (s *Service) Shop(ctx context.Context, slug string) (api.Shop, error) {
	p, err := s.findShop(ctx, slug)
	if err != nil {
		return api.Shop{}, err
	}
	var out api.Shop
	err = s.tx(ctx, p.businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		st, err := settingsOf(ctx, q, p.businessID)
		if err != nil {
			return err
		}
		if !st.Enabled {
			return api.ErrShopNotFound
		}
		name, err := q.ShopName(ctx, p.businessID)
		if err != nil {
			return err
		}
		m, err := methodsOf(ctx, q, p.businessID, st, s)
		if err != nil {
			return err
		}
		addr, err := q.OutletAddress(ctx, store.OutletAddressParams{BusinessID: p.businessID, ID: st.OutletID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		out = api.Shop{Slug: st.Slug, Name: shopName(st, name), Tagline: textVal(st.Tagline), Description: textVal(st.Description),
			OpensText: textVal(st.OpensText), Address: strings.TrimSpace(addr), Latitude: f8(st.Latitude), Longitude: f8(st.Longitude),
			Accepting: st.Accepting, Methods: m, Categories: []api.Category{}, Products: []api.Product{}}
		if !st.Accepting {
			return nil // closed: the page says so; the catalog is not needed
		}
		return s.loadCatalog(ctx, q, p.businessID, st.OutletID, &out)
	})
	if errors.Is(err, api.ErrNotActive) {
		return api.Shop{}, api.ErrShopNotFound
	}
	return out, err
}

func (s *Service) loadCatalog(ctx context.Context, q *store.Queries, businessID, outletID uuid.UUID, out *api.Shop) error {
	cats, err := q.ListCatalogCategories(ctx, businessID)
	if err != nil {
		return err
	}
	for _, c := range cats {
		out.Categories = append(out.Categories, api.Category{ID: c.ID, Name: c.Name})
	}
	prods, err := q.ListCatalogProducts(ctx, businessID)
	if err != nil {
		return err
	}
	vars, err := q.ListCatalogVariants(ctx, store.ListCatalogVariantsParams{BusinessID: businessID, OutletID: outletID, Now: s.now()})
	if err != nil {
		return err
	}
	variantsOf := map[uuid.UUID][]api.Variant{}
	for _, v := range vars {
		variantsOf[v.ProductID] = append(variantsOf[v.ProductID], api.Variant{ID: v.ID, Name: v.Name, Price: v.Price, InStock: v.InStock})
	}
	for _, pr := range prods {
		if len(variantsOf[pr.ProductID]) == 0 {
			continue
		}
		mp := api.Product{ID: pr.ProductID, Name: pr.Name, Description: textVal(pr.Description), WeightG: int(pr.WeightG), Variants: variantsOf[pr.ProductID]}
		if pr.CategoryID.Valid {
			id := pr.CategoryID.UUID
			mp.CategoryID = &id
		}
		if pr.ImageFileID.Valid && s.files != nil {
			mp.PhotoURL = "/v1/public/store/" + out.Slug + "/photo/" + pr.ProductID.String()
		}
		out.Products = append(out.Products, mp)
	}
	return nil
}

// Links implements api.Public.
func (s *Service) Links(ctx context.Context, slug string) (api.LinkPage, error) {
	p, err := s.findShop(ctx, slug)
	if err != nil {
		return api.LinkPage{}, err
	}
	var out api.LinkPage
	err = s.tx(ctx, p.businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		st, err := settingsOf(ctx, q, p.businessID)
		if err != nil {
			return err
		}
		name, err := q.ShopName(ctx, p.businessID)
		if err != nil {
			return err
		}
		title := textVal(st.LinkTitle)
		if title == "" {
			title = shopName(st, name)
		}
		out = api.LinkPage{Slug: st.Slug, Title: title, Bio: textVal(st.LinkBio), Shop: st.Enabled, Links: []api.LinkItem{}}
		rows, err := q.ListLinks(ctx, p.businessID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Enabled {
				out.Links = append(out.Links, api.LinkItem{ID: r.ID, Kind: r.Kind, Label: r.Label, URL: r.Url})
			}
		}
		return nil
	})
	if errors.Is(err, api.ErrNotActive) {
		return api.LinkPage{}, api.ErrShopNotFound
	}
	return out, err
}

// ClickLink implements api.Public: it counts one click. No IP, no time of day, no visitor: a counter only.
func (s *Service) ClickLink(ctx context.Context, slug string, id uuid.UUID) error {
	p, err := s.findShop(ctx, slug)
	if err != nil {
		return err
	}
	err = s.tx(ctx, p.businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if _, err := settingsOf(ctx, q, p.businessID); err != nil {
			return err
		}
		n, err := q.CountLink(ctx, store.CountLinkParams{BusinessID: p.businessID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return api.ErrNotFound
		}
		return nil
	})
	if errors.Is(err, api.ErrNotActive) {
		return api.ErrShopNotFound
	}
	return err
}

// ratesOf reads the business rates a goods total needs. A storefront order is a takeaway order: no service charge.
func (s *Service) ratesOf(ctx context.Context, businessID uuid.UUID) (salesapi.Rates, error) {
	st, err := s.settings.Get(ctx, businessID)
	if err != nil {
		return salesapi.Rates{}, err
	}
	taxes, fees := salesapi.ChargesOf(st, "takeaway")
	return salesapi.Rates{
		TaxRateBP: int64(st.TaxRateBP), TaxInclusive: st.TaxInclusive, TaxIncludesService: st.TaxIncludesService,
		ServiceChargeBP: int64(st.ServiceChargeBP), ServiceApplies: false,
		RoundingMode: st.RoundingMode, RoundingUnit: int64(st.RoundingUnit), Taxes: taxes, Fees: fees,
	}, nil
}

// pricedLine is one line as the server computed it from the catalog.
type pricedLine struct {
	row   store.VariantsForOrderRow
	qty   int
	gross int64
}

// priced is the priced cart: lines, the goods total as the business rates make it, and the weight.
type priced struct {
	lines    []pricedLine
	subtotal int64
	tax      int64
	rounding int64
	goods    int64
	weightG  int
}

// validateLines checks the shape of the cart before the database is touched.
func validateLines(lines []api.QuoteLine) error {
	if len(lines) == 0 || len(lines) > api.MaxLines {
		return api.ErrInvalid.WithDetail("Keranjang harus berisi 1 sampai %d baris.", api.MaxLines)
	}
	total := 0
	seen := map[uuid.UUID]bool{}
	for i, l := range lines {
		if l.VariantID == uuid.Nil || l.Qty < 1 || l.Qty > api.MaxQtyPerLine {
			return api.ErrInvalid.WithDetail("Baris %d tidak valid (jumlah 1 sampai %d).", i+1, api.MaxQtyPerLine)
		}
		if seen[l.VariantID] {
			return api.ErrInvalid.WithDetail("Produk yang sama muncul dua kali (baris %d).", i+1)
		}
		seen[l.VariantID] = true
		total += l.Qty
	}
	if total > api.MaxQtyTotal {
		return api.ErrInvalid.WithDetail("Paling banyak %d barang sekali pesan.", api.MaxQtyTotal)
	}
	return nil
}

// priceCart reads the variants from the catalog and prices the lines. Whatever the browser says about prices is not even
// in the input. A product that is not listed, gone or not of this business is ErrUnknownItem; not enough stock ErrSoldOut.
func priceCart(ctx context.Context, q *store.Queries, businessID, outletID uuid.UUID, lines []api.QuoteLine, rates salesapi.Rates, now time.Time) (priced, error) {
	ids := make([]uuid.UUID, 0, len(lines))
	for _, l := range lines {
		ids = append(ids, l.VariantID)
	}
	rows, err := q.VariantsForOrder(ctx, store.VariantsForOrderParams{BusinessID: businessID, OutletID: outletID, Ids: ids, Now: now})
	if err != nil {
		return priced{}, err
	}
	by := make(map[uuid.UUID]store.VariantsForOrderRow, len(rows))
	for _, r := range rows {
		if !r.Gone {
			by[r.ID] = r
		}
	}
	var out priced
	in := make([]salesapi.PricedLine, 0, len(lines))
	for i, l := range lines {
		v, ok := by[l.VariantID]
		if !ok {
			return priced{}, api.ErrUnknownItem.WithDetail("Produk pada baris %d tidak tersedia.", i+1)
		}
		if v.OnHand < int64(l.Qty) {
			return priced{}, api.ErrSoldOut.WithDetail("%s tidak cukup stoknya.", v.ProductName)
		}
		out.lines = append(out.lines, pricedLine{row: v, qty: l.Qty})
		out.weightG += int(v.WeightG) * l.Qty
		in = append(in, salesapi.PricedLine{UnitPrice: v.Price, Qty: int64(l.Qty), TaxExempt: v.TaxExempt, FeeFlag: v.FeeFlag})
	}
	// Order math lives only in sales/money (hard rule 2).
	gross, subtotal := salesapi.LineTotals(in)
	for i := range out.lines {
		out.lines[i].gross = gross[i]
	}
	if subtotal > api.MaxSubtotal {
		return priced{}, api.ErrInvalid.WithDetail("Nilai pesanan terlalu besar.")
	}
	q2 := salesapi.QuoteOrder(in, rates)
	out.subtotal, out.tax, out.rounding, out.goods = q2.Subtotal, q2.Tax, q2.Rounding, q2.Total
	return out, nil
}

func (p priced) view() []api.PricedLine {
	out := make([]api.PricedLine, 0, len(p.lines))
	for _, l := range p.lines {
		out = append(out, api.PricedLine{VariantID: l.row.ID, Name: l.row.ProductName, Variant: l.row.VariantName, Qty: l.qty,
			UnitPrice: l.row.Price, Amount: l.gross})
	}
	return out
}

// quoteStage is what the first transaction of Quote and Place learns: the shop, the priced cart and the owner's own fee.
type quoteStage struct {
	st      store.StorefrontSetting
	methods api.Methods
	cart    priced
	own     *store.FindRateByCityRow
	rates   salesapi.Rates
}

func (s *Service) stage(ctx context.Context, q *store.Queries, businessID uuid.UUID, in api.QuoteInput, rates salesapi.Rates) (quoteStage, error) {
	st, err := settingsOf(ctx, q, businessID)
	if err != nil {
		return quoteStage{}, err
	}
	if !st.Enabled {
		return quoteStage{}, api.ErrShopNotFound
	}
	if !st.Accepting {
		return quoteStage{}, api.ErrClosed
	}
	m, err := methodsOf(ctx, q, businessID, st, s)
	if err != nil {
		return quoteStage{}, err
	}
	cart, err := priceCart(ctx, q, businessID, st.OutletID, in.Lines, rates, s.now())
	if err != nil {
		return quoteStage{}, err
	}
	out := quoteStage{st: st, methods: m, cart: cart, rates: rates}
	if city := clean(in.City); city != "" && st.ShipOwn {
		r, err := q.FindRateByCity(ctx, store.FindRateByCityParams{BusinessID: businessID, City: city})
		if err == nil {
			out.own = &r
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return quoteStage{}, err
		}
	}
	return out, nil
}

// options lists every way to deliver to the city, asking the courier provider outside any transaction.
func (s *Service) options(ctx context.Context, g quoteStage, city string) ([]api.ShippingOption, error) {
	out := []api.ShippingOption{}
	if g.methods.ShipPickup {
		out = append(out, api.ShippingOption{Fulfillment: api.FulfillPickup, Code: api.FulfillPickup, Name: "Ambil di toko", Fee: 0})
	}
	if g.own != nil {
		out = append(out, api.ShippingOption{Fulfillment: api.FulfillOwnCourier, Code: api.FulfillOwnCourier, Name: "Kurir toko",
			Fee: g.own.Fee, ETADays: intPtr(g.own.EtaDays)})
	}
	if g.methods.ShipCourier && city != "" {
		origin := textVal(g.st.OriginCity)
		rates, err := s.courier.Quote(ctx, provider.QuoteRequest{OriginCity: origin, DestCity: city, WeightG: g.cart.weightG})
		if err != nil {
			if errors.Is(err, provider.ErrUnavailable) {
				return out, nil // this route has no service: the other options stay
			}
			return nil, err
		}
		for _, r := range rates {
			eta := r.ETADays
			out = append(out, api.ShippingOption{Fulfillment: api.FulfillCourier, Code: r.Code, Name: r.Name, Fee: r.Fee, ETADays: &eta, Sample: r.Sample})
		}
	}
	return out, nil
}

// choose picks the option of the buyer. Fulfillment "" selects nothing (fee 0); courier with no service takes the cheapest.
func choose(opts []api.ShippingOption, in api.QuoteInput) (*api.ShippingOption, error) {
	if in.Fulfillment == "" {
		return nil, nil
	}
	var best *api.ShippingOption
	for i := range opts {
		o := &opts[i]
		if o.Fulfillment != in.Fulfillment {
			continue
		}
		if in.Service != "" && o.Code != in.Service {
			continue
		}
		if best == nil || o.Fee < best.Fee {
			best = o
		}
	}
	if best == nil {
		switch in.Fulfillment {
		case api.FulfillOwnCourier:
			return nil, api.ErrNoRate
		case api.FulfillPickup, api.FulfillCourier:
			return nil, api.ErrMethodOff.WithDetail("Cara kirim ini tidak tersedia untuk kota tujuan.")
		}
		return nil, api.ErrInvalid.WithDetail("Cara kirim tidak dikenal.")
	}
	return best, nil
}

func validateQuoteInput(in *api.QuoteInput) error {
	if err := validateLines(in.Lines); err != nil {
		return err
	}
	in.City = clean(in.City)
	in.Service = clean(in.Service)
	if tooLong(in.City, api.MaxCity) || tooLong(in.Service, 60) {
		return api.ErrInvalid.WithDetail("Kota paling panjang %d karakter.", api.MaxCity)
	}
	switch in.Fulfillment {
	case "", api.FulfillPickup, api.FulfillCourier, api.FulfillOwnCourier:
	default:
		return api.ErrInvalid.WithDetail("Cara kirim tidak dikenal.")
	}
	return nil
}

// Quote implements api.Public.
func (s *Service) Quote(ctx context.Context, slug string, in api.QuoteInput) (api.Quote, error) {
	if err := validateQuoteInput(&in); err != nil {
		return api.Quote{}, err
	}
	p, err := s.findShop(ctx, slug)
	if err != nil {
		return api.Quote{}, err
	}
	ctx = tenant.WithBusiness(ctx, p.businessID)
	rates, err := s.ratesOf(ctx, p.businessID)
	if err != nil {
		return api.Quote{}, err
	}
	var g quoteStage
	err = s.tx(ctx, p.businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		g, err = s.stage(ctx, q, p.businessID, in, rates)
		return err
	})
	if errors.Is(err, api.ErrNotActive) {
		return api.Quote{}, api.ErrShopNotFound
	}
	if err != nil {
		return api.Quote{}, err
	}
	opts, err := s.options(ctx, g, in.City)
	if err != nil {
		return api.Quote{}, err
	}
	out := api.Quote{Lines: g.cart.view(), Subtotal: g.cart.subtotal, Tax: g.cart.tax, Rounding: g.cart.rounding, GoodsTotal: g.cart.goods,
		WeightG: g.cart.weightG, Options: opts}
	sel, err := choose(opts, in)
	if err != nil {
		return api.Quote{}, err
	}
	if sel != nil {
		out.ShippingFee = sel.Fee
	}
	out.Total = out.GoodsTotal + out.ShippingFee
	return out, nil
}

// validateOrder checks the shape of a submitted order.
func validateOrder(in *api.NewOrder) error {
	if in.ID == uuid.Nil || !tokenPattern.MatchString(in.Token) {
		return api.ErrInvalid.WithDetail("id dan token wajib.")
	}
	if err := validateQuoteInput(&in.Quote); err != nil {
		return err
	}
	if in.Quote.Fulfillment == "" {
		return api.ErrInvalid.WithDetail("Pilih cara kirim.")
	}
	switch in.PayMethod {
	case api.PayQRIS, api.PayTransfer, api.PayCOD:
	default:
		return api.ErrInvalid.WithDetail("Pilih cara bayar.")
	}
	b := &in.Buyer
	b.Recipient, b.Phone, b.Address, b.City = clean(b.Recipient), clean(b.Phone), clean(b.Address), clean(b.City)
	in.Note = clean(in.Note)
	if b.Recipient == "" || tooLong(b.Recipient, api.MaxName) {
		return api.ErrInvalid.WithDetail("Nama penerima wajib, paling panjang %d karakter.", api.MaxName)
	}
	if tooLong(in.Note, api.MaxNote) || tooLong(b.Address, api.MaxAddress) || tooLong(b.City, api.MaxCity) {
		return api.ErrInvalid.WithDetail("Catatan paling panjang %d, alamat %d, kota %d karakter.", api.MaxNote, api.MaxAddress, api.MaxCity)
	}
	digits := 0
	for _, r := range b.Phone {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+' || r == ' ' || r == '-':
		default:
			return api.ErrInvalid.WithDetail("Nomor HP hanya boleh angka.")
		}
	}
	if b.Phone != "" && (digits < 6 || len(b.Phone) > 20) {
		return api.ErrInvalid.WithDetail("Nomor HP tidak valid.")
	}
	if in.Quote.Fulfillment != api.FulfillPickup {
		if b.Address == "" || b.City == "" || b.Phone == "" {
			return api.ErrInvalid.WithDetail("Alamat, kota, dan nomor HP wajib untuk pengiriman.")
		}
		in.Quote.City = b.City
	}
	return nil
}

// Place implements api.Public.
func (s *Service) Place(ctx context.Context, slug string, in api.NewOrder) (api.Tracking, error) {
	if err := validateOrder(&in); err != nil {
		return api.Tracking{}, err
	}
	p, err := s.findShop(ctx, slug)
	if err != nil {
		return api.Tracking{}, err
	}
	ctx = tenant.WithBusiness(ctx, p.businessID)
	hash := hashToken(in.Token)
	s.expireHolds(ctx, p.businessID) // orders nobody confirmed in time give their stock back first
	// The same id again (a double tap, a retry after a lost answer) is the same order, even when the shop closed since.
	var existing *api.Tracking
	var g quoteStage
	rates := salesapi.Rates{}
	if s.settings != nil {
		if rates, err = s.ratesOf(ctx, p.businessID); err != nil {
			return api.Tracking{}, err
		}
	}
	err = s.tx(ctx, p.businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		o, err := q.GetOrder(ctx, store.GetOrderParams{BusinessID: p.businessID, ID: in.ID})
		if err == nil {
			if o.TokenHash != hash {
				return api.ErrInvalid.WithDetail("id sudah dipakai.")
			}
			t, err := s.trackOf(ctx, q, p.businessID, in.ID)
			existing = &t
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		g, err = s.stage(ctx, q, p.businessID, in.Quote, rates)
		return err
	})
	if errors.Is(err, api.ErrNotActive) {
		return api.Tracking{}, api.ErrShopNotFound
	}
	if err != nil {
		return api.Tracking{}, err
	}
	if existing != nil {
		s.fillCharge(ctx, p.businessID, existing)
		return *existing, nil
	}
	if err := checkMethods(g.methods, in); err != nil {
		return api.Tracking{}, err
	}
	opts, err := s.options(ctx, g, in.Quote.City)
	if err != nil {
		return api.Tracking{}, err
	}
	sel, err := choose(opts, in.Quote)
	if err != nil {
		return api.Tracking{}, err
	}
	return s.insertOrder(ctx, p.businessID, in, g, sel, hash)
}

// checkMethods refuses a pay or ship method the owner did not turn on.
func checkMethods(m api.Methods, in api.NewOrder) error {
	ok := (in.PayMethod == api.PayQRIS && m.PayQRIS) || (in.PayMethod == api.PayTransfer && m.PayTransfer) || (in.PayMethod == api.PayCOD && m.PayCOD)
	if !ok {
		return api.ErrMethodOff.WithDetail("Cara bayar ini tidak tersedia.")
	}
	switch in.Quote.Fulfillment {
	case api.FulfillPickup:
		ok = m.ShipPickup
	case api.FulfillCourier:
		ok = m.ShipCourier
	case api.FulfillOwnCourier:
		ok = m.ShipOwn
	}
	if !ok {
		return api.ErrMethodOff.WithDetail("Cara kirim ini tidak tersedia.")
	}
	return nil
}

func (s *Service) simulatorOn() bool { return s.qrisReady() && s.charges.Simulator() }

// Track implements api.Public.
func (s *Service) Track(ctx context.Context, token string) (api.Tracking, error) {
	businessID, id, err := s.findOrder(ctx, token)
	if err != nil {
		return api.Tracking{}, err
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	s.syncPayment(ctx, businessID, id)
	var out api.Tracking
	err = s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		var err error
		out, err = s.trackOf(ctx, q, businessID, id)
		return err
	})
	if errors.Is(err, api.ErrNotActive) {
		return api.Tracking{}, api.ErrOrderNotFound
	}
	if err == nil {
		s.fillCharge(ctx, businessID, &out)
	}
	return out, err
}

// trackOf reads an order back for its buyer. No name, phone or address, whatever the order has.
func (s *Service) trackOf(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (api.Tracking, error) {
	o, err := q.GetOrder(ctx, store.GetOrderParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Tracking{}, api.ErrOrderNotFound
	}
	if err != nil {
		return api.Tracking{}, err
	}
	st, err := q.GetSettings(ctx, businessID)
	if err != nil {
		return api.Tracking{}, err
	}
	name, err := q.ShopName(ctx, businessID)
	if err != nil {
		return api.Tracking{}, err
	}
	lines, err := orderLines(ctx, q, businessID, id)
	if err != nil {
		return api.Tracking{}, err
	}
	out := api.Tracking{ID: o.ID, Code: o.Code, Status: o.Status, Fulfillment: o.Fulfillment, Lines: lines, GoodsTotal: o.GoodsTotal,
		ShippingFee: o.ShippingFee, Total: o.Total, CreatedAt: o.CreatedAt, ShopName: shopName(st, name), Steps: []api.Step{},
		Payment: api.Payment{Method: o.PayMethod, Status: o.PaymentStatus}}
	if o.PayMethod == api.PayTransfer && o.PaymentStatus != api.PaymentPaid {
		out.Payment.TransferInfo = textVal(st.TransferInfo)
	}
	events, err := q.OrderEvents(ctx, store.OrderEventsParams{BusinessID: businessID, OrderID: id})
	if err != nil {
		return api.Tracking{}, err
	}
	for _, e := range events {
		if (e.Kind == "created" || e.Kind == "status") && e.ToStatus.Valid {
			out.Steps = append(out.Steps, api.Step{Status: e.ToStatus.String, At: e.CreatedAt})
		}
	}
	if sh, err := q.GetShipmentByOrder(ctx, store.GetShipmentByOrderParams{BusinessID: businessID, OrderID: id}); err == nil {
		out.CourierName, out.Service, out.TrackingNo, out.ShipStatus = sh.CourierName, sh.Service, textVal(sh.TrackingNo), sh.Status
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return api.Tracking{}, err
	}
	return out, nil
}

func orderLines(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) ([]api.PricedLine, error) {
	rows, err := q.OrderLines(ctx, store.OrderLinesParams{BusinessID: businessID, Ids: []uuid.UUID{id}})
	if err != nil {
		return nil, err
	}
	out := make([]api.PricedLine, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.PricedLine{VariantID: r.VariantID, Name: r.ProductName, Variant: r.VariantName, Qty: int(r.Qty), UnitPrice: r.UnitPrice, Amount: r.Gross})
	}
	return out, nil
}

// cleanPlain exists for the admin: a short note, trimmed.
func cleanPlain(s string) string { return strings.TrimSpace(clean(s)) }

// fillCharge adds the QR of a QRIS order that still waits for its money. It runs after the transaction that read the order:
// the intent service opens its own.
func (s *Service) fillCharge(ctx context.Context, businessID uuid.UUID, out *api.Tracking) {
	if out.Payment.Method != api.PayQRIS || out.Payment.Status != api.PaymentAwaiting || s.intents == nil {
		return
	}
	var intent uuid.NullUUID
	if err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		o, err := q.GetOrder(ctx, store.GetOrderParams{BusinessID: businessID, ID: out.ID})
		intent = o.IntentID
		return err
	}); err != nil || !intent.Valid {
		return
	}
	if it, err := s.intents.Get(ctx, devOf(businessID), intent.UUID); err == nil && it.Status == "pending" {
		exp := it.ExpiresAt
		out.Payment.QRPayload, out.Payment.ExpiresAt = it.QRPayload, &exp
	}
	out.Payment.Simulator = s.simulatorOn()
}

// Photo implements api.Public: the thumbnail of a product the owner lists. The slug resolves the business like the page itself
// (same 404 for an unknown shop, a shop that is off and a module that is off); the file is read only when the product is on
// the shop's catalog, so no other photo of the business can be fetched through here.
func (s *Service) Photo(ctx context.Context, slug string, productID uuid.UUID) (api.PhotoContent, error) {
	p, err := s.findShop(ctx, slug)
	if err != nil {
		return api.PhotoContent{}, err
	}
	var file uuid.NullUUID
	err = s.tx(ctx, p.businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		st, err := settingsOf(ctx, q, p.businessID)
		if err != nil {
			return err
		}
		if !st.Enabled {
			return api.ErrShopNotFound
		}
		file, err = q.ProductPhoto(ctx, store.ProductPhotoParams{BusinessID: p.businessID, ProductID: productID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		return err
	})
	if errors.Is(err, api.ErrNotActive) {
		return api.PhotoContent{}, api.ErrShopNotFound
	}
	if err != nil {
		return api.PhotoContent{}, err
	}
	if s.files == nil || !file.Valid {
		return api.PhotoContent{}, api.ErrNotFound
	}
	c, err := s.files.Open(ctx, p.businessID, file.UUID, true)
	if err != nil {
		return api.PhotoContent{}, api.ErrNotFound
	}
	return api.PhotoContent{Body: c.Body, ContentType: c.ContentType, Size: c.Size}, nil
}
