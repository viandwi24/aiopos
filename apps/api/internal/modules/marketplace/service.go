package marketplace

import (
	"context"
	"encoding/json"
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
	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/marketplace/api"
	"pos/api/internal/modules/marketplace/provider"
	"pos/api/internal/modules/marketplace/store"
	"pos/api/internal/platform/tenant"
)

// Push queue timing (docs/specs/modules/sales-marketplace.md, assumptions in docs/PROJECT.md): our own numbers,
// not a marketplace's rate limit.
const (
	// Debounce is how long a stock change waits for more changes of the same listing before one push.
	Debounce = 5 * time.Second
	// MaxDelay caps the wait: a listing that changes all the time still pushes at least this often.
	MaxDelay = 60 * time.Second
	// BackoffBase doubles per failed attempt up to BackoffMax.
	BackoffBase = 30 * time.Second
	BackoffMax  = 15 * time.Minute
	// MaxPastAge is how far back a provider's order timestamp is believed.
	MaxPastAge = 30 * 24 * time.Hour
	// MaxAttempts failed pushes make a job dead; a manual push or the next stock change revives it.
	MaxAttempts = 8
	// LockFor is how long a worker owns a claimed job.
	LockFor = time.Minute
	// WorkerEvery is the interval of the job on internal/platform/jobs.
	WorkerEvery = 5 * time.Second
	// ClaimPerRun is how many jobs one worker pass takes per business.
	ClaimPerRun = 50
)

// Service implements api.Service and runs the push worker.
type Service struct {
	run      *tenant.Runner
	modules  platform.Modules
	business platform.Business
	stock    stockapi.ExternalSaleRecorder
	provider provider.Provider // nil: no provider (MARKETPLACE_PROVIDER=none)
	mock     *provider.Mock    // set when provider is the mock, for the simulator
	now      func() time.Time
}

var _ api.Service = (*Service)(nil)

// Options are what main passes in. Provider nil means the provider flag is off.
type Options struct {
	Provider provider.Provider
	Now      func() time.Time
}

// NewService returns the service. stock writes the ledger rows of marketplace orders (core/stock public API).
func NewService(run *tenant.Runner, modules platform.Modules, business platform.Business, stock stockapi.ExternalSaleRecorder, opt Options) *Service {
	s := &Service{run: run, modules: modules, business: business, stock: stock, provider: opt.Provider, now: opt.Now}
	if s.now == nil {
		s.now = time.Now
	}
	if m, ok := opt.Provider.(*provider.Mock); ok {
		s.mock = m
	}
	return s
}

func (s *Service) active(ctx context.Context, tx pgx.Tx) error {
	keys, err := s.modules.ActiveKeys(ctx, tx)
	if err != nil {
		return err
	}
	if !keys[api.Key] {
		return api.ErrNotActive.WithDetail("Nyalakan modul Marketplace lebih dulu.")
	}
	return nil
}

// tx opens a transaction and refuses it when the module is off.
func (s *Service) tx(ctx context.Context, businessID uuid.UUID, write bool, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries) error) error {
	ctx = tenant.WithBusiness(ctx, businessID)
	body := func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		return fn(ctx, tx, store.New(tx))
	}
	if write {
		return s.run.Tx(ctx, businessID, body)
	}
	return s.run.ReadTx(ctx, businessID, body)
}

func invalid(field, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return api.ErrInvalid.WithDetail("%s", msg).WithField(field, "invalid", msg)
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func nullUUID(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil} }

func isUnique(err error) (string, bool) {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return pg.ConstraintName, true
	}
	return "", false
}

func audit(ctx context.Context, q *store.Queries, businessID uuid.UUID, by api.Actor, action string, target uuid.UUID, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, Action: action,
		TargetType: text("marketplace"), TargetID: nullUUID(target), Data: raw,
	})
}

// shopOf converts a row of GetShop or ListShops (same columns, two generated types).
func shopOf[R store.GetShopRow | store.ListShopsRow](row R) api.Shop {
	r := store.GetShopRow(row)
	return api.Shop{
		ID: r.ID, ProviderCode: r.ProviderCode, Name: r.Name, ShopRef: r.ShopRef, OutletID: r.OutletID, OutletName: r.OutletName,
		BufferQty: int(r.BufferQty), FeeBP: int(r.FeeBp), Archived: r.ArchivedAt != nil,
		ListingCount: int(r.ListingCount), MappedCount: int(r.MappedCount), FailedCount: int(r.FailedCount),
	}
}

func (s *Service) readShop(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (api.Shop, error) {
	r, err := q.GetShop(ctx, store.GetShopParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Shop{}, api.ErrShopNotFound
	}
	if err != nil {
		return api.Shop{}, fmt.Errorf("get marketplace shop: %w", err)
	}
	return s.withCode(shopOf(r)), nil
}

// withCode adds the connect code the provider needs to prove the shop is the owner's.
func (s *Service) withCode(sh api.Shop) api.Shop {
	if cc, ok := s.provider.(provider.ConnectCoder); ok {
		c := cc.ConnectCode(sh.ID, sh.ShopRef)
		sh.ConnectCode = &c
	}
	return sh
}

// Shops implements api.Service.
func (s *Service) Shops(ctx context.Context, businessID uuid.UUID, includeArchived bool) ([]api.Shop, error) {
	var out []api.Shop
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListShops(ctx, store.ListShopsParams{BusinessID: businessID, IncludeArchived: includeArchived})
		if err != nil {
			return fmt.Errorf("list marketplace shops: %w", err)
		}
		out = make([]api.Shop, 0, len(rows))
		for _, r := range rows {
			out = append(out, s.withCode(shopOf(r)))
		}
		return nil
	})
	return out, err
}

func cleanName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > api.MaxNameLen {
		return "", invalid("name", "Nama toko wajib dan paling panjang %d karakter.", api.MaxNameLen)
	}
	return n, nil
}

func checkShopNumbers(buffer, fee int) error {
	if buffer < 0 || buffer > api.MaxBuffer {
		return invalid("buffer_qty", "Stok cadangan 0 sampai %d.", api.MaxBuffer)
	}
	if fee < 0 || fee > api.MaxFeeBP {
		return invalid("fee_bp", "Perkiraan biaya 0 sampai %d basis poin.", api.MaxFeeBP)
	}
	return nil
}

// ConnectShop implements api.Service. Only the mock provider exists; connecting is recording the shop reference.
func (s *Service) ConnectShop(ctx context.Context, businessID uuid.UUID, in api.ShopInput, by api.Actor) (api.Shop, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return api.Shop{}, err
	}
	if in.ID == uuid.Nil {
		return api.Shop{}, invalid("id", "Id toko wajib (UUIDv7 dari klien).")
	}
	if in.OutletID == uuid.Nil {
		return api.Shop{}, invalid("outlet_id", "Pilih outlet yang stoknya dijual di toko ini.")
	}
	if err := checkShopNumbers(in.BufferQty, in.FeeBP); err != nil {
		return api.Shop{}, err
	}
	code := strings.ToLower(strings.TrimSpace(in.ProviderCode))
	if code == "" {
		code = provider.MockCode
	}
	if code != provider.MockCode {
		return api.Shop{}, invalid("provider_code", "Hanya penyedia tiruan (%s) yang tersedia.", provider.MockCode)
	}
	ref := strings.TrimSpace(in.ShopRef)
	if ref == "" {
		ref = "MOCK-" + strings.ToUpper(in.ID.String()[len(in.ID.String())-8:])
	}
	if len(ref) > api.MaxRefLen {
		return api.Shop{}, invalid("shop_ref", "Referensi toko paling panjang %d karakter.", api.MaxRefLen)
	}
	var out api.Shop
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		if ok, err := q.OutletActive(ctx, store.OutletActiveParams{BusinessID: businessID, ID: in.OutletID}); err != nil {
			return err
		} else if !ok {
			return invalid("outlet_id", "Outlet tidak ditemukan.")
		}
		if existing, err := s.readShop(ctx, q, businessID, in.ID); err == nil {
			out = existing // the same id again: the shop that exists
			return nil
		}
		shops, err := q.ListShops(ctx, store.ListShopsParams{BusinessID: businessID})
		if err != nil {
			return err
		}
		if len(shops) >= api.MaxShops {
			return invalid("name", "Paling banyak %d toko.", api.MaxShops)
		}
		_, err = q.InsertShop(ctx, store.InsertShopParams{
			ID: in.ID, BusinessID: businessID, ProviderCode: code, Name: name, ShopRef: ref, OutletID: in.OutletID,
			BufferQty: int32(in.BufferQty), FeeBp: int32(in.FeeBP),
		})
		if err != nil {
			return fmt.Errorf("insert marketplace shop: %w", err)
		}
		if err := audit(ctx, q, businessID, by, "marketplace.shop_connected", in.ID, map[string]any{"provider": code, "name": name}); err != nil {
			return err
		}
		out, err = s.readShop(ctx, q, businessID, in.ID)
		return err
	})
	return out, err
}

// UpdateShop implements api.Service. A new buffer or outlet changes every pushed quantity, so every mapped
// listing is queued again.
func (s *Service) UpdateShop(ctx context.Context, businessID, id uuid.UUID, p api.ShopPatch, by api.Actor) (api.Shop, error) {
	var out api.Shop
	err := s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		cur, err := s.readShop(ctx, q, businessID, id)
		if err != nil {
			return err
		}
		name, outlet, buffer, fee, archived := cur.Name, cur.OutletID, cur.BufferQty, cur.FeeBP, cur.Archived
		if p.Name != nil {
			if name, err = cleanName(*p.Name); err != nil {
				return err
			}
		}
		if p.OutletID != nil {
			if ok, err := q.OutletActive(ctx, store.OutletActiveParams{BusinessID: businessID, ID: *p.OutletID}); err != nil {
				return err
			} else if !ok {
				return invalid("outlet_id", "Outlet tidak ditemukan.")
			}
			outlet = *p.OutletID
		}
		if p.BufferQty != nil {
			buffer = *p.BufferQty
		}
		if p.FeeBP != nil {
			fee = *p.FeeBP
		}
		if err := checkShopNumbers(buffer, fee); err != nil {
			return err
		}
		var archivedAt *time.Time
		if p.Archived != nil {
			archived = *p.Archived
		}
		if archived && !cur.Archived {
			at := s.now().UTC()
			archivedAt = &at
		}
		if err := q.UpdateShop(ctx, store.UpdateShopParams{
			BusinessID: businessID, ID: id, Name: name, OutletID: outlet, BufferQty: int32(buffer), FeeBp: int32(fee), ArchivedAt: archivedAt,
		}); err != nil {
			return fmt.Errorf("update marketplace shop: %w", err)
		}
		if !archived && (buffer != cur.BufferQty || outlet != cur.OutletID || cur.Archived) {
			if err := s.enqueueShop(ctx, q, businessID, id); err != nil {
				return err
			}
		}
		if err := audit(ctx, q, businessID, by, "marketplace.shop_updated", id, map[string]any{
			"buffer_qty": buffer, "fee_bp": fee, "archived": archived,
		}); err != nil {
			return err
		}
		out, err = s.readShop(ctx, q, businessID, id)
		return err
	})
	return out, err
}
