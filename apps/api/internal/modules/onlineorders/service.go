package onlineorders

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/modules/onlineorders/api"
	"pos/api/internal/modules/onlineorders/provider"
	"pos/api/internal/modules/onlineorders/store"
	"pos/api/internal/platform/tenant"
)

// Service manages channels and prices for the admin, reports sales per channel and takes provider
// notifications. It implements api.Service.
type Service struct {
	run      *tenant.Runner
	modules  platform.Modules
	business platform.Business
	provider provider.Provider // nil: no provider (ONLINE_ORDERS_PROVIDER=none)
	mock     *provider.Mock    // set when provider is the mock, for the simulator
	now      func() time.Time
}

var _ api.Service = (*Service)(nil)

// Options are what main passes in. Provider nil means the provider flag is off.
type Options struct {
	Provider provider.Provider
	Now      func() time.Time
}

// NewService returns the service.
func NewService(run *tenant.Runner, modules platform.Modules, business platform.Business, opt Options) *Service {
	s := &Service{run: run, modules: modules, business: business, provider: opt.Provider, now: opt.Now}
	if s.now == nil {
		s.now = time.Now
	}
	if m, ok := opt.Provider.(provider.Mock); ok {
		s.mock = &m
	}
	return s
}

func (s *Service) active(ctx context.Context, tx pgx.Tx) error {
	keys, err := s.modules.ActiveKeys(ctx, tx)
	if err != nil {
		return err
	}
	if !keys[api.Key] {
		return api.ErrNotActive.WithDetail("Nyalakan modul Pesanan online lebih dulu.")
	}
	return nil
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

func textOf(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return text(*p)
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func uuidPtr(n uuid.NullUUID) *uuid.UUID {
	if !n.Valid {
		return nil
	}
	return &n.UUID
}

func constraint(err error) (string, bool) {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return pg.ConstraintName, true
	}
	return "", false
}

func cleanName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > api.MaxNameLen {
		return "", api.ErrInvalid.WithDetail("Nama kanal wajib dan paling panjang %d karakter.", api.MaxNameLen)
	}
	return n, nil
}

type channelRow struct {
	id                uuid.UUID
	name              string
	commissionBP      int32
	paymentMethodCode pgtype.Text
	providerCode      pgtype.Text
	providerStoreRef  pgtype.Text
	inboundOutlet     uuid.NullUUID
	sort              int32
	archivedAt        *time.Time
	priceCount        int32
}

// coded adds the connect code the admin must give the provider; devices never get it.
func (s *Service) coded(c api.Channel) api.Channel {
	if cc, ok := s.provider.(provider.ConnectCoder); ok && c.ProviderStoreRef != nil {
		code := cc.ConnectCode(c.ID, *c.ProviderStoreRef)
		c.ProviderConnectCode = &code
	}
	return c
}

func (r channelRow) channel() api.Channel {
	return api.Channel{
		ID: r.id, Name: r.name, CommissionBP: int(r.commissionBP), PaymentMethodCode: textPtr(r.paymentMethodCode),
		ProviderCode: textPtr(r.providerCode), ProviderStoreRef: textPtr(r.providerStoreRef),
		InboundOutletID: uuidPtr(r.inboundOutlet), Sort: int(r.sort), Archived: r.archivedAt != nil, PriceCount: int(r.priceCount),
	}
}

func getChannel(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (channelRow, error) {
	r, err := q.GetChannel(ctx, store.GetChannelParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return channelRow{}, api.ErrChannelNotFnd
	}
	if err != nil {
		return channelRow{}, err
	}
	return channelRow{r.ID, r.Name, r.CommissionBp, r.PaymentMethodCode, r.ProviderCode, r.ProviderStoreRef, r.InboundOutletID, r.Sort, r.ArchivedAt, 0}, nil
}

// Channels implements api.Service.
func (s *Service) Channels(ctx context.Context, businessID uuid.UUID, includeArchived bool) ([]api.Channel, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out []api.Channel
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		rows, err := store.New(tx).ListChannels(ctx, store.ListChannelsParams{BusinessID: businessID, IncludeArchived: includeArchived})
		if err != nil {
			return err
		}
		out = make([]api.Channel, 0, len(rows))
		for _, r := range rows {
			out = append(out, s.coded(channelRow{r.ID, r.Name, r.CommissionBp, r.PaymentMethodCode, r.ProviderCode, r.ProviderStoreRef, r.InboundOutletID, r.Sort, r.ArchivedAt, r.PriceCount}.channel()))
		}
		return nil
	})
	return out, err
}

func checkMethod(ctx context.Context, q *store.Queries, businessID uuid.UUID, code *string) error {
	if code == nil {
		return nil
	}
	ok, err := q.ManualMethodExists(ctx, store.ManualMethodExistsParams{BusinessID: businessID, Code: *code})
	if err != nil {
		return err
	}
	if !ok {
		return api.ErrInvalid.WithField("payment_method_code", "unknown", "Pilih metode bayar manual yang aktif.")
	}
	return nil
}

func (s *Service) insert(ctx context.Context, q *store.Queries, businessID uuid.UUID, in api.ChannelInput) (api.Channel, bool, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return api.Channel{}, false, err
	}
	if in.CommissionBP < 0 || in.CommissionBP > api.MaxCommission {
		return api.Channel{}, false, api.ErrInvalid.WithField("commission_bp", "range", "Komisi 0 sampai 10.000 basis poin.")
	}
	if err := checkMethod(ctx, q, businessID, in.PaymentMethodCode); err != nil {
		return api.Channel{}, false, err
	}
	n, err := q.InsertChannel(ctx, store.InsertChannelParams{
		ID: in.ID, BusinessID: businessID, Name: name, CommissionBp: int32(in.CommissionBP),
		PaymentMethodCode: textOf(in.PaymentMethodCode), Sort: int32(in.Sort),
	})
	if c, dup := constraint(err); dup && c == "online_channels_name" {
		return api.Channel{}, false, api.ErrNameTaken
	}
	if err != nil {
		return api.Channel{}, false, err
	}
	if n == 0 { // the id exists: a resend of the same create
		existing, err := getChannel(ctx, q, businessID, in.ID)
		if err != nil {
			return api.Channel{}, false, err
		}
		if !strings.EqualFold(existing.name, name) {
			return api.Channel{}, false, api.ErrNameTaken
		}
		return existing.channel(), false, nil
	}
	if err := changed(ctx, q, businessID, in.ID, "upsert"); err != nil {
		return api.Channel{}, false, err
	}
	r, err := getChannel(ctx, q, businessID, in.ID)
	return r.channel(), true, err
}

// changed tells devices that a channel changed: the next pull re-reads it.
func changed(ctx context.Context, q *store.Queries, businessID, id uuid.UUID, op string) error {
	if err := q.InsertChangeLog(ctx, store.InsertChangeLogParams{BusinessID: businessID, Entity: api.EntityChannel, EntityID: id, Op: op}); err != nil {
		return fmt.Errorf("change log: %w", err)
	}
	return nil
}

// CreateChannel implements api.Service.
func (s *Service) CreateChannel(ctx context.Context, businessID uuid.UUID, in api.ChannelInput) (api.Channel, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Channel
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		var err error
		out, _, err = s.insert(ctx, store.New(tx), businessID, in)
		return err
	})
	return out, err
}

// CreateDefaults implements api.Service.
func (s *Service) CreateDefaults(ctx context.Context, businessID uuid.UUID) ([]api.Channel, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out []api.Channel
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		have, err := q.ListChannels(ctx, store.ListChannelsParams{BusinessID: businessID})
		if err != nil {
			return err
		}
		names := map[string]bool{}
		for _, c := range have {
			names[strings.ToLower(c.Name)] = true
		}
		for i, name := range api.DefaultChannelNames {
			if names[strings.ToLower(name)] {
				continue
			}
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			c, _, err := s.insert(ctx, q, businessID, api.ChannelInput{ID: id, Name: name, Sort: len(have) + i})
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return nil
	})
	if out == nil {
		out = []api.Channel{}
	}
	return out, err
}

// UpdateChannel implements api.Service.
func (s *Service) UpdateChannel(ctx context.Context, businessID, id uuid.UUID, p api.ChannelPatch) (api.Channel, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out api.Channel
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		cur, err := getChannel(ctx, q, businessID, id)
		if err != nil {
			return err
		}
		if p.Name != nil {
			if cur.name, err = cleanName(*p.Name); err != nil {
				return err
			}
		}
		if p.CommissionBP != nil {
			if *p.CommissionBP < 0 || *p.CommissionBP > api.MaxCommission {
				return api.ErrInvalid.WithField("commission_bp", "range", "Komisi 0 sampai 10.000 basis poin.")
			}
			cur.commissionBP = int32(*p.CommissionBP)
		}
		if p.SetPaymentMethod {
			if err := checkMethod(ctx, q, businessID, p.PaymentMethodCode); err != nil {
				return err
			}
			cur.paymentMethodCode = textOf(p.PaymentMethodCode)
		}
		if p.SetProvider {
			if (p.ProviderCode == nil) != (p.ProviderStoreRef == nil) {
				return api.ErrInvalid.WithField("provider_code", "pair", "Penyedia dan referensi toko diisi bersama.")
			}
			if p.ProviderCode != nil && (s.provider == nil || s.provider.Code() != *p.ProviderCode || strings.TrimSpace(*p.ProviderStoreRef) == "" || len(*p.ProviderStoreRef) > api.MaxRefLen) {
				return api.ErrInvalid.WithField("provider_code", "unknown", "Penyedia tidak menyala atau referensi toko kosong.")
			}
			cur.providerCode, cur.providerStoreRef = textOf(p.ProviderCode), textOf(p.ProviderStoreRef)
		}
		if p.SetInboundOutlet {
			if p.InboundOutletID != nil {
				ok, err := q.OutletExists(ctx, store.OutletExistsParams{BusinessID: businessID, ID: *p.InboundOutletID})
				if err != nil {
					return err
				}
				if !ok {
					return api.ErrInvalid.WithField("inbound_outlet_id", "unknown", "Outlet tidak dikenal.")
				}
				cur.inboundOutlet = nullUUID(*p.InboundOutletID)
			} else {
				cur.inboundOutlet = uuid.NullUUID{}
			}
		}
		if p.Sort != nil {
			cur.sort = int32(*p.Sort)
		}
		if p.Archived != nil {
			switch {
			case *p.Archived && cur.archivedAt == nil:
				now := s.now()
				cur.archivedAt = &now
			case !*p.Archived:
				cur.archivedAt = nil
			}
		}
		err = q.UpdateChannel(ctx, store.UpdateChannelParams{
			Name: cur.name, CommissionBp: cur.commissionBP, PaymentMethodCode: cur.paymentMethodCode,
			ProviderCode: cur.providerCode, ProviderStoreRef: cur.providerStoreRef, InboundOutletID: cur.inboundOutlet,
			Sort: cur.sort, ArchivedAt: cur.archivedAt, BusinessID: businessID, ID: id,
		})
		if c, dup := constraint(err); dup {
			if c == "online_channels_name" {
				return api.ErrNameTaken
			}
			return err
		}
		if err != nil {
			return err
		}
		op := "upsert"
		if cur.archivedAt != nil {
			op = "archive"
		}
		if err := changed(ctx, q, businessID, id, op); err != nil {
			return err
		}
		n, err := q.ListPrices(ctx, store.ListPricesParams{BusinessID: businessID, ChannelID: id})
		if err != nil {
			return err
		}
		cur.priceCount = int32(len(n))
		out = s.coded(cur.channel())
		return nil
	})
	return out, err
}

// Prices implements api.Service.
func (s *Service) Prices(ctx context.Context, businessID, channelID uuid.UUID) ([]api.Price, error) {
	ctx = tenant.WithBusiness(ctx, businessID)
	var out []api.Price
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		if _, err := getChannel(ctx, q, businessID, channelID); err != nil {
			return err
		}
		var err error
		out, err = listPrices(ctx, q, businessID, channelID)
		return err
	})
	return out, err
}

func listPrices(ctx context.Context, q *store.Queries, businessID, channelID uuid.UUID) ([]api.Price, error) {
	rows, err := q.ListPrices(ctx, store.ListPricesParams{BusinessID: businessID, ChannelID: channelID})
	if err != nil {
		return nil, err
	}
	out := make([]api.Price, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.Price{VariantID: r.VariantID, Price: r.Price})
	}
	return out, nil
}

// SetPrices implements api.Service.
func (s *Service) SetPrices(ctx context.Context, businessID, channelID uuid.UUID, items []api.PriceInput) ([]api.Price, error) {
	if len(items) > api.MaxPriceBatch {
		return nil, api.ErrInvalid.WithDetail("Paling banyak %d harga sekali kirim.", api.MaxPriceBatch)
	}
	ids := make([]uuid.UUID, 0, len(items))
	seen := map[uuid.UUID]bool{}
	for _, it := range items {
		if seen[it.VariantID] {
			return nil, api.ErrInvalid.WithDetail("Varian %s muncul dua kali.", it.VariantID)
		}
		seen[it.VariantID] = true
		ids = append(ids, it.VariantID)
		if it.Price != nil && (*it.Price < 0 || *it.Price > api.MaxPrice) {
			return nil, api.ErrInvalid.WithField("price", "range", "Harga 0 sampai 2.000.000.000 rupiah.")
		}
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var out []api.Price
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		q := store.New(tx)
		if _, err := getChannel(ctx, q, businessID, channelID); err != nil {
			return err
		}
		n, err := q.CountVariants(ctx, store.CountVariantsParams{BusinessID: businessID, Ids: ids})
		if err != nil {
			return err
		}
		if int(n) != len(ids) {
			return api.ErrInvalid.WithField("variant_id", "unknown", "Ada varian yang tidak dikenal.")
		}
		for _, it := range items {
			if it.Price == nil {
				err = q.DeletePrice(ctx, store.DeletePriceParams{BusinessID: businessID, ChannelID: channelID, VariantID: it.VariantID})
			} else {
				err = q.UpsertPrice(ctx, store.UpsertPriceParams{BusinessID: businessID, ChannelID: channelID, VariantID: it.VariantID, Price: *it.Price})
			}
			if err != nil {
				return err
			}
		}
		if len(items) > 0 {
			if err := changed(ctx, q, businessID, channelID, "upsert"); err != nil {
				return err
			}
		}
		out, err = listPrices(ctx, q, businessID, channelID)
		return err
	})
	return out, err
}
