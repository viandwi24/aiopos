package storefront

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/storefront/api"
	"pos/api/internal/modules/storefront/provider"
	"pos/api/internal/modules/storefront/store"
	"pos/api/internal/platform/tenant"
)

// shipRank keeps a late notification from moving a shipment backwards.
var shipRank = map[string]int{api.ShipCreated: 0, api.ShipPickedUp: 1, api.ShipInTransit: 2, api.ShipDelivered: 3, api.ShipFailed: 3}

// HandleWebhook implements api.Admin: signature first, then the reference, then one event row (replay guard), then the
// shipment. A bad signature leaves nothing (anyone can send one). A resend of the same event id changes nothing.
func (s *Service) HandleWebhook(ctx context.Context, providerCode string, h http.Header, body []byte) error {
	p := s.courier
	if p == nil || p.Code() != providerCode {
		return api.ErrProviderOff
	}
	ev, err := p.ParseWebhook(h, body)
	switch {
	case errors.Is(err, provider.ErrSignature):
		return api.ErrSignature
	case err != nil:
		return api.ErrInvalid.WithDetail("Notifikasi tidak dapat dibaca.")
	}
	var businessID, shipmentID, orderID uuid.UUID
	err = s.run.LookupTx(ctx, tenant.Lookup{ShipmentRef: ev.ProviderRef}, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).FindShipmentByRef(ctx, text(ev.ProviderRef))
		if err != nil {
			return err
		}
		businessID, shipmentID, orderID = row.BusinessID, row.ID, row.OrderID
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.ErrUnknownShip
	}
	if err != nil {
		return err
	}
	at := ev.OccurredAt
	if at.IsZero() || at.After(s.now().Add(time.Hour)) {
		at = s.now()
	}
	err = s.tx(ctx, businessID, true, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		sh, err := q.LockShipment(ctx, store.LockShipmentParams{BusinessID: businessID, ID: shipmentID})
		if err != nil {
			return err
		}
		n, err := q.InsertShipmentEvent(ctx, store.InsertShipmentEventParams{ID: newID(), BusinessID: businessID, ShipmentID: shipmentID,
			EventID: ev.EventID, Status: ev.Status, Note: text(ev.Note), OccurredAt: at})
		if err != nil {
			return err
		}
		if n == 0 {
			return nil // the same event again
		}
		if shipRank[ev.Status] > shipRank[sh.Status] || (ev.Status == api.ShipFailed && sh.Status != api.ShipDelivered) {
			if _, err := q.SetShipmentStatus(ctx, store.SetShipmentStatusParams{BusinessID: businessID, ID: shipmentID, Status: ev.Status}); err != nil {
				return err
			}
		}
		if ev.Status != api.ShipDelivered {
			return nil
		}
		o, err := q.LockOrder(ctx, store.LockOrderParams{BusinessID: businessID, ID: orderID})
		if err != nil || o.Status != api.StatusShipped {
			return err
		}
		if _, err := q.SetOrderStatus(ctx, store.SetOrderStatusParams{BusinessID: businessID, ID: orderID, Status: api.StatusDelivered, FromStatus: o.Status}); err != nil {
			return err
		}
		if err := addEvent(ctx, q, businessID, orderID, "status", o.Status, api.StatusDelivered, "Kurir melaporkan terkirim", uuid.Nil); err != nil {
			return err
		}
		return logOrder(ctx, q, businessID, o.OutletID, orderID, visibleToTill(api.StatusDelivered, o.OrderID.Valid))
	})
	if errors.Is(err, api.ErrNotActive) {
		return api.ErrUnknownShip // a module that is off looks like an unknown shipment to the provider
	}
	return err
}

// SimulateCourier implements api.Admin: the mock courier's button. It signs a notification and feeds it through
// HandleWebhook, so the path is the real one.
func (s *Service) SimulateCourier(ctx context.Context, businessID, id uuid.UUID, status string) (api.OrderDetail, error) {
	if s.mock == nil {
		return api.OrderDetail{}, api.ErrProviderOff
	}
	switch status {
	case provider.StatusPickedUp, provider.StatusInTransit, provider.StatusDelivered, provider.StatusFailed:
	default:
		return api.OrderDetail{}, api.ErrInvalid.WithDetail("status simulasi tidak dikenal.")
	}
	var ref string
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		sh, err := q.GetShipmentByOrder(ctx, store.GetShipmentByOrderParams{BusinessID: businessID, OrderID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrUnknownShip
		}
		if err != nil {
			return err
		}
		if sh.Kind != "provider" || !sh.ProviderRef.Valid {
			return api.ErrInvalid.WithDetail("Pengiriman ini belum dipesan ke kurir (kirim pesanannya dulu).")
		}
		ref = sh.ProviderRef.String
		return nil
	})
	if err != nil {
		return api.OrderDetail{}, err
	}
	raw, err := json.Marshal(provider.MockNotification{EventID: uuid.Must(uuid.NewV7()).String(), ProviderRef: ref, Status: status,
		Note: "Simulasi kurir", OccurredAt: s.now().UTC().Truncate(time.Second)})
	if err != nil {
		return api.OrderDetail{}, err
	}
	h := http.Header{}
	h.Set(provider.MockSignatureHeader, s.mock.Sign(raw, s.now()))
	if err := s.HandleWebhook(ctx, provider.MockCode, h, raw); err != nil {
		return api.OrderDetail{}, err
	}
	return s.Order(ctx, businessID, id)
}
