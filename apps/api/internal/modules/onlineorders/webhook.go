package onlineorders

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/modules/onlineorders/api"
	"pos/api/internal/modules/onlineorders/provider"
	"pos/api/internal/modules/onlineorders/store"
	"pos/api/internal/platform/tenant"
)

// inboundLine is one line of online_inbound_orders.lines as stored and as the device reads it.
type inboundLine struct {
	Name      string     `json:"name"`
	SKU       string     `json:"sku"`
	VariantID *uuid.UUID `json:"variant_id"`
	QtyMilli  int64      `json:"qty_milli"`
	UnitPrice int64      `json:"unit_price"`
}

// HandleWebhook implements api.Service: signature first, then the store reference, then one pending row.
// A bad signature leaves nothing (anyone can send one). A resend of the same event id is answered like the
// first time and changes nothing.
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

	var businessID, channelID, outletID uuid.UUID
	// A store reference is only a claim (any business can type any reference). The order goes to the claimant
	// whose connect code, which only we can issue, is in the signed body. No coder or no match: unknown store,
	// the same answer as for a reference nobody claimed, so nothing says whether another business uses it.
	coder, ok := p.(provider.ConnectCoder)
	if !ok {
		return api.ErrUnknownStore
	}
	type claim struct{ business, channel, outlet uuid.UUID }
	var claims []claim
	err = s.run.GlobalTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select business_id, channel_id, outlet_id from online_channel_lookup($1, $2)`, providerCode, in.StoreRef)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c claim
			if err := rows.Scan(&c.business, &c.channel, &c.outlet); err != nil {
				return err
			}
			claims = append(claims, c)
		}
		return rows.Err()
	})
	if err != nil {
		return fmt.Errorf("online store lookup: %w", err)
	}
	found := false
	for _, c := range claims {
		want := coder.ConnectCode(c.channel, in.StoreRef)
		if len(in.ConnectCode) == len(want) && subtle.ConstantTimeCompare([]byte(in.ConnectCode), []byte(want)) == 1 {
			businessID, channelID, outletID, found = c.business, c.channel, c.outlet, true
			break
		}
	}
	if !found {
		return api.ErrUnknownStore
	}

	ctx = tenant.WithBusiness(ctx, businessID)
	return s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return api.ErrUnknownStore // a module that is off looks like an unknown store to the provider
		}
		q := store.New(tx)
		skus := make([]string, 0, len(in.Lines))
		for _, l := range in.Lines {
			if l.SKU != "" {
				skus = append(skus, l.SKU)
			}
		}
		variants, err := q.VariantsBySKU(ctx, store.VariantsBySKUParams{BusinessID: businessID, Skus: skus})
		if err != nil {
			return err
		}
		bySKU := make(map[string]uuid.UUID, len(variants))
		for _, v := range variants {
			bySKU[v.Sku] = v.ID
		}
		lines := make([]inboundLine, 0, len(in.Lines))
		var total int64
		for _, l := range in.Lines {
			il := inboundLine{Name: l.Name, SKU: l.SKU, QtyMilli: l.QtyMilli, UnitPrice: l.UnitPrice}
			if id, ok := bySKU[l.SKU]; ok && l.SKU != "" {
				il.VariantID = &id
			}
			total += l.UnitPrice * (l.QtyMilli / 1000)
			lines = append(lines, il)
		}
		raw, err := json.Marshal(lines)
		if err != nil {
			return err
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		at := in.OccurredAt
		if at.IsZero() {
			at = s.now()
		}
		got, err := q.InsertInbound(ctx, store.InsertInboundParams{
			ID: id, BusinessID: businessID, OutletID: outletID, ChannelID: channelID, ProviderCode: providerCode,
			ProviderEventID: in.EventID, ExternalRef: optText(in.ExternalRef), CustomerName: optText(in.CustomerName),
			Note: optText(in.Note), Lines: raw, Total: total, ReceivedAt: at,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // the same event again
		}
		if err != nil {
			return fmt.Errorf("insert inbound: %w", err)
		}
		return q.InsertChangeLog(ctx, store.InsertChangeLogParams{
			BusinessID: businessID, OutletID: nullUUID(outletID), Entity: api.EntityInbound, EntityID: got, Op: "upsert",
		})
	})
}

func optText(s string) pgtype.Text {
	if s == "" {
		return pgtype.Text{}
	}
	return text(s)
}

// Simulate implements api.Service: the dev simulator signs a notification for the channel's store and feeds it
// through HandleWebhook, so the path is the real one.
func (s *Service) Simulate(ctx context.Context, businessID, channelID uuid.UUID, in provider.Simulated) (string, error) {
	if s.mock == nil {
		return "", api.ErrProviderOff
	}
	ctx = tenant.WithBusiness(ctx, businessID)
	var storeRef string
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.active(ctx, tx); err != nil {
			return err
		}
		c, err := getChannel(ctx, store.New(tx), businessID, channelID)
		if err != nil {
			return err
		}
		if !c.providerStoreRef.Valid || c.providerCode.String != provider.MockCode {
			return api.ErrInvalid.WithDetail("Sambungkan kanal ini ke penyedia tiruan dulu (referensi toko dan outlet penerima).")
		}
		storeRef = c.providerStoreRef.String
		return nil
	})
	if err != nil {
		return "", err
	}
	n := provider.MockNotification{
		EventID: uuid.Must(uuid.NewV7()).String(), StoreRef: storeRef, ConnectCode: s.mock.ConnectCode(channelID, storeRef), ExternalRef: in.ExternalRef,
		CustomerName: in.CustomerName, Note: in.Note, Lines: in.Lines, OccurredAt: s.now().UTC().Truncate(time.Second),
	}
	body, err := json.Marshal(n)
	if err != nil {
		return "", err
	}
	h := http.Header{}
	h.Set(provider.MockSignatureHeader, s.mock.Sign(body, s.now()))
	return n.EventID, s.HandleWebhook(ctx, provider.MockCode, h, body)
}
