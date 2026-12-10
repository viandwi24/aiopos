package marketplace

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	stockapi "pos/api/internal/core/stock/api"
	"pos/api/internal/modules/marketplace/api"
	"pos/api/internal/modules/marketplace/provider"
	"pos/api/internal/modules/marketplace/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/events"
	"pos/api/internal/platform/tenant"
)

// HandleWebhook implements api.Service: signature first, then the shop reference, then one event row (replay
// guard), then the order. A bad signature leaves nothing (anyone can send one). A resend of the same event id is
// answered like the first time and changes nothing.
func (s *Service) HandleWebhook(ctx context.Context, providerCode string, h http.Header, body []byte) error {
	p := s.provider
	if p == nil || p.Code() != providerCode {
		return api.ErrProviderOff
	}
	in, err := p.ParseWebhook(h, body)
	switch {
	case errors.Is(err, provider.ErrSignature):
		return api.ErrSignature
	case err != nil:
		return api.ErrInvalid.WithDetail("Notifikasi tidak dapat dibaca.")
	}
	in.OccurredAt = s.boundedTime(in.OccurredAt)

	// The shop reference is only a claim (any business may have typed it): take every claimant and keep the one
	// whose connect code matches. No code or no match answers like an unknown shop, so nothing tells whether
	// another business uses the reference.
	type claim struct{ business, shop uuid.UUID }
	var claims []claim
	err = s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select business_id, shop_id from marketplace_shop_lookup($1, $2)`, providerCode, in.ShopRef)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c claim
			if err := rows.Scan(&c.business, &c.shop); err != nil {
				return err
			}
			claims = append(claims, c)
		}
		return rows.Err()
	})
	if err != nil {
		return fmt.Errorf("marketplace shop lookup: %w", err)
	}
	coder, ok := p.(provider.ConnectCoder)
	if !ok {
		return api.ErrUnknownShop // a provider without a connect code proves no ownership, so it takes nothing
	}
	var businessID, shopID uuid.UUID
	for _, c := range claims {
		want := coder.ConnectCode(c.shop, in.ShopRef)
		if len(in.ConnectCode) == len(want) && subtle.ConstantTimeCompare([]byte(in.ConnectCode), []byte(want)) == 1 {
			businessID, shopID = c.business, c.shop
			break
		}
	}
	if shopID == uuid.Nil {
		return api.ErrUnknownShop
	}

	ctx = tenant.WithBusiness(ctx, businessID)
	return s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return api.ErrUnknownShop // a module that is off looks like an unknown shop to the provider
		}
		q := store.New(tx)
		evID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		n, err := q.InsertWebhookEvent(ctx, store.InsertWebhookEventParams{
			ID: evID, BusinessID: businessID, ProviderCode: providerCode, EventID: in.EventID, EventType: in.Type,
		})
		if err != nil {
			return fmt.Errorf("insert marketplace event: %w", err)
		}
		if n == 0 {
			return nil // the same event again
		}
		var orderID uuid.UUID
		if in.Type == provider.EventOrderCancelled {
			orderID, err = s.cancelOrder(ctx, tx, q, businessID, shopID, in)
		} else {
			orderID, err = s.createOrder(ctx, tx, q, businessID, shopID, in)
		}
		if err != nil || orderID == uuid.Nil {
			return err
		}
		return q.LinkWebhookEvent(ctx, store.LinkWebhookEventParams{
			BusinessID: businessID, ProviderCode: providerCode, EventID: in.EventID, OrderID: nullUUID(orderID),
		})
	})
}

type orderLineIn struct {
	id      uuid.UUID
	listing uuid.NullUUID
	variant uuid.NullUUID
	in      provider.Line
	lineNo  int
}

func (s *Service) createOrder(ctx context.Context, tx pgx.Tx, q *store.Queries, businessID, shopID uuid.UUID, in provider.Incoming) (uuid.UUID, error) {
	shop, err := s.readShop(ctx, q, businessID, shopID)
	if err != nil {
		return uuid.Nil, err
	}
	lines := make([]orderLineIn, 0, len(in.Lines))
	var total int64
	unmapped := 0
	for i, l := range in.Lines {
		// A listing the owner never imported appears with its first order, so it can be mapped afterwards.
		lid, err := uuid.NewV7()
		if err != nil {
			return uuid.Nil, err
		}
		title := l.Name
		if _, err := q.InsertListing(ctx, store.InsertListingParams{
			ID: lid, BusinessID: businessID, ShopID: shopID, ListingRef: l.ListingRef, Title: title, Sku: text(l.SKU),
		}); err != nil {
			return uuid.Nil, fmt.Errorf("order listing: %w", err)
		}
		lr, err := q.ListingByRef(ctx, store.ListingByRefParams{BusinessID: businessID, ShopID: shopID, ListingRef: l.ListingRef})
		if err != nil {
			return uuid.Nil, fmt.Errorf("order listing lookup: %w", err)
		}
		id, err := uuid.NewV7()
		if err != nil {
			return uuid.Nil, err
		}
		if !lr.VariantID.Valid {
			unmapped++
		}
		total += l.UnitPrice * l.Qty
		lines = append(lines, orderLineIn{id: id, listing: nullUUID(lr.ID), variant: lr.VariantID, in: l, lineNo: i + 1})
	}
	orderID, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	n, err := q.InsertOrder(ctx, store.InsertOrderParams{
		ID: orderID, BusinessID: businessID, ShopID: shopID, OutletID: shop.OutletID, ExternalRef: in.OrderRef,
		CustomerName: text(in.CustomerName), Note: text(in.Note), Total: total, FeeBp: int32(shop.FeeBP),
		UnmappedLines: int32(unmapped), OrderedAt: in.OccurredAt,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("insert marketplace order: %w", err)
	}
	if n == 0 {
		return uuid.Nil, nil // an order with this reference exists already (another event id for the same order)
	}
	var stockLines []stockapi.ExternalSaleLine
	for _, l := range lines {
		if err := q.InsertOrderLine(ctx, store.InsertOrderLineParams{
			ID: l.id, BusinessID: businessID, OrderID: orderID, LineNo: int32(l.lineNo), ListingID: l.listing,
			ListingRef: l.in.ListingRef, Name: l.in.Name, Sku: text(l.in.SKU), VariantID: l.variant, Qty: int32(l.in.Qty),
			UnitPrice: l.in.UnitPrice,
		}); err != nil {
			return uuid.Nil, fmt.Errorf("insert marketplace order line: %w", err)
		}
		if l.variant.Valid {
			stockLines = append(stockLines, stockapi.ExternalSaleLine{LineID: l.id, VariantID: l.variant.UUID, Qty: strconv.FormatInt(l.in.Qty, 10)})
		}
	}
	applied, err := s.stock.RecordExternalSale(ctx, tx, businessID, stockapi.ExternalSale{
		OrderID: orderID, Number: in.OrderRef, OutletID: shop.OutletID, Lines: stockLines, At: in.OccurredAt,
	})
	if err != nil {
		return uuid.Nil, err
	}
	if len(applied) > 0 {
		if err := q.SetLinesStockApplied(ctx, store.SetLinesStockAppliedParams{BusinessID: businessID, Ids: applied}); err != nil {
			return uuid.Nil, err
		}
	}
	return orderID, publish(ctx, tx, businessID, shop.OutletID, api.EventOrderReceived, in.OccurredAt, map[string]any{
		"order_id": orderID, "shop_id": shopID, "external_ref": in.OrderRef, "total": total,
		"line_count": len(lines), "unmapped_lines": unmapped,
	})
}

func (s *Service) cancelOrder(ctx context.Context, tx pgx.Tx, q *store.Queries, businessID, shopID uuid.UUID, in provider.Incoming) (uuid.UUID, error) {
	o, err := q.LockOrderByRef(ctx, store.LockOrderByRefParams{BusinessID: businessID, ShopID: shopID, ExternalRef: in.OrderRef})
	if errors.Is(err, pgx.ErrNoRows) {
		// The cancellation came before its order. Refuse with a retryable answer: the transaction rolls back (the event
		// id stays free), so the provider's retry is applied once the order is here.
		return uuid.Nil, api.ErrOrderNotSeen
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("lock marketplace order: %w", err)
	}
	if o.Status == api.OrderCancelled {
		return o.ID, nil
	}
	at := in.OccurredAt
	if err := q.CancelOrder(ctx, store.CancelOrderParams{BusinessID: businessID, ID: o.ID, At: &at}); err != nil {
		return uuid.Nil, fmt.Errorf("cancel marketplace order: %w", err)
	}
	lines, err := q.OrderLinesForStock(ctx, store.OrderLinesForStockParams{BusinessID: businessID, OrderID: o.ID})
	if err != nil {
		return uuid.Nil, err
	}
	var back []stockapi.ExternalSaleLine
	for _, l := range lines {
		if l.StockApplied && l.VariantID.Valid {
			back = append(back, stockapi.ExternalSaleLine{LineID: l.ID, VariantID: l.VariantID.UUID, Qty: strconv.Itoa(int(l.Qty))})
		}
	}
	if len(back) > 0 {
		if _, err := s.stock.RecordExternalSale(ctx, tx, businessID, stockapi.ExternalSale{
			OrderID: o.ID, Number: o.ExternalRef, OutletID: o.OutletID, Lines: back, Return: true, At: in.OccurredAt,
		}); err != nil {
			return uuid.Nil, err
		}
	}
	return o.ID, publish(ctx, tx, businessID, o.OutletID, api.EventOrderCancelled, in.OccurredAt, map[string]any{
		"order_id": o.ID, "shop_id": shopID, "external_ref": o.ExternalRef, "returned_lines": len(back),
	})
}

func publish(ctx context.Context, tx pgx.Tx, businessID, outletID uuid.UUID, typ string, at time.Time, payload map[string]any) error {
	ev, err := events.New(typ, businessID, payload)
	if err != nil {
		return err
	}
	ev.OutletID = nullUUID(outletID)
	if !at.IsZero() && !at.After(time.Now()) {
		ev.OccurredAt = at.UTC()
	}
	return events.Publish(ctx, tx, ev)
}

// Simulate implements api.Service: the dev simulator signs a notification for the shop and feeds it through
// HandleWebhook, so the path is the real one.
func (s *Service) Simulate(ctx context.Context, businessID, shopID uuid.UUID, in api.SimulatedEvent) (string, error) {
	if s.mock == nil {
		return "", api.ErrProviderOff
	}
	var ref string
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		shop, err := s.readShop(ctx, q, businessID, shopID)
		if err != nil {
			return err
		}
		if shop.ProviderCode != provider.MockCode {
			return api.ErrProviderOff
		}
		ref = shop.ShopRef
		return nil
	})
	if err != nil {
		return "", err
	}
	typ := in.Type
	if typ == "" {
		typ = provider.EventOrderCreated
	}
	orderRef := strings.TrimSpace(in.OrderRef)
	if orderRef == "" {
		orderRef = "MPO-" + strings.ToUpper(uuid.NewString()[:8])
	}
	n := provider.MockNotification{
		EventID: uuid.Must(uuid.NewV7()).String(), Type: typ, ShopRef: ref, OrderRef: orderRef, Lines: in.Lines, ConnectCode: s.mock.ConnectCode(shopID, ref),
		OccurredAt: s.now().UTC().Truncate(time.Second),
	}
	raw, err := json.Marshal(n)
	if err != nil {
		return "", err
	}
	h := http.Header{}
	h.Set(provider.MockSignatureHeader, s.mock.Sign(raw, s.now()))
	return n.EventID, s.HandleWebhook(ctx, provider.MockCode, h, raw)
}

// Orders implements api.Service.
func (s *Service) Orders(ctx context.Context, businessID uuid.UUID, oq api.OrderQuery) ([]api.Order, string, error) {
	limit := oq.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	p := store.ListOrdersParams{BusinessID: businessID, OutletIds: oq.Outlets, Lim: int32(limit + 1)}
	if oq.ShopID != nil {
		p.ShopID = nullUUID(*oq.ShopID)
	}
	if oq.Status != "" {
		if oq.Status != api.OrderActive && oq.Status != api.OrderCancelled {
			return nil, "", apperr.ErrBadRequest.WithDetail("status harus active atau cancelled.")
		}
		p.Status = text(oq.Status)
	}
	if oq.Cursor != "" {
		at, id, err := parseCursor(oq.Cursor)
		if err != nil {
			return nil, "", apperr.ErrBadRequest.WithDetail("cursor tidak valid.")
		}
		p.AfterAt, p.AfterID = &at, nullUUID(id)
	}
	var out []api.Order
	next := ""
	err := s.tx(ctx, businessID, false, func(ctx context.Context, _ pgx.Tx, q *store.Queries) error {
		rows, err := q.ListOrders(ctx, p)
		if err != nil {
			return fmt.Errorf("list marketplace orders: %w", err)
		}
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			next = last.OrderedAt.UTC().Format(time.RFC3339Nano) + "_" + last.ID.String()
		}
		ids := make([]uuid.UUID, 0, len(rows))
		out = make([]api.Order, 0, len(rows))
		idx := map[uuid.UUID]int{}
		for _, r := range rows {
			ids = append(ids, r.ID)
			idx[r.ID] = len(out)
			out = append(out, api.Order{
				ID: r.ID, ShopID: r.ShopID, ShopName: r.ShopName, OutletID: r.OutletID, ExternalRef: r.ExternalRef, Status: r.Status,
				CustomerName: textPtr(r.CustomerName), Note: textPtr(r.Note), Total: r.Total, FeeBP: int(r.FeeBp),
				FeeEstimate: r.FeeEstimate, UnmappedLines: int(r.UnmappedLines), OrderedAt: r.OrderedAt, CancelledAt: r.CancelledAt,
				Lines: []api.OrderLine{},
			})
		}
		lines, err := q.OrderLinesOf(ctx, store.OrderLinesOfParams{BusinessID: businessID, OrderIds: ids})
		if err != nil {
			return fmt.Errorf("marketplace order lines: %w", err)
		}
		for _, l := range lines {
			o := &out[idx[l.OrderID]]
			var vid *uuid.UUID
			if l.VariantID.Valid {
				vid = &l.VariantID.UUID
			}
			o.Lines = append(o.Lines, api.OrderLine{
				ID: l.ID, ListingRef: l.ListingRef, Name: l.Name, SKU: textPtr(l.Sku), VariantID: vid, Qty: int(l.Qty),
				UnitPrice: l.UnitPrice, StockApplied: l.StockApplied,
			})
		}
		return nil
	})
	return out, next, err
}

func parseCursor(c string) (time.Time, uuid.UUID, error) {
	a, b, ok := strings.Cut(c, "_")
	if !ok {
		return time.Time{}, uuid.Nil, errors.New("cursor")
	}
	t, err := time.Parse(time.RFC3339Nano, a)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	id, err := uuid.Parse(b)
	return t, id, err
}

// boundedTime keeps a provider's own timestamp from rewriting history: it is used for the order date and the stock
// movement date, so a missing one, one more than five minutes ahead or one older than MaxPastAge becomes "now".
func (s *Service) boundedTime(at time.Time) time.Time {
	now := s.now().UTC()
	if at.IsZero() || at.After(now.Add(5*time.Minute)) || at.Before(now.Add(-MaxPastAge)) {
		return now
	}
	return at.UTC()
}
