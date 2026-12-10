package sales

// "Sedang dibuka di K2" (CORE-14 rule 5): an online, soft hold of an open bill by the device that
// has it on screen. Other devices may still add items (that goes through the outbox and is merged
// per line) but do not offer Bayar while another device holds the bill. The hold expires
// api.ClaimTTL after the holder's last renewal, so a tablet that crashed or went offline never
// locks a bill for good. It is advisory: the server still accepts a payment pushed from offline
// (money moved), and a second payment of the same bill is flagged double_payment.
//
// A change of holder (taken, released, expired and taken by another) writes change_log, so the
// other tablets see it on their next pull; every claim and renewal is also signalled on the stream.

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/sales/api"
	"pos/api/internal/core/sales/store"
	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/stream"
	"pos/api/internal/platform/tenant"
)

// OpenOrderService implements api.OpenOrders.
type OpenOrderService struct {
	run *tenant.Runner
	ttl time.Duration
}

var _ api.OpenOrders = (*OpenOrderService)(nil)

// NewOpenOrders returns the open-bill service with the hold time of CORE-14 (two minutes).
func NewOpenOrders(run *tenant.Runner) *OpenOrderService {
	return &OpenOrderService{run: run, ttl: api.ClaimTTL}
}

// SetClaimTTL changes how long a hold lasts without renewal (tests).
func (s *OpenOrderService) SetClaimTTL(d time.Duration) {
	if d > 0 {
		s.ttl = d
	}
}

var errNotOpen = apperr.New(apperr.KindNotFound, api.RejectOrderNotOpen, "Tagihan tidak terbuka").
	WithDetail("Tagihan ini tidak ada, sudah dibayar, dibagi, atau dibatalkan.")

// Claim implements api.OpenOrders.
func (s *OpenOrderService) Claim(ctx context.Context, d syncapi.Device, orderID uuid.UUID) (api.Claim, error) {
	var out api.Claim
	err := s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		o, err := q.GetOpenOrderOutlet(ctx, store.GetOpenOrderOutletParams{BusinessID: d.BusinessID, ID: orderID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (o.Status != "open" || o.OutletID != d.OutletID)) {
			return errNotOpen
		}
		if err != nil {
			return err
		}
		prev, err := q.GetOpenOrderClaim(ctx, store.GetOpenOrderClaimParams{BusinessID: d.BusinessID, OrderID: orderID})
		hadPrev := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		row, err := q.ClaimOpenOrder(ctx, store.ClaimOpenOrderParams{
			BusinessID: d.BusinessID, OrderID: orderID, OutletID: d.OutletID, DeviceID: d.ID, TtlSeconds: s.ttl.Seconds(),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// Held by another device whose hold has not expired. Read the hold again: prev was read
			// before the insert and may be missing or stale when another device took the bill at the
			// same moment (the insert waited for its commit, a new statement sees it).
			cur, err := q.GetOpenOrderClaim(ctx, store.GetOpenOrderClaimParams{BusinessID: d.BusinessID, OrderID: orderID})
			if err != nil {
				return err
			}
			out = api.Claim{OrderID: orderID, DeviceID: cur.DeviceID, DeviceCode: cur.DeviceCode, ExpiresAt: cur.ExpiresAt.UTC()}
			return nil
		}
		if err != nil {
			return err
		}
		code, err := q.GetDeviceCode(ctx, store.GetDeviceCodeParams{BusinessID: d.BusinessID, ID: d.ID})
		if err != nil {
			return err
		}
		out = api.Claim{OrderID: orderID, Granted: true, DeviceID: d.ID, DeviceCode: code, ExpiresAt: row.ExpiresAt.UTC()}
		if !hadPrev || prev.DeviceID != d.ID || !prev.ExpiresAt.After(time.Now()) {
			if err := q.LogOpenOrderClaim(ctx, store.LogOpenOrderClaimParams{BusinessID: d.BusinessID, OutletID: nullUUID(d.OutletID), OrderID: orderID}); err != nil {
				return err
			}
		}
		return notifyClaim(ctx, tx, d, orderID, &out)
	})
	return out, err
}

// Release implements api.OpenOrders.
func (s *OpenOrderService) Release(ctx context.Context, d syncapi.Device, orderID uuid.UUID) error {
	return s.run.Tx(ctx, d.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		n, err := q.ReleaseOpenOrderClaim(ctx, store.ReleaseOpenOrderClaimParams{BusinessID: d.BusinessID, OrderID: orderID, DeviceID: nullUUID(d.ID)})
		if err != nil || n == 0 {
			return err
		}
		if err := q.LogOpenOrderClaim(ctx, store.LogOpenOrderClaimParams{BusinessID: d.BusinessID, OutletID: nullUUID(d.OutletID), OrderID: orderID}); err != nil {
			return err
		}
		return notifyClaim(ctx, tx, d, orderID, nil)
	})
}

// notifyClaim signals the outlet's streams that the hold of a bill changed. c nil: released.
func notifyClaim(ctx context.Context, tx pgx.Tx, d syncapi.Device, orderID uuid.UUID, c *api.Claim) error {
	data := map[string]any{"order_id": orderID, "device_id": nil, "device_code": nil, "expires_at": nil}
	if c != nil {
		data["device_id"], data["device_code"], data["expires_at"] = c.DeviceID, c.DeviceCode, c.ExpiresAt
	}
	b, _ := json.Marshal(data)
	outlet := d.OutletID
	return stream.Notify(ctx, tx, stream.Event{Type: stream.TypeOpenOrderClaim, BusinessID: d.BusinessID, OutletID: &outlet, Data: b})
}
