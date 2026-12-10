package platform

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/platform/api"
	"pos/api/internal/core/platform/store"
	syncapi "pos/api/internal/core/sync/api"
)

// This file is how what a tablet needs to know about its business reaches it: core/sync asks a
// Reader for the current state of an entity (a pull) or for a page of them (the first download).
//
// Entity "settings" (id = the business id): pricing rules, receipt text and the outlet of the
// tablet. A tablet takes tax, service charge and rounding from here instead of defaults.
// Entity "business_module" (id = ChangeEntityID): a module that is on. A module that is off is
// gone for the tablet, which sync turns into an archive, so the tablet drops its components.
//
// Whoever writes business_settings, the outlet's name or address, or business_modules must also
// write change_log (entity "settings" with the business id, outlet empty, or ChangeEntity) in the
// same transaction. Enable and Disable already do for modules.

// SettingsEntity is the change_log entity of the business settings a device downloads.
const SettingsEntity = "settings"

// DeviceSettings is the "settings" entity as a tablet receives it. The field names of the pricing
// block are the ones the cashier copies onto every order (CORE-13 rule 6).
type DeviceSettings struct {
	ID        uuid.UUID `json:"id"`
	Timezone  string    `json:"timezone"`
	Currency  string    `json:"currency"`
	TaxRateBP int32     `json:"tax_rate_bp"`
	// TaxName names the default tax; ExtraTaxes and Fees are PAR-16 (empty lists: one tax, no extra fee). The
	// cashier copies them onto every order like the rest of the pricing block (CORE-13 rule 6).
	TaxName            string         `json:"tax_name"`
	ExtraTaxes         []api.TaxRate  `json:"extra_taxes"`
	Fees               []api.ExtraFee `json:"fees"`
	TaxInclusive       bool           `json:"tax_inclusive"`
	TaxIncludesService bool           `json:"tax_includes_service"`
	ServiceChargeBP    int32          `json:"service_charge_bp"`
	ServiceOrderTypes  []string       `json:"service_order_types"`
	RoundingMode       string         `json:"rounding_mode"`
	RoundingUnit       int32          `json:"rounding_unit"`
	OrderTypesEnabled  bool           `json:"order_types_enabled"`
	ShiftRequired      bool           `json:"shift_required"`
	BlindClose         bool           `json:"blind_close"`
	AutoLockMinutes    int32          `json:"auto_lock_minutes"`
	// Preset is the business preset (fnb, retail, service, other): which cashier screen choices
	// the tablet starts with (CORE-02).
	Preset  string        `json:"preset"`
	Receipt DeviceReceipt `json:"receipt"`
}

// DeviceReceipt is the receipt part of DeviceSettings: what to print and the header of the outlet.
type DeviceReceipt struct {
	BusinessName string  `json:"business_name"`
	OutletName   string  `json:"outlet_name"`
	OutletCode   string  `json:"outlet_code"`
	Address      *string `json:"address"`
	Phone        *string `json:"phone"`
	Footer       string  `json:"footer"`
	AutoPrint    bool    `json:"auto_print"`
	ShowLogo     bool    `json:"show_logo"`
	ShowAddress  bool    `json:"show_address"`
	ShowCashier  bool    `json:"show_cashier"`
	ShowQR       bool    `json:"show_qr"`
	// Advanced options (PAR-19): all false or empty until the owner opens the "Lanjutan" panel.
	ShowTotalQty        bool   `json:"show_total_qty"`
	HideTaxPercent      bool   `json:"hide_tax_percent"`
	ShowCustomerAddress bool   `json:"show_customer_address"`
	ShowDebtSignature   bool   `json:"show_debt_signature"`
	ShowPoints          bool   `json:"show_points"`
	ShowSequence        bool   `json:"show_sequence"`
	NumberPrefix        string `json:"number_prefix"`
	// LogoFileID is the logo of the business; the device fetches GET /v1/files/{id}/thumb once and keeps it
	// in the Cache API. Null when there is none.
	LogoFileID *uuid.UUID `json:"logo_file_id"`
}

// SettingsReader serves the "settings" entity to sync.
func SettingsReader() syncapi.Reader { return settingsReader{} }

type settingsReader struct{}

func (settingsReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	out := map[uuid.UUID]json.RawMessage{}
	for _, id := range ids {
		if id != d.BusinessID {
			continue // the only settings a device sees are its own business's
		}
		raw, ok, err := deviceSettings(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		if ok {
			out[id] = raw
		}
	}
	return out, nil
}

func (settingsReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	if limit < 1 || d.BusinessID.String() <= after.String() {
		return nil, nil
	}
	raw, ok, err := deviceSettings(ctx, tx, d)
	if err != nil || !ok {
		return nil, err
	}
	return []syncapi.Item{{ID: d.BusinessID, Data: raw}}, nil
}

func deviceSettings(ctx context.Context, tx pgx.Tx, d syncapi.Device) (json.RawMessage, bool, error) {
	r, err := store.New(tx).GetDeviceSettings(ctx, store.GetDeviceSettingsParams{BusinessID: d.BusinessID, OutletID: d.OutletID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil // no settings row, or an outlet that is not the business's: nothing to show
	}
	if err != nil {
		return nil, false, err
	}
	types := r.ServiceOrderTypes
	if types == nil {
		types = []string{}
	}
	raw, err := json.Marshal(DeviceSettings{
		ID: d.BusinessID, Timezone: r.Timezone, Currency: r.Currency,
		TaxRateBP: r.TaxRateBp, TaxName: r.TaxName, ExtraTaxes: decodeTaxes(r.ExtraTaxes), Fees: decodeFees(r.Fees),
		TaxInclusive: r.TaxInclusive, TaxIncludesService: r.TaxIncludesService,
		ServiceChargeBP: r.ServiceChargeBp, ServiceOrderTypes: types,
		RoundingMode: r.RoundingMode, RoundingUnit: r.RoundingUnit,
		OrderTypesEnabled: r.OrderTypesEnabled, ShiftRequired: r.RequireShift, BlindClose: r.BlindClose,
		AutoLockMinutes: r.AutoLockMinutes, Preset: r.Preset,
		Receipt: DeviceReceipt{
			BusinessName: r.BusinessName, OutletName: r.OutletName, OutletCode: r.OutletCode,
			Address: textPtr(r.OutletAddress), Phone: textPtr(r.OutletPhone), Footer: r.ReceiptFooter, AutoPrint: r.ReceiptAutoPrint,
			ShowLogo: r.ReceiptShowLogo, ShowAddress: r.ReceiptShowAddress, ShowCashier: r.ReceiptShowCashier, ShowQR: r.ReceiptShowQr, LogoFileID: nullUUIDPtr(r.LogoFileID),
			ShowTotalQty: r.ReceiptShowTotalQty, HideTaxPercent: r.ReceiptHideTaxPercent,
			ShowCustomerAddress: r.ReceiptShowCustomerAddress, ShowDebtSignature: r.ReceiptShowDebtSignature,
			ShowPoints: r.ReceiptShowPoints, ShowSequence: r.ReceiptShowSequence, NumberPrefix: r.ReceiptNumberPrefix,
		},
	})
	return raw, err == nil, err
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

// DeviceModule is the "business_module" entity as a tablet receives it.
//
// TrialEndsAt is set while the module runs on a trial: the module is off for the tablet from that
// moment on, whether or not a sync happens before it. A tablet that is offline across the end must
// not keep the module on, and the server has no change to announce at that moment.
type DeviceModule struct {
	ID          uuid.UUID  `json:"id"`
	Key         string     `json:"key"`
	TrialEndsAt *time.Time `json:"trial_ends_at"`
}

// ModuleReader serves the "business_module" entity to sync: the modules that are on (active, or a
// trial that has not ended) at now().
func ModuleReader(now func() time.Time) syncapi.Reader {
	return ModuleReaderFor(now, nil)
}

// ModuleReaderFor is ModuleReader for a server where billing may not enforce: expires says whether an end date
// switches a module off. Nil means it does. When it does not, the tablet gets no end date to enforce offline.
func ModuleReaderFor(now func() time.Time, expires func() bool) syncapi.Reader {
	if now == nil {
		now = time.Now
	}
	return moduleReader{now: now, expires: expires}
}

type moduleReader struct {
	now     func() time.Time
	expires func() bool
}

func (m moduleReader) on(ctx context.Context, tx pgx.Tx, d syncapi.Device) (map[uuid.UUID]json.RawMessage, []uuid.UUID, error) {
	expires := m.expires == nil || m.expires()
	at := m.now()
	if !expires {
		at = time.Time{}
	}
	rows, err := store.New(tx).DeviceModules(ctx, store.DeviceModulesParams{BusinessID: d.BusinessID, Now: at})
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[uuid.UUID]json.RawMessage, len(rows))
	order := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		id := ChangeEntityID(d.BusinessID, r.ModuleKey)
		// The end a tablet enforces offline: the trial end, or the end of the paid period (billing).
		ends := r.TrialEndsAt
		if r.Status != api.StatusTrial {
			ends = r.PaidUntil
		}
		if !expires {
			ends = nil
		}
		raw, err := json.Marshal(DeviceModule{ID: id, Key: r.ModuleKey, TrialEndsAt: ends})
		if err != nil {
			return nil, nil, err
		}
		byID[id] = raw
		order = append(order, id)
	}
	return byID, order, nil
}

func (m moduleReader) Read(ctx context.Context, tx pgx.Tx, d syncapi.Device, ids []uuid.UUID) (map[uuid.UUID]json.RawMessage, error) {
	on, _, err := m.on(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]json.RawMessage{}
	for _, id := range ids {
		if raw, ok := on[id]; ok {
			out[id] = raw
		}
	}
	return out, nil
}

func (m moduleReader) Snapshot(ctx context.Context, tx pgx.Tx, d syncapi.Device, after uuid.UUID, limit int) ([]syncapi.Item, error) {
	on, _, err := m.on(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	var items []syncapi.Item
	for id, raw := range on {
		if id.String() > after.String() {
			items = append(items, syncapi.Item{ID: id, Data: raw})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID.String() < items[j].ID.String() })
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}
