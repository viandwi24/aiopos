package sales

// The sync entity open_order (CORE-14 rule 2): the open bills of the device's outlet, as the server
// has them now. A bill that is paid, split or voided is no longer returned, so its change arrives
// as archive and the tablet drops it from its list.

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/sales/store"
	syncapi "pos/api/internal/core/sync/api"
)

// OpenOrderReader serves the entity api.EntityOpenOrder to devices.
func OpenOrderReader() syncapi.Reader { return openOrderReader{} }

type openOrderReader struct{}

// OpenOrderData is the data of one open_order change (docs/architecture/openapi.yaml, OpenOrder).
type openOrderData struct {
	ID                 uuid.UUID  `json:"id"`
	Number             string     `json:"number"`
	Label              *string    `json:"label"`
	Status             string     `json:"status"`
	OrderType          *string    `json:"order_type"`
	Channel            string     `json:"channel"`
	DeviceID           uuid.UUID  `json:"device_id"`
	ParentOrderID      *uuid.UUID `json:"parent_order_id"`
	CarriedFrom        *uuid.UUID `json:"carried_from"`
	TaxRateBP          int32      `json:"tax_rate_bp"`
	TaxInclusive       bool       `json:"tax_inclusive"`
	TaxIncludesService bool       `json:"tax_includes_service"`
	ServiceChargeBP    int32      `json:"service_charge_bp"`
	ServiceOrderTypes  []string   `json:"service_order_types"`
	// Taxes and Fees: the copy the bill was priced with (PAR-16); absent for one tax and no fee.
	Taxes              []taxSnap         `json:"taxes,omitempty"`
	Fees               []feeSnap         `json:"fees,omitempty"`
	RoundingMode       string            `json:"rounding_mode"`
	RoundingUnit       int32             `json:"rounding_unit"`
	RoundingAdjust     int64             `json:"rounding_adjust"`
	Subtotal           int64             `json:"subtotal"`
	ServiceChargeTotal int64             `json:"service_charge_total"`
	TaxTotal           int64             `json:"tax_total"`
	FeeTotal           int64             `json:"fee_total"`
	Rounding           int64             `json:"rounding"`
	Total              int64             `json:"total"`
	PaidTotal          int64             `json:"paid_total"`
	Version            int32             `json:"version"`
	CreatedBy          uuid.UUID         `json:"created_by"`
	CreatedAt          time.Time         `json:"created_at"`
	Claim              *openClaimData    `json:"claim"`
	Lines              []openLineData    `json:"lines"`
	Payments           []openPaymentData `json:"payments"`
}

type openClaimData struct {
	DeviceID   uuid.UUID `json:"device_id"`
	DeviceCode string    `json:"device_code"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type openLineData struct {
	ID             uuid.UUID       `json:"id"`
	VariantID      uuid.UUID       `json:"variant_id"`
	ProductName    string          `json:"product_name"`
	VariantName    string          `json:"variant_name"`
	CategoryID     *uuid.UUID      `json:"category_id"`
	Qty            json.RawMessage `json:"qty"` // decimal as stored, e.g. 1.000
	UnitPrice      int64           `json:"unit_price"`
	Modifiers      json.RawMessage `json:"modifiers"`
	ModifiersTotal int64           `json:"modifiers_total"`
	Gross          int64           `json:"gross"`
	Net            int64           `json:"net"`
	TaxExempt      bool            `json:"tax_exempt"`
	FeeFlag        bool            `json:"fee_flag"`
	Note           string          `json:"note"`
	CreatedBy      uuid.UUID       `json:"created_by"`
	CreatedAt      time.Time       `json:"created_at"`
}

type openPaymentData struct {
	ID         uuid.UUID  `json:"id"`
	MethodCode string     `json:"method_code"`
	Amount     int64      `json:"amount"`
	ShiftID    *uuid.UUID `json:"shift_id"`
	CreatedAt  time.Time  `json:"created_at"`
}

func ptrUUID(n uuid.NullUUID) *uuid.UUID {
	if !n.Valid {
		return nil
	}
	return &n.UUID
}

func (openOrderReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	q := store.New(tx)
	rows, err := q.ReadOpenOrders(ctx, store.ReadOpenOrdersParams{BusinessID: d.BusinessID, OutletID: d.OutletID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]json.RawMessage, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	orderIDs := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		orderIDs[i] = r.ID
	}
	lines, err := q.ListLinesOfOrders(ctx, store.ListLinesOfOrdersParams{BusinessID: d.BusinessID, OrderIds: orderIDs})
	if err != nil {
		return nil, err
	}
	pays, err := q.ListPaymentsOfOrders(ctx, store.ListPaymentsOfOrdersParams{BusinessID: d.BusinessID, OrderIds: orderIDs})
	if err != nil {
		return nil, err
	}
	var settingsTypes []string
	settingsRead := false
	for _, r := range rows {
		data := openOrderData{
			ID: r.ID, Number: r.Number, Status: "open", Channel: r.Channel, DeviceID: r.DeviceID,
			ParentOrderID: ptrUUID(r.ParentOrderID), TaxRateBP: r.TaxRateBp, TaxInclusive: r.TaxInclusive,
			TaxIncludesService: r.TaxIncludesService, ServiceChargeBP: r.ServiceChargeBp, RoundingMode: r.RoundingMode,
			RoundingUnit: r.RoundingUnit, RoundingAdjust: r.RoundingAdjust, Subtotal: r.Subtotal,
			ServiceChargeTotal: r.ServiceChargeTotal, TaxTotal: r.TaxTotal, FeeTotal: r.FeeTotal, Rounding: r.Rounding, Total: r.Total,
			PaidTotal: r.PaidTotal, Version: r.Version, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt.UTC(),
			Lines: []openLineData{}, Payments: []openPaymentData{},
		}
		if r.Label.Valid {
			data.Label = &r.Label.String
		}
		if r.OrderType.Valid {
			data.OrderType = &r.OrderType.String
		}
		ext := readOpenExt(r.Ext)
		data.CarriedFrom = ext.CarriedFrom
		data.Taxes, data.Fees = ext.Taxes, ext.Fees
		if ext.ServiceOrderTypes != nil {
			data.ServiceOrderTypes = *ext.ServiceOrderTypes
		} else {
			if !settingsRead {
				if settingsTypes, err = serviceTypesOf(ctx, q, d, nil); err != nil {
					return nil, err
				}
				settingsRead = true
			}
			data.ServiceOrderTypes = settingsTypes
		}
		if data.ServiceOrderTypes == nil {
			data.ServiceOrderTypes = []string{}
		}
		if r.ClaimDeviceID.Valid && r.ClaimExpiresAt != nil {
			data.Claim = &openClaimData{DeviceID: r.ClaimDeviceID.UUID, DeviceCode: r.ClaimDeviceCode.String, ExpiresAt: r.ClaimExpiresAt.UTC()}
		}
		for _, l := range lines {
			if l.OrderID != r.ID || l.Status != "active" {
				continue
			}
			mods := json.RawMessage(l.Modifiers)
			if len(mods) == 0 {
				mods = json.RawMessage("[]")
			}
			data.Lines = append(data.Lines, openLineData{
				ID: l.ID, VariantID: l.VariantID, ProductName: l.ProductName, VariantName: l.VariantName,
				CategoryID: ptrUUID(l.CategoryID), Qty: json.RawMessage(l.Qty), UnitPrice: l.UnitPrice, Modifiers: mods,
				ModifiersTotal: l.ModifiersTotal, Gross: l.Gross, Net: l.Net, TaxExempt: l.TaxExempt, FeeFlag: l.FeeFlag, Note: l.Note.String,
				CreatedBy: l.CreatedBy, CreatedAt: l.CreatedAt.UTC(),
			})
		}
		for _, p := range pays {
			if !p.OrderID.Valid || p.OrderID.UUID != r.ID {
				continue
			}
			data.Payments = append(data.Payments, openPaymentData{ID: p.ID, MethodCode: p.MethodCode, Amount: p.Amount, ShiftID: ptrUUID(p.ShiftID), CreatedAt: p.CreatedAt.UTC()})
		}
		b, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		out[r.ID] = b
	}
	return out, nil
}

func (r openOrderReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	ids, err := store.New(tx).SnapshotOpenOrderIDs(ctx, store.SnapshotOpenOrderIDsParams{BusinessID: d.BusinessID, OutletID: d.OutletID, After: after, Lim: int32(limit)})
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []syncapi.Item{}, nil
	}
	data, err := r.Read(ctx, tx, d, ids)
	if err != nil {
		return nil, err
	}
	items := make([]syncapi.Item, 0, len(ids))
	for _, id := range ids {
		if b, ok := data[id]; ok {
			items = append(items, syncapi.Item{ID: id, Data: b})
		}
	}
	return items, nil
}
