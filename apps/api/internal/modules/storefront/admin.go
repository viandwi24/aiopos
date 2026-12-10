package storefront

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"pos/api/internal/modules/storefront/api"
	"pos/api/internal/modules/storefront/provider"
	"pos/api/internal/modules/storefront/store"
)

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func settingsView(st store.StorefrontSetting) api.Settings {
	return api.Settings{
		Configured: true, Slug: st.Slug, OutletID: st.OutletID, Enabled: st.Enabled, Accepting: st.Accepting,
		StoreName: textVal(st.StoreName), Tagline: textVal(st.Tagline), Description: textVal(st.Description), OpensText: textVal(st.OpensText),
		PayQRIS: st.PayQris, PayTransfer: st.PayTransfer, PayCOD: st.PayCod, TransferInfo: textVal(st.TransferInfo),
		ShipPickup: st.ShipPickup, ShipCourier: st.ShipCourier, ShipOwn: st.ShipOwn, OriginCity: textVal(st.OriginCity),
		LinkTitle: textVal(st.LinkTitle), LinkBio: textVal(st.LinkBio), Latitude: f8(st.Latitude), Longitude: f8(st.Longitude),
	}
}

// checkPoint validates the map point: both or neither, inside the globe. NaN and infinity fail the range test.
func checkPoint(lat, lng *float64) error {
	if lat == nil && lng == nil {
		return nil
	}
	if lat == nil || lng == nil {
		return api.ErrBadPoint.WithDetail("Isi lintang dan bujur sekaligus, atau kosongkan keduanya.")
	}
	if !(*lat >= -90 && *lat <= 90) || !(*lng >= -180 && *lng <= 180) {
		return api.ErrBadPoint.WithDetail("Lintang harus -90 sampai 90 dan bujur -180 sampai 180.")
	}
	return nil
}

func (s *Service) courierMode() string {
	if s.courier == nil {
		return "none"
	}
	return s.courier.Code()
}

// Overview implements api.Admin.
func (s *Service) Overview(ctx context.Context, businessID uuid.UUID) (api.Overview, error) {
	s.reconcile(ctx, businessID)
	s.expireHolds(ctx, businessID)
	out := api.Overview{Counts: map[string]int{}, CourierMode: s.courierMode(),
		RetentionNotes: "Data pembeli (nama, HP, alamat) dihapus-samarkan 90 hari setelah pesanan selesai, dibatalkan, atau dikembalikan."}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		st, err := q.GetSettings(ctx, businessID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			out.Settings = api.Settings{Accepting: true, ShipPickup: true}
			if id, err := q.DefaultOutlet(ctx, businessID); err == nil {
				out.Settings.OutletID = id
			}
		case err != nil:
			return err
		default:
			out.Settings = settingsView(st)
			out.ShopURLPath, out.LinkURLPath = "/toko/"+st.Slug, "/toko/"+st.Slug+"/tautan"
		}
		if s.qrisReady() {
			if _, err := q.QuoteMethod(ctx, businessID); err == nil {
				out.QRISAvailable = true
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		rows, err := q.CountOrdersByStatus(ctx, businessID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Counts[r.Status] = int(r.N)
		}
		prods, err := q.ListAdminProducts(ctx, businessID)
		if err != nil {
			return err
		}
		for _, p := range prods {
			if p.Listed {
				out.Listed++
			}
		}
		return nil
	})
	return out, err
}

// PutSettings implements api.Admin.
func (s *Service) PutSettings(ctx context.Context, businessID uuid.UUID, in api.Settings) (api.Settings, error) {
	in.Slug = strings.ToLower(clean(in.Slug))
	if !ValidSlug(in.Slug) || reserved[in.Slug] {
		return api.Settings{}, api.ErrSlugInvalid
	}
	for _, f := range []struct {
		v   *string
		max int
	}{{&in.StoreName, 60}, {&in.Tagline, 120}, {&in.Description, 1000}, {&in.OpensText, 200}, {&in.TransferInfo, 300},
		{&in.OriginCity, api.MaxCity}, {&in.LinkTitle, 60}, {&in.LinkBio, 200}} {
		*f.v = strings.TrimSpace(*f.v)
		if tooLong(*f.v, f.max) {
			return api.Settings{}, api.ErrInvalid.WithDetail("Ada isian yang terlalu panjang (paling panjang %d karakter).", f.max)
		}
	}
	if in.ShipCourier && in.OriginCity == "" {
		return api.Settings{}, api.ErrInvalid.WithDetail("Kota asal wajib diisi untuk kurir.")
	}
	if err := checkPoint(in.Latitude, in.Longitude); err != nil {
		return api.Settings{}, err
	}
	if in.PayTransfer && in.TransferInfo == "" {
		return api.Settings{}, api.ErrInvalid.WithDetail("Isi rekening tujuan untuk transfer manual.")
	}
	var out api.Settings
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		outlet := in.OutletID
		if outlet == uuid.Nil {
			id, err := q.DefaultOutlet(ctx, businessID)
			if err != nil {
				return api.ErrInvalid.WithDetail("Belum ada outlet.")
			}
			outlet = id
		} else if ok, err := q.OutletExists(ctx, store.OutletExistsParams{BusinessID: businessID, ID: outlet}); err != nil {
			return err
		} else if !ok {
			return api.ErrInvalid.WithDetail("Outlet tidak ditemukan.")
		}
		taken, err := q.SlugTaken(ctx, store.SlugTakenParams{Slug: in.Slug, BusinessID: businessID})
		if err != nil {
			return err
		}
		if taken {
			return api.ErrSlugTaken
		}
		if err := q.UpsertSettings(ctx, store.UpsertSettingsParams{
			BusinessID: businessID, Slug: in.Slug, OutletID: outlet, Enabled: in.Enabled, Accepting: in.Accepting,
			StoreName: text(in.StoreName), Tagline: text(in.Tagline), Description: text(in.Description), OpensText: text(in.OpensText),
			PayQris: in.PayQRIS, PayTransfer: in.PayTransfer, PayCod: in.PayCOD, TransferInfo: text(in.TransferInfo),
			ShipPickup: in.ShipPickup, ShipCourier: in.ShipCourier, ShipOwn: in.ShipOwn, OriginCity: text(in.OriginCity),
			LinkTitle: text(in.LinkTitle), LinkBio: text(in.LinkBio), Latitude: nullF8(in.Latitude), Longitude: nullF8(in.Longitude),
		}); err != nil {
			if isUnique(err) {
				return api.ErrSlugTaken
			}
			return err
		}
		st, err := q.GetSettings(ctx, businessID)
		out = settingsView(st)
		return err
	})
	return out, err
}

// Products implements api.Admin.
func (s *Service) Products(ctx context.Context, businessID uuid.UUID) ([]api.CatalogProduct, error) {
	out := []api.CatalogProduct{}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListAdminProducts(ctx, businessID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			cp := api.CatalogProduct{ProductID: r.ProductID, Name: r.Name, Listed: r.Listed, Description: r.Description, WeightG: int(r.WeightG), Price: r.Price}
			if r.CategoryID.Valid {
				id := r.CategoryID.UUID
				cp.CategoryID = &id
			}
			out = append(out, cp)
		}
		return nil
	})
	return out, err
}

// SetProduct implements api.Admin.
func (s *Service) SetProduct(ctx context.Context, businessID, productID uuid.UUID, in api.CatalogPatch) error {
	in.Description = strings.TrimSpace(in.Description)
	if tooLong(in.Description, 500) || in.WeightG < 0 || in.WeightG > 100_000_000 {
		return api.ErrInvalid.WithDetail("Deskripsi paling panjang 500 karakter dan berat tidak boleh minus.")
	}
	return s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		ok, err := q.ProductExists(ctx, store.ProductExistsParams{BusinessID: businessID, ID: productID})
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrNotFound
		}
		if !in.Listed {
			return q.DeleteCatalogProduct(ctx, store.DeleteCatalogProductParams{BusinessID: businessID, ProductID: productID})
		}
		return q.UpsertCatalogProduct(ctx, store.UpsertCatalogProductParams{BusinessID: businessID, ProductID: productID,
			Description: text(in.Description), WeightG: int32(in.WeightG), Sort: int32(in.Sort)})
	})
}

// Rates implements api.Admin.
func (s *Service) Rates(ctx context.Context, businessID uuid.UUID) ([]api.Rate, error) {
	out := []api.Rate{}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListRates(ctx, businessID)
		for _, r := range rows {
			out = append(out, api.Rate{ID: r.ID, City: r.City, Fee: r.Fee, ETADays: intPtr(r.EtaDays)})
		}
		return err
	})
	return out, err
}

func checkRate(city string, fee int64, eta *int) (string, error) {
	city = clean(city)
	if city == "" || tooLong(city, api.MaxCity) || fee < 0 || fee > 100_000_000 || (eta != nil && (*eta < 0 || *eta > 60)) {
		return "", api.ErrInvalid.WithDetail("Kota wajib, ongkir 0 sampai Rp100.000.000, estimasi 0 sampai 60 hari.")
	}
	return city, nil
}

// AddRate implements api.Admin.
func (s *Service) AddRate(ctx context.Context, businessID uuid.UUID, city string, fee int64, eta *int) (api.Rate, error) {
	city, err := checkRate(city, fee, eta)
	if err != nil {
		return api.Rate{}, err
	}
	id := newID()
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListRates(ctx, businessID)
		if err != nil {
			return err
		}
		if len(rows) >= api.MaxRates {
			return api.ErrLimit
		}
		if err := q.InsertRate(ctx, store.InsertRateParams{ID: id, BusinessID: businessID, City: city, Fee: fee, EtaDays: int4(eta)}); err != nil {
			if isUnique(err) {
				return api.ErrInvalid.WithDetail("Kota ini sudah ada di tabel ongkir.")
			}
			return err
		}
		return nil
	})
	return api.Rate{ID: id, City: city, Fee: fee, ETADays: eta}, err
}

// UpdateRate implements api.Admin.
func (s *Service) UpdateRate(ctx context.Context, businessID, id uuid.UUID, city string, fee int64, eta *int) (api.Rate, error) {
	city, err := checkRate(city, fee, eta)
	if err != nil {
		return api.Rate{}, err
	}
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		n, err := q.UpdateRate(ctx, store.UpdateRateParams{BusinessID: businessID, ID: id, City: city, Fee: fee, EtaDays: int4(eta)})
		if isUnique(err) {
			return api.ErrInvalid.WithDetail("Kota ini sudah ada di tabel ongkir.")
		}
		if err == nil && n == 0 {
			return api.ErrNotFound
		}
		return err
	})
	return api.Rate{ID: id, City: city, Fee: fee, ETADays: eta}, err
}

// ArchiveRate implements api.Admin.
func (s *Service) ArchiveRate(ctx context.Context, businessID, id uuid.UUID) error {
	return s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		n, err := q.ArchiveRate(ctx, store.ArchiveRateParams{BusinessID: businessID, ID: id})
		if err == nil && n == 0 {
			return api.ErrNotFound
		}
		return err
	})
}

func rowOf(o store.ListOrdersRow) api.OrderRow {
	return api.OrderRow{ID: o.ID, Code: o.Code, Status: o.Status, Fulfillment: o.Fulfillment, PayMethod: o.PayMethod, PaymentStatus: o.PaymentStatus,
		GoodsTotal: o.GoodsTotal, ShippingFee: o.ShippingFee, Total: o.Total, Recipient: o.Recipient, Lines: int(o.Lines), BillLinked: o.OrderID.Valid,
		CreatedAt: o.CreatedAt, StatusAt: o.StatusAt}
}

// Orders implements api.Admin.
func (s *Service) Orders(ctx context.Context, businessID uuid.UUID, status, after string, limit int) ([]api.OrderRow, string, error) {
	if limit <= 0 || limit > api.MaxListedPerPage {
		limit = 50
	}
	var cursor uuid.UUID
	if after != "" {
		id, err := uuid.Parse(after)
		if err != nil {
			return nil, "", api.ErrInvalid.WithDetail("cursor tidak valid.")
		}
		cursor = id
	}
	s.reconcile(ctx, businessID)
	out := []api.OrderRow{}
	next := ""
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListOrders(ctx, store.ListOrdersParams{BusinessID: businessID, Status: status, After: cursor, MaxRows: int32(limit + 1)})
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			next = rows[len(rows)-1].ID.String()
		}
		for _, r := range rows {
			out = append(out, rowOf(r))
		}
		return nil
	})
	return out, next, err
}

// actionsFor lists what the owner may do with an order now.
func actionsFor(status, fulfillment, payMethod, payStatus string, linked bool) []string {
	var out []string
	paid := payStatus == api.PaymentPaid
	// A QRIS order that is paid (or being paid) is not cancelled here: there is no refund path yet and the money would be an orphan.
	canCancel := !linked && !(payMethod == api.PayQRIS && (paid || payStatus == api.PaymentAwaiting))
	switch status {
	case api.StatusAwaitingPayment:
		if payMethod != api.PayQRIS {
			out = append(out, api.ActionConfirm)
		}
		if canCancel {
			out = append(out, api.ActionCancel)
		}
	case api.StatusConfirmed:
		out = append(out, api.ActionProcess)
		if !paid {
			out = append(out, api.ActionMarkPaid)
		}
		if canCancel {
			out = append(out, api.ActionCancel)
		}
	case api.StatusProcessing:
		if fulfillment == api.FulfillPickup {
			out = append(out, api.ActionDeliver)
		} else {
			out = append(out, api.ActionShip)
		}
		if !paid {
			out = append(out, api.ActionMarkPaid)
		}
		if canCancel {
			out = append(out, api.ActionCancel)
		}
	case api.StatusShipped:
		out = append(out, api.ActionDeliver, api.ActionReturn)
		if fulfillment == api.FulfillOwnCourier {
			out = append(out, api.ActionSetTracking)
		}
		if !paid {
			out = append(out, api.ActionMarkPaid)
		}
	case api.StatusDelivered:
		out = append(out, api.ActionComplete, api.ActionReturn)
		if !paid {
			out = append(out, api.ActionMarkPaid)
		}
	}
	return out
}

func eventsView(rows []store.OrderEventsRow) []api.Event {
	out := make([]api.Event, 0, len(rows))
	for _, e := range rows {
		out = append(out, api.Event{Kind: e.Kind, FromStatus: textVal(e.FromStatus), ToStatus: textVal(e.ToStatus), Note: textVal(e.Note), At: e.CreatedAt})
	}
	return out
}

// Order implements api.Admin.
func (s *Service) Order(ctx context.Context, businessID, id uuid.UUID) (api.OrderDetail, error) {
	s.syncPayment(ctx, businessID, id)
	var out api.OrderDetail
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		o, err := q.GetOrder(ctx, store.GetOrderParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrOrderNotFound
		}
		if err != nil {
			return err
		}
		lines, err := orderLines(ctx, q, businessID, id)
		if err != nil {
			return err
		}
		st, err := q.GetSettings(ctx, businessID)
		if err != nil {
			return err
		}
		linked := o.OrderID.Valid
		out = api.OrderDetail{
			OrderRow: api.OrderRow{ID: o.ID, Code: o.Code, Status: o.Status, Fulfillment: o.Fulfillment, PayMethod: o.PayMethod, PaymentStatus: o.PaymentStatus,
				GoodsTotal: o.GoodsTotal, ShippingFee: o.ShippingFee, Total: o.Total, Lines: len(lines), BillLinked: linked, CreatedAt: o.CreatedAt, StatusAt: o.StatusAt},
			Lines: lines, Note: textVal(o.Note), ProofNote: textVal(o.ProofNote), Actions: actionsFor(o.Status, o.Fulfillment, o.PayMethod, o.PaymentStatus, linked),
			CourierSim: s.mock != nil, TransferInfo: textVal(st.TransferInfo),
		}
		if out.Actions == nil {
			out.Actions = []string{}
		}
		if b, err := q.GetBuyer(ctx, store.GetBuyerParams{BusinessID: businessID, OrderID: id}); err == nil {
			out.Recipient = b.Recipient
			out.Buyer = &api.BuyerView{Recipient: b.Recipient, Phone: textVal(b.Phone), Address: textVal(b.Address), City: textVal(b.City), Anonymized: (b.AnonymizedAt != nil)}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		ev, err := q.OrderEvents(ctx, store.OrderEventsParams{BusinessID: businessID, OrderID: id})
		if err != nil {
			return err
		}
		out.History = eventsView(ev)
		if sh, err := q.GetShipmentByOrder(ctx, store.GetShipmentByOrderParams{BusinessID: businessID, OrderID: id}); err == nil {
			info := &api.ShipmentInfo{Kind: sh.Kind, CourierName: sh.CourierName, Service: sh.Service, Fee: sh.Fee, Sample: sh.Sample, WeightG: int(sh.WeightG),
				TrackingNo: textVal(sh.TrackingNo), Status: sh.Status, History: []api.Event{}}
			se, err := q.ShipmentEvents(ctx, store.ShipmentEventsParams{BusinessID: businessID, ShipmentID: sh.ID})
			if err != nil {
				return err
			}
			for _, e := range se {
				info.History = append(info.History, api.Event{Kind: "shipment", ToStatus: e.Status, Note: textVal(e.Note), At: e.OccurredAt})
			}
			out.Shipment = info
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return nil
	})
	return out, err
}

// Act implements api.Admin.
func (s *Service) Act(ctx context.Context, businessID, membershipID, id uuid.UUID, a api.OrderAction) (api.OrderDetail, error) {
	a.Note, a.TrackingNo = cleanPlain(a.Note), cleanPlain(a.TrackingNo)
	if tooLong(a.Note, api.MaxNote) || (a.TrackingNo != "" && (len(a.TrackingNo) < 3 || len(a.TrackingNo) > 60)) {
		return api.OrderDetail{}, api.ErrInvalid.WithDetail("Catatan paling panjang %d karakter dan nomor resi 3 sampai 60.", api.MaxNote)
	}
	// Booking with the courier provider is a call out: made before the write transaction, applied only if still wanted.
	var booking *provider.Booking
	if a.Action == api.ActionShip {
		var ship store.GetShipmentByOrderRow
		var kind string
		if err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
			o, err := q.GetOrder(ctx, store.GetOrderParams{BusinessID: businessID, ID: id})
			if errors.Is(err, pgx.ErrNoRows) {
				return api.ErrOrderNotFound
			}
			if err != nil {
				return err
			}
			kind = o.Fulfillment
			if kind == api.FulfillCourier {
				ship, err = q.GetShipmentByOrder(ctx, store.GetShipmentByOrderParams{BusinessID: businessID, OrderID: id})
			}
			return err
		}); err != nil {
			return api.OrderDetail{}, err
		}
		if kind == api.FulfillCourier && !ship.TrackingNo.Valid {
			if s.courier == nil {
				return api.OrderDetail{}, api.ErrProviderOff
			}
			var dest, origin string
			if err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
				b, err := q.GetBuyer(ctx, store.GetBuyerParams{BusinessID: businessID, OrderID: id})
				if err != nil {
					return err
				}
				dest = textVal(b.City)
				st, err := q.GetSettings(ctx, businessID)
				origin = textVal(st.OriginCity)
				return err
			}); err != nil {
				return api.OrderDetail{}, err
			}
			b, err := s.courier.Book(ctx, provider.BookRequest{Ref: ship.ID.String(), Service: ship.Service, OriginCity: origin, DestCity: dest, WeightG: int(ship.WeightG)})
			if err != nil {
				return api.OrderDetail{}, api.ErrMethodOff.WithDetail("Kurir menolak pemesanan pengiriman.")
			}
			booking = &b
		}
	}
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		o, err := q.LockOrder(ctx, store.LockOrderParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrOrderNotFound
		}
		if err != nil {
			return err
		}
		linked := o.OrderID.Valid
		allowed := false
		for _, x := range actionsFor(o.Status, o.Fulfillment, o.PayMethod, o.PaymentStatus, linked) {
			allowed = allowed || x == a.Action
		}
		if !allowed {
			if a.Action == api.ActionCancel && linked {
				return api.ErrLinked
			}
			if a.Action == api.ActionCancel && o.PayMethod == api.PayQRIS && (o.PaymentStatus == api.PaymentPaid || o.PaymentStatus == api.PaymentAwaiting) {
				return api.ErrQRISHeld
			}
			if a.Action == api.ActionConfirm && o.PayMethod == api.PayQRIS {
				return api.ErrNotPaid
			}
			return api.ErrTransition
		}
		move := func(to string) error {
			n, err := q.SetOrderStatus(ctx, store.SetOrderStatusParams{BusinessID: businessID, ID: id, Status: to, FromStatus: o.Status})
			if err != nil {
				return err
			}
			if n == 0 {
				return api.ErrTransition
			}
			if err := addEvent(ctx, q, businessID, id, "status", o.Status, to, a.Note, membershipID); err != nil {
				return err
			}
			if to == api.StatusCancelled || to == api.StatusReturned || to == api.StatusCompleted {
				if err := q.ReleaseHolds(ctx, store.ReleaseHoldsParams{BusinessID: businessID, OrderID: id}); err != nil {
					return err
				}
			}
			return logOrder(ctx, q, businessID, o.OutletID, id, visibleToTill(to, linked))
		}
		pay := func() error {
			if _, err := q.SetOrderPayment(ctx, store.SetOrderPaymentParams{BusinessID: businessID, ID: id, PaymentStatus: api.PaymentPaid, ProofNote: text(a.Note)}); err != nil {
				return err
			}
			return addEvent(ctx, q, businessID, id, "payment", "", "", firstNonEmpty(a.Note, "Pembayaran dikonfirmasi pemilik"), membershipID)
		}
		switch a.Action {
		case api.ActionConfirm:
			if err := s.confirmHold(ctx, q, businessID, o.OutletID, id); err != nil {
				return err
			}
			if o.PayMethod == api.PayTransfer {
				if err := pay(); err != nil {
					return err
				}
			}
			return move(api.StatusConfirmed)
		case api.ActionMarkPaid:
			return pay()
		case api.ActionProcess:
			return move(api.StatusProcessing)
		case api.ActionShip:
			sh, err := q.GetShipmentByOrder(ctx, store.GetShipmentByOrderParams{BusinessID: businessID, OrderID: id})
			if err != nil {
				return err
			}
			switch {
			case booking != nil && !sh.TrackingNo.Valid:
				if _, err := q.SetShipmentBooking(ctx, store.SetShipmentBookingParams{BusinessID: businessID, ID: sh.ID, TrackingNo: text(booking.TrackingNo), ProviderRef: text(booking.ProviderRef)}); err != nil {
					return err
				}
			case a.TrackingNo != "" && sh.Kind == "own_courier":
				if _, err := q.SetShipmentTracking(ctx, store.SetShipmentTrackingParams{BusinessID: businessID, ID: sh.ID, TrackingNo: text(a.TrackingNo)}); err != nil {
					return err
				}
			}
			return move(api.StatusShipped)
		case api.ActionSetTracking:
			if a.TrackingNo == "" {
				return api.ErrInvalid.WithDetail("Nomor resi wajib.")
			}
			sh, err := q.GetShipmentByOrder(ctx, store.GetShipmentByOrderParams{BusinessID: businessID, OrderID: id})
			if err != nil {
				return err
			}
			if _, err := q.SetShipmentTracking(ctx, store.SetShipmentTrackingParams{BusinessID: businessID, ID: sh.ID, TrackingNo: text(a.TrackingNo)}); err != nil {
				return err
			}
			return addEvent(ctx, q, businessID, id, "shipment", "", "", "Nomor resi diperbarui", membershipID)
		case api.ActionDeliver:
			if sh, err := q.GetShipmentByOrder(ctx, store.GetShipmentByOrderParams{BusinessID: businessID, OrderID: id}); err == nil && sh.Status != api.ShipDelivered {
				if _, err := q.SetShipmentStatus(ctx, store.SetShipmentStatusParams{BusinessID: businessID, ID: sh.ID, Status: api.ShipDelivered}); err != nil {
					return err
				}
			}
			return move(api.StatusDelivered)
		case api.ActionComplete:
			if o.PaymentStatus != api.PaymentPaid {
				return api.ErrNotPaid.WithDetail("Tandai lunas dulu sebelum menyelesaikan pesanan.")
			}
			return move(api.StatusCompleted)
		case api.ActionCancel:
			if o.PaymentStatus == api.PaymentPaid && a.Note == "" {
				a.Note = "Dibatalkan setelah dibayar: kembalikan uang pembeli di luar sistem"
			}
			return move(api.StatusCancelled)
		case api.ActionReturn:
			return move(api.StatusReturned)
		}
		return api.ErrTransition
	})
	if err != nil {
		return api.OrderDetail{}, err
	}
	return s.Order(ctx, businessID, id)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// AdminLinks implements api.Admin.
func (s *Service) AdminLinks(ctx context.Context, businessID uuid.UUID) ([]api.LinkRow, error) {
	out := []api.LinkRow{}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListLinks(ctx, businessID)
		for _, r := range rows {
			out = append(out, api.LinkRow{ID: r.ID, Kind: r.Kind, Label: r.Label, URL: r.Url, Enabled: r.Enabled, Sort: int(r.Sort), Clicks: r.Clicks})
		}
		return err
	})
	return out, err
}

func checkLink(in *api.LinkInput) error {
	in.Label, in.URL = clean(in.Label), clean(in.URL)
	switch in.Kind {
	case api.LinkStore, api.LinkSocial, api.LinkCustom:
	default:
		return api.ErrInvalid.WithDetail("Jenis tautan tidak dikenal.")
	}
	u, err := url.Parse(in.URL)
	if in.Label == "" || tooLong(in.Label, 60) || err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(in.URL) < 8 || len(in.URL) > 300 {
		return api.ErrInvalid.WithDetail("Nama tautan wajib dan alamatnya harus diawali https:// atau http://.")
	}
	return nil
}

// AddLink implements api.Admin.
func (s *Service) AddLink(ctx context.Context, businessID uuid.UUID, in api.LinkInput) (api.LinkRow, error) {
	if err := checkLink(&in); err != nil {
		return api.LinkRow{}, err
	}
	id := newID()
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		n, err := q.CountLinks(ctx, businessID)
		if err != nil {
			return err
		}
		if n >= api.MaxLinks {
			return api.ErrLimit
		}
		return q.InsertLink(ctx, store.InsertLinkParams{ID: id, BusinessID: businessID, Kind: in.Kind, Label: in.Label, Url: in.URL, Enabled: in.Enabled, Sort: int32(in.Sort)})
	})
	return api.LinkRow{ID: id, Kind: in.Kind, Label: in.Label, URL: in.URL, Enabled: in.Enabled, Sort: in.Sort}, err
}

// UpdateLink implements api.Admin.
func (s *Service) UpdateLink(ctx context.Context, businessID, id uuid.UUID, in api.LinkInput) (api.LinkRow, error) {
	if err := checkLink(&in); err != nil {
		return api.LinkRow{}, err
	}
	var out api.LinkRow
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		n, err := q.UpdateLink(ctx, store.UpdateLinkParams{BusinessID: businessID, ID: id, Kind: in.Kind, Label: in.Label, Url: in.URL, Enabled: in.Enabled, Sort: int32(in.Sort)})
		if err != nil {
			return err
		}
		if n == 0 {
			return api.ErrNotFound
		}
		rows, err := q.ListLinks(ctx, businessID)
		for _, r := range rows {
			if r.ID == id {
				out = api.LinkRow{ID: r.ID, Kind: r.Kind, Label: r.Label, URL: r.Url, Enabled: r.Enabled, Sort: int(r.Sort), Clicks: r.Clicks}
			}
		}
		return err
	})
	return out, err
}

// ArchiveLink implements api.Admin.
func (s *Service) ArchiveLink(ctx context.Context, businessID, id uuid.UUID) error {
	return s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		n, err := q.ArchiveLink(ctx, store.ArchiveLinkParams{BusinessID: businessID, ID: id})
		if err == nil && n == 0 {
			return api.ErrNotFound
		}
		return err
	})
}
