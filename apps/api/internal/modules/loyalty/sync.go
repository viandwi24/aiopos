package loyalty

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	platform "pos/api/internal/core/platform/api"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/loyalty/api"
	"pos/api/internal/modules/loyalty/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// DeviceProgram is the "loyalty_program" entity: the rules and tiers, one record per business.
type DeviceProgram struct {
	ID              uuid.UUID    `json:"id"`
	EarnAmount      int64        `json:"earn_amount"`
	EarnPoints      int32        `json:"earn_points"`
	RedeemValue     int64        `json:"redeem_value"`
	RedeemMinPoints int32        `json:"redeem_min_points"`
	RedeemMaxBP     int32        `json:"redeem_max_bp"`
	Tiers           []DeviceTier `json:"tiers"`
	// Rewards are the items points can buy (PAR-12): on and not archived.
	Rewards []DeviceReward `json:"rewards"`
}

// DeviceReward is one reward inside DeviceProgram. ProductID comes from the catalog so the till can add the line.
type DeviceReward struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	VariantID  uuid.UUID `json:"variant_id"`
	ProductID  uuid.UUID `json:"product_id"`
	PointsCost int32     `json:"points_cost"`
}

// DeviceTier is one tier inside DeviceProgram.
type DeviceTier struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	MinPoints    int64     `json:"min_points"`
	MultiplierBP int32     `json:"earn_multiplier_bp"`
}

// DevicePromo is the "loyalty_promo" entity.
type DevicePromo struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Active      bool       `json:"active"`
	StartsOn    *string    `json:"starts_on"`
	EndsOn      *string    `json:"ends_on"`
	DaysMask    int32      `json:"days_mask"`
	StartMinute *int32     `json:"start_minute"`
	EndMinute   *int32     `json:"end_minute"`
	MinSubtotal int64      `json:"min_subtotal"`
	MembersOnly bool       `json:"members_only"`
	Scope       string     `json:"scope"`
	CategoryID  *uuid.UUID `json:"category_id"`
	ProductID   *uuid.UUID `json:"product_id"`
	RewardKind  string     `json:"reward_kind"`
	RewardValue int64      `json:"reward_value"`
}

// DeviceBalance is the "loyalty_balance" entity; its id is the customer id.
type DeviceBalance struct {
	ID             uuid.UUID `json:"id"`
	Points         int64     `json:"points"`
	LifetimePoints int64     `json:"lifetime_points"`
	// Active is false for a member the owner switched off: the till offers no points or rewards for them.
	Active bool `json:"active"`
}

// ProgramReader serves "loyalty_program": a single record whose id is ProgramID(business).
func ProgramReader() syncapi.Reader { return programReader{} }

type programReader struct{}

func program(ctx context.Context, q *store.Queries, businessID uuid.UUID) (json.RawMessage, error) {
	set, err := readSettings(ctx, q, businessID)
	if err != nil {
		return nil, err
	}
	tiers, err := q.ListTiers(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("tiers: %w", err)
	}
	p := DeviceProgram{
		ID: ProgramID(businessID), EarnAmount: set.EarnAmount, EarnPoints: set.EarnPoints, RedeemValue: set.RedeemValue,
		RedeemMinPoints: set.RedeemMinPoints, RedeemMaxBP: set.RedeemMaxBP, Tiers: make([]DeviceTier, 0, len(tiers)),
		Rewards: []DeviceReward{},
	}
	rewards, err := q.DeviceRewards(ctx, businessID)
	if err != nil {
		return nil, fmt.Errorf("rewards: %w", err)
	}
	for _, r := range rewards {
		p.Rewards = append(p.Rewards, DeviceReward{ID: r.ID, Name: r.Name, VariantID: r.VariantID, ProductID: r.ProductID, PointsCost: r.PointsCost})
	}
	for _, t := range tiers {
		p.Tiers = append(p.Tiers, DeviceTier{ID: t.ID, Name: t.Name, MinPoints: t.MinPoints, MultiplierBP: t.EarnMultiplierBp})
	}
	return json.Marshal(p)
}

func (programReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	out := map[uuid.UUID]json.RawMessage{}
	id := ProgramID(d.BusinessID)
	for _, x := range ids {
		if x == id {
			raw, err := program(ctx, store.New(tx), d.BusinessID)
			if err != nil {
				return nil, err
			}
			out[id] = raw
		}
	}
	return out, nil
}

func (programReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	id := ProgramID(d.BusinessID)
	if limit < 1 || id.String() <= after.String() {
		return nil, nil
	}
	raw, err := program(ctx, store.New(tx), d.BusinessID)
	if err != nil {
		return nil, err
	}
	return []syncapi.Item{{ID: id, Data: raw}}, nil
}

// PromoReader serves "loyalty_promo": every promo that is not archived (the device decides by the
// schedule and by `active`).
func PromoReader() syncapi.Reader { return promoReader{} }

type promoReader struct{}

type devicePromoRow = store.DevicePromosByIDRow

func devicePromo(r devicePromoRow) (json.RawMessage, error) {
	return json.Marshal(DevicePromo{
		ID: r.ID, Name: r.Name, Active: r.Active, StartsOn: dateText(r.StartsOn), EndsOn: dateText(r.EndsOn),
		DaysMask: int32(r.DaysMask), StartMinute: int2Ptr(r.StartMinute), EndMinute: int2Ptr(r.EndMinute),
		MinSubtotal: r.MinSubtotal, MembersOnly: r.MembersOnly, Scope: r.Scope, CategoryID: nullUUIDPtr(r.CategoryID),
		ProductID: nullUUIDPtr(r.ProductID), RewardKind: r.RewardKind, RewardValue: r.RewardValue,
	})
}

func (promoReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).DevicePromosByID(ctx, store.DevicePromosByIDParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		if r.ArchivedAt != nil {
			continue // archived: gone for the device
		}
		raw, err := devicePromo(r)
		if err != nil {
			return nil, err
		}
		out[r.ID] = raw
	}
	return out, nil
}

func (promoReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).DevicePromos(ctx, store.DevicePromosParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := devicePromo(devicePromoRow(r))
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.ID, Data: raw})
	}
	return items, nil
}

// BalanceReader serves "loyalty_balance": the points of every customer that has some.
func BalanceReader() syncapi.Reader { return balanceReader{} }

type balanceReader struct{}

func (balanceReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).DeviceBalancesByID(ctx, store.DeviceBalancesByIDParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DeviceBalance{ID: r.CustomerID, Points: r.Points, LifetimePoints: r.LifetimePoints, Active: r.Active})
		if err != nil {
			return nil, err
		}
		out[r.CustomerID] = raw
	}
	return out, nil
}

func (balanceReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).DeviceBalances(ctx, store.DeviceBalancesParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := json.Marshal(DeviceBalance{ID: r.CustomerID, Points: r.Points, LifetimePoints: r.LifetimePoints, Active: r.Active})
		if err != nil {
			return nil, err
		}
		items = append(items, syncapi.Item{ID: r.CustomerID, Data: raw})
	}
	return items, nil
}

func reject(code, title, format string, args ...any) *apperr.Error {
	return apperr.New(apperr.KindUnprocessable, code, title).WithDetail(format, args...)
}

// Redeem is the handler of the mutation loyalty.redeem: the cashier took points from a customer for a
// sale that already has the matching discount. The mutation is pushed right after the order.complete
// that carries the discount. It is idempotent on the order (source key "redeem:<order>") and on the
// mutation id. A balance below the points is rejected (insufficient_points): the sale itself is
// stored by order.complete anyway, and the rejection is shown to the owner under "Perlu ditinjau"
// (docs/specs/modules/loyalty-promo.md "Tukar poin dan offline").
func Redeem(modules platform.Modules) syncapi.Handler {
	return syncapi.HandlerFunc(func(ctx context.Context, tx pgx.Tx, d syncapi.Device, m syncapi.Mutation) (syncapi.Verdict, error) {
		var p struct {
			OrderID    uuid.UUID `json:"order_id"`
			CustomerID uuid.UUID `json:"customer_id"`
			Points     int64     `json:"points"`
		}
		if err := json.Unmarshal(m.Payload, &p); err != nil || p.OrderID == uuid.Nil || p.CustomerID == uuid.Nil ||
			p.Points < 1 || p.Points > MaxPoints {
			return syncapi.Verdict{}, reject(api.RejectInvalidPayload, "Isi tukar poin tidak valid",
				"Butuh order_id, customer_id, dan points antara 1 dan %d.", MaxPoints)
		}
		on, err := modules.ActiveKeys(tenant.WithBusiness(ctx, d.BusinessID), tx)
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if !on[api.Key] {
			return syncapi.Verdict{}, reject(api.RejectModuleInactive, "Modul loyalti tidak aktif",
				"Modul Loyalti dan promo mati; poin tidak ditukar.")
		}
		q := store.New(tx)
		actor, err := q.GetActor(ctx, store.GetActorParams{BusinessID: d.BusinessID, ID: m.ActorID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownActor, "Kasir bukan anggota usaha ini", "actor_id %s tidak dikenal di usaha ini.", m.ActorID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		verdict := syncapi.Verdict{}
		if actor.Status != "active" || !auth.Effective(auth.Role(actor.Role), actor.PermissionsAdd, actor.PermissionsRemove).Has(auth.LoyaltyRedeem) {
			verdict = syncapi.Verdict{NeedsReview: true, Code: api.ReviewActorPermission}
		}
		if b, err := q.GetBalance(ctx, store.GetBalanceParams{BusinessID: d.BusinessID, CustomerID: p.CustomerID}); err == nil && !b.Active {
			return syncapi.Verdict{}, reject(api.RejectInactiveMember, "Member dinonaktifkan",
				"Pelanggan %s dinonaktifkan di program loyalti; poin tidak ditukar.", p.CustomerID)
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, err
		}
		c, err := q.CustomerExists(ctx, store.CustomerExistsParams{BusinessID: d.BusinessID, ID: p.CustomerID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownCustomer, "Pelanggan tidak dikenal", "Pelanggan %s tidak ada di usaha ini.", p.CustomerID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		_ = c
		// A redemption belongs to a sale that is on the server, of this customer. Without that a forged device
		// could take any customer's points. A redemption already taken with the sale must say the same thing.
		order, err := q.OrderCustomer(ctx, store.OrderCustomerParams{BusinessID: d.BusinessID, ID: p.OrderID})
		if errors.Is(err, pgx.ErrNoRows) {
			return syncapi.Verdict{}, reject(api.RejectUnknownOrder, "Pesanan tidak ada di server",
				"Pesanan %s belum atau tidak tersimpan di server; poin tidak ditukar.", p.OrderID)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		if !order.Valid || order.UUID != p.CustomerID {
			return syncapi.Verdict{}, reject(api.RejectOrderCustomer, "Pesanan milik pelanggan lain",
				"Pesanan %s bukan milik pelanggan %s.", p.OrderID, p.CustomerID)
		}
		key := "redeem:" + p.OrderID.String()
		entries, err := q.LedgerOfOrder(ctx, store.LedgerOfOrderParams{BusinessID: d.BusinessID, OrderID: uuid.NullUUID{UUID: p.OrderID, Valid: true}})
		if err != nil {
			return syncapi.Verdict{}, err
		}
		for _, e := range entries {
			if e.SourceKey == key {
				if e.CustomerID != p.CustomerID || int64(e.Points) != -p.Points {
					return syncapi.Verdict{NeedsReview: true, Code: api.ReviewRedeemMismatch}, nil
				}
				return verdict, nil
			}
		}
		_, after, err := post(ctx, q, d.BusinessID, posting{
			Customer: p.CustomerID, Kind: kindRedeem, Points: -p.Points, OrderID: uuid.NullUUID{UUID: p.OrderID, Valid: true},
			Key: "redeem:" + p.OrderID.String(), ID: m.ID, By: uuid.NullUUID{UUID: m.ActorID, Valid: true}, At: m.CreatedAt,
		})
		if errors.Is(err, errInsufficient) {
			return syncapi.Verdict{}, reject(api.RejectInsufficientPoints, "Poin tidak cukup",
				"Saldo poin pelanggan %s di server %d, kurang dari %d yang ditukar.", p.CustomerID, after.Points, p.Points)
		}
		if err != nil {
			return syncapi.Verdict{}, err
		}
		return verdict, nil
	})
}
