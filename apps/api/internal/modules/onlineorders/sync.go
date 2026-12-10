package onlineorders

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	syncapi "pos/api/internal/core/sync/api"
	"pos/api/internal/modules/onlineorders/store"
)

// DeviceChannel is the "online_channel" entity: what the till needs of a channel. No commission: that is the
// owner's own estimate and never leaves the admin.
type DeviceChannel struct {
	ID                uuid.UUID        `json:"id"`
	Name              string           `json:"name"`
	PaymentMethodCode *string          `json:"payment_method_code"`
	Sort              int              `json:"sort"`
	Prices            map[string]int64 `json:"prices"`
}

// DeviceInbound is the "online_inbound" entity: an order a provider sent that no one decided on yet.
type DeviceInbound struct {
	ID           uuid.UUID     `json:"id"`
	ChannelID    uuid.UUID     `json:"channel_id"`
	ExternalRef  *string       `json:"external_ref"`
	CustomerName *string       `json:"customer_name"`
	Note         *string       `json:"note"`
	Lines        []inboundLine `json:"lines"`
	Total        int64         `json:"total"`
	ReceivedAt   string        `json:"received_at"`
}

func encodeChannel(id uuid.UUID, name string, method pgtype.Text, sort int32, prices []byte) (json.RawMessage, error) {
	p := map[string]int64{}
	if err := json.Unmarshal(prices, &p); err != nil {
		return nil, err
	}
	return json.Marshal(DeviceChannel{ID: id, Name: name, PaymentMethodCode: textPtr(method), Sort: int(sort), Prices: p})
}

// ChannelReader serves "online_channel": every channel that is not archived, for every device of the business.
func ChannelReader() syncapi.Reader { return channelReader{} }

type channelReader struct{}

func (channelReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).ReadChannels(ctx, store.ReadChannelsParams{BusinessID: d.BusinessID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		if r.ArchivedAt != nil {
			continue // gone for the device
		}
		raw, err := encodeChannel(r.ID, r.Name, r.PaymentMethodCode, r.Sort, r.Prices)
		if err != nil {
			return nil, err
		}
		out[r.ID] = raw
	}
	return out, nil
}

func (channelReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).SnapshotChannels(ctx, store.SnapshotChannelsParams{BusinessID: d.BusinessID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := encodeChannel(r.ID, r.Name, r.PaymentMethodCode, r.Sort, r.Prices)
		if err != nil {
			return nil, err
		}
		out = append(out, syncapi.Item{ID: r.ID, Data: raw})
	}
	return out, nil
}

// InboundReader serves "online_inbound": the pending orders of the device's outlet. A decided one is gone.
func InboundReader() syncapi.Reader { return inboundReader{} }

type inboundReader struct{}

func encodeInbound(id, channel uuid.UUID, ref, name, note pgtype.Text, lines []byte, total int64, received string) (json.RawMessage, error) {
	var ls []inboundLine
	if err := json.Unmarshal(lines, &ls); err != nil {
		return nil, err
	}
	return json.Marshal(DeviceInbound{
		ID: id, ChannelID: channel, ExternalRef: textPtr(ref), CustomerName: textPtr(name), Note: textPtr(note),
		Lines: ls, Total: total, ReceivedAt: received,
	})
}

func (inboundReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	rows, err := store.New(tx).ReadInbound(ctx, store.ReadInboundParams{BusinessID: d.BusinessID, OutletID: d.OutletID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	for _, r := range rows {
		if r.Status != "pending" {
			continue
		}
		raw, err := encodeInbound(r.ID, r.ChannelID, r.ExternalRef, r.CustomerName, r.Note, r.Lines, r.Total, r.ReceivedAt.UTC().Format("2006-01-02T15:04:05Z"))
		if err != nil {
			return nil, err
		}
		out[r.ID] = raw
	}
	return out, nil
}

func (inboundReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	rows, err := store.New(tx).SnapshotInbound(ctx, store.SnapshotInboundParams{BusinessID: d.BusinessID, OutletID: d.OutletID, After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]syncapi.Item, 0, len(rows))
	for _, r := range rows {
		raw, err := encodeInbound(r.ID, r.ChannelID, r.ExternalRef, r.CustomerName, r.Note, r.Lines, r.Total, r.ReceivedAt.UTC().Format("2006-01-02T15:04:05Z"))
		if err != nil {
			return nil, err
		}
		out = append(out, syncapi.Item{ID: r.ID, Data: raw})
	}
	return out, nil
}
