package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/platform/api"
	"pos/api/internal/core/platform/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// SettingsAuditAction is the audit_log action of an admin settings change (CORE-35).
const SettingsAuditAction = "settings.updated"

// RecordSettingsChange is the one way to tell tablets that business_settings changed: it writes the
// change_log row (entity "settings", id = the business id, outlet empty, upsert) that makes
// GET /v1/sync/pull carry the entity, read by SettingsReader. Every writer of business_settings
// (Settings.Update, the preset of issue #19) calls it inside the same transaction as the write,
// so a tablet never misses a change and never sees one that was rolled back.
func RecordSettingsChange(ctx context.Context, tx pgx.Tx, businessID uuid.UUID) error {
	if err := store.New(tx).InsertChangeLog(ctx, store.InsertChangeLogParams{
		BusinessID: businessID, Entity: SettingsEntity, EntityID: businessID, Op: "upsert",
	}); err != nil {
		return fmt.Errorf("change log: %w", err)
	}
	return nil
}

// Settings is the implementation of api.Settings.
type Settings struct {
	run *tenant.Runner
}

var _ api.Settings = (*Settings)(nil)

// NewSettings returns the settings service.
func NewSettings(run *tenant.Runner) *Settings { return &Settings{run: run} }

var (
	roundingModes = []string{"none", "down", "up", "nearest"}
	roundingUnits = []int32{1, 100, 500, 1000}
	orderTypes    = []string{"dine_in", "takeaway", "delivery"}
)

// Get implements api.Settings.
func (s *Settings) Get(ctx context.Context, businessID uuid.UUID) (api.BusinessSettings, error) {
	var out api.BusinessSettings
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).GetBusinessSettings(ctx, businessID)
		if err != nil {
			return fmt.Errorf("read settings: %w", err)
		}
		out = fromRow(store.GetBusinessSettingsForUpdateRow(row))
		return nil
	})
	return out, err
}

// Update implements api.Settings.
func (s *Settings) Update(ctx context.Context, businessID uuid.UUID, patch api.SettingsPatch, by api.Actor) (api.BusinessSettings, error) {
	var out api.BusinessSettings
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetBusinessSettingsForUpdate(ctx, businessID)
		if err != nil {
			return fmt.Errorf("read settings: %w", err)
		}
		cur := fromRow(row)
		next := cur
		apply(&next, patch)
		if err := validate(next); err != nil {
			return err
		}
		out = next
		changed := diff(cur, next)
		if len(changed) == 0 {
			return nil // nothing to tell the tablets, nothing to audit
		}
		if err := q.UpdateBusinessSettings(ctx, store.UpdateBusinessSettingsParams{
			BusinessID: businessID, TaxRateBp: next.TaxRateBP, TaxName: next.TaxName,
			ExtraTaxes: mustJSON(next.ExtraTaxes), Fees: mustJSON(next.Fees), TaxInclusive: next.TaxInclusive,
			TaxIncludesService: next.TaxIncludesService, ServiceChargeBp: next.ServiceChargeBP,
			ServiceOrderTypes: next.ServiceOrderTypes, RoundingMode: next.RoundingMode, RoundingUnit: next.RoundingUnit,
			OrderTypesEnabled: next.OrderTypesEnabled, RequireShift: next.RequireShift, BlindClose: next.BlindClose,
			CashVarianceNoteThreshold: next.CashVarianceNoteThreshold, AutoLockMinutes: next.AutoLockMinutes,
			ReceiptShowLogo: next.ReceiptShowLogo, ReceiptShowAddress: next.ReceiptShowAddress,
			ReceiptShowCashier: next.ReceiptShowCashier, ReceiptShowQr: next.ReceiptShowQR,
			ReceiptFooter: next.ReceiptFooter, ReceiptAutoPrint: next.ReceiptAutoPrint,
			ReceiptShowTotalQty: next.ReceiptShowTotalQty, ReceiptHideTaxPercent: next.ReceiptHideTaxPercent,
			ReceiptShowCustomerAddress: next.ReceiptShowCustomerAddress, ReceiptShowDebtSignature: next.ReceiptShowDebtSignature,
			ReceiptShowPoints: next.ReceiptShowPoints, ReceiptShowSequence: next.ReceiptShowSequence,
			ReceiptNumberPrefix: next.ReceiptNumberPrefix,
		}); err != nil {
			return fmt.Errorf("update settings: %w", err)
		}
		if err := RecordSettingsChange(ctx, tx, businessID); err != nil {
			return err
		}
		data, _ := json.Marshal(map[string]any{"changes": changed})
		if _, err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, DeviceID: by.DeviceID,
			Action: SettingsAuditAction, TargetType: pgtype.Text{String: SettingsEntity, Valid: true},
			TargetID: uuid.NullUUID{UUID: businessID, Valid: true}, Data: data,
		}); err != nil {
			return fmt.Errorf("audit: %w", err)
		}
		return nil
	})
	if err != nil {
		return api.BusinessSettings{}, err
	}
	return out, nil
}

func fromRow(r store.GetBusinessSettingsForUpdateRow) api.BusinessSettings {
	return api.BusinessSettings{
		TaxRateBP: r.TaxRateBp, TaxName: r.TaxName, ExtraTaxes: decodeTaxes(r.ExtraTaxes), Fees: decodeFees(r.Fees), TaxInclusive: r.TaxInclusive, TaxIncludesService: r.TaxIncludesService,
		ServiceChargeBP: r.ServiceChargeBp, ServiceOrderTypes: r.ServiceOrderTypes, RoundingMode: r.RoundingMode,
		RoundingUnit: r.RoundingUnit, OrderTypesEnabled: r.OrderTypesEnabled, RequireShift: r.RequireShift,
		BlindClose: r.BlindClose, CashVarianceNoteThreshold: r.CashVarianceNoteThreshold, AutoLockMinutes: r.AutoLockMinutes,
		ReceiptShowLogo: r.ReceiptShowLogo, ReceiptShowAddress: r.ReceiptShowAddress, ReceiptShowCashier: r.ReceiptShowCashier,
		ReceiptShowQR: r.ReceiptShowQr, ReceiptFooter: r.ReceiptFooter, ReceiptAutoPrint: r.ReceiptAutoPrint,
		Preset: r.Preset, LogoFileID: nullUUIDPtr(r.LogoFileID),
		ReceiptShowTotalQty: r.ReceiptShowTotalQty, ReceiptHideTaxPercent: r.ReceiptHideTaxPercent,
		ReceiptShowCustomerAddress: r.ReceiptShowCustomerAddress, ReceiptShowDebtSignature: r.ReceiptShowDebtSignature,
		ReceiptShowPoints: r.ReceiptShowPoints, ReceiptShowSequence: r.ReceiptShowSequence,
		ReceiptNumberPrefix: r.ReceiptNumberPrefix,
	}
}

func nullUUIDPtr(n uuid.NullUUID) *uuid.UUID {
	if !n.Valid {
		return nil
	}
	id := n.UUID
	return &id
}

func set[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

func apply(s *api.BusinessSettings, p api.SettingsPatch) {
	set(&s.TaxRateBP, p.TaxRateBP)
	set(&s.TaxName, p.TaxName)
	if p.ExtraTaxes != nil {
		s.ExtraTaxes = withTaxIDs(*p.ExtraTaxes)
	}
	if p.Fees != nil {
		s.Fees = withFeeIDs(*p.Fees)
	}
	set(&s.TaxInclusive, p.TaxInclusive)
	set(&s.TaxIncludesService, p.TaxIncludesService)
	set(&s.ServiceChargeBP, p.ServiceChargeBP)
	if p.ServiceOrderTypes != nil {
		s.ServiceOrderTypes = slices.Clone(*p.ServiceOrderTypes)
	}
	set(&s.RoundingMode, p.RoundingMode)
	set(&s.RoundingUnit, p.RoundingUnit)
	set(&s.OrderTypesEnabled, p.OrderTypesEnabled)
	set(&s.RequireShift, p.RequireShift)
	set(&s.BlindClose, p.BlindClose)
	set(&s.CashVarianceNoteThreshold, p.CashVarianceNoteThreshold)
	set(&s.AutoLockMinutes, p.AutoLockMinutes)
	set(&s.ReceiptShowLogo, p.ReceiptShowLogo)
	set(&s.ReceiptShowAddress, p.ReceiptShowAddress)
	set(&s.ReceiptShowCashier, p.ReceiptShowCashier)
	set(&s.ReceiptShowQR, p.ReceiptShowQR)
	set(&s.ReceiptFooter, p.ReceiptFooter)
	set(&s.ReceiptAutoPrint, p.ReceiptAutoPrint)
	set(&s.ReceiptShowTotalQty, p.ReceiptShowTotalQty)
	set(&s.ReceiptHideTaxPercent, p.ReceiptHideTaxPercent)
	set(&s.ReceiptShowCustomerAddress, p.ReceiptShowCustomerAddress)
	set(&s.ReceiptShowDebtSignature, p.ReceiptShowDebtSignature)
	set(&s.ReceiptShowPoints, p.ReceiptShowPoints)
	set(&s.ReceiptShowSequence, p.ReceiptShowSequence)
	set(&s.ReceiptNumberPrefix, p.ReceiptNumberPrefix)
}

// validate mirrors the check constraints of business_settings, so a bad value is a 422 with the
// field named instead of a database error.
func validate(s api.BusinessSettings) error {
	var bad *apperr.Error
	fail := func(field, code, msg string) {
		if bad == nil {
			bad = apperr.ErrValidation.WithDetail("Pengaturan tidak valid.")
		}
		bad = bad.WithField(field, code, msg)
	}
	if s.TaxRateBP < 0 || s.TaxRateBP > 10000 {
		fail("tax_rate_bp", "out_of_range", "Pajak 0 sampai 10000 (basis point, 1100 = 11%).")
	}
	if s.ServiceChargeBP < 0 || s.ServiceChargeBP > 10000 {
		fail("service_charge_bp", "out_of_range", "Service charge 0 sampai 10000 (basis point).")
	}
	validateCharges(s, fail)
	for _, t := range s.ServiceOrderTypes {
		if !slices.Contains(orderTypes, t) {
			fail("service_order_types", "invalid", "Jenis pesanan harus dine_in, takeaway, atau delivery.")
			break
		}
	}
	if !slices.Contains(roundingModes, s.RoundingMode) {
		fail("rounding_mode", "invalid", "Pembulatan harus none, down, up, atau nearest.")
	}
	if !slices.Contains(roundingUnits, s.RoundingUnit) {
		fail("rounding_unit", "invalid", "Satuan pembulatan harus 1, 100, 500, atau 1000.")
	}
	if s.CashVarianceNoteThreshold < 0 {
		fail("cash_variance_note_threshold", "out_of_range", "Batas selisih kas tidak boleh negatif.")
	}
	if s.AutoLockMinutes < 1 || s.AutoLockMinutes > 240 {
		fail("auto_lock_minutes", "out_of_range", "Kunci otomatis 1 sampai 240 menit.")
	}
	if n := len([]rune(s.ReceiptFooter)); n > api.MaxReceiptFooterLen {
		fail("receipt_footer", "too_long", fmt.Sprintf("Catatan kaki struk paling banyak %d karakter.", api.MaxReceiptFooterLen))
	}
	if !receiptPrefixRE.MatchString(s.ReceiptNumberPrefix) {
		fail("receipt_number_prefix", "invalid", fmt.Sprintf("Awalan nomor struk paling banyak %d karakter: huruf, angka, atau tanda hubung.", api.MaxReceiptPrefixLen))
	}
	if bad != nil {
		return bad
	}
	return nil
}

var receiptPrefixRE = regexp.MustCompile(`^[A-Za-z0-9-]{0,10}$`)

// fieldChange is one field of an audit entry: what it was and what it is now. None of the settings
// is a secret, so the values are written (who moved the tax rate from 11% to 0 is the question).
type fieldChange struct {
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

// diff lists the fields that differ, in a fixed order; it is what the audit entry records.
func diff(a, b api.BusinessSettings) []fieldChange {
	var out []fieldChange
	add := func(name string, from, to any) {
		if !reflect.DeepEqual(from, to) {
			out = append(out, fieldChange{Field: name, From: from, To: to})
		}
	}
	add("tax_rate_bp", a.TaxRateBP, b.TaxRateBP)
	add("tax_name", a.TaxName, b.TaxName)
	add("extra_taxes", a.ExtraTaxes, b.ExtraTaxes)
	add("fees", a.Fees, b.Fees)
	add("tax_inclusive", a.TaxInclusive, b.TaxInclusive)
	add("tax_includes_service", a.TaxIncludesService, b.TaxIncludesService)
	add("service_charge_bp", a.ServiceChargeBP, b.ServiceChargeBP)
	add("service_order_types", a.ServiceOrderTypes, b.ServiceOrderTypes)
	add("rounding_mode", a.RoundingMode, b.RoundingMode)
	add("rounding_unit", a.RoundingUnit, b.RoundingUnit)
	add("order_types_enabled", a.OrderTypesEnabled, b.OrderTypesEnabled)
	add("require_shift", a.RequireShift, b.RequireShift)
	add("blind_close", a.BlindClose, b.BlindClose)
	add("cash_variance_note_threshold", a.CashVarianceNoteThreshold, b.CashVarianceNoteThreshold)
	add("auto_lock_minutes", a.AutoLockMinutes, b.AutoLockMinutes)
	add("receipt_show_logo", a.ReceiptShowLogo, b.ReceiptShowLogo)
	add("receipt_show_address", a.ReceiptShowAddress, b.ReceiptShowAddress)
	add("receipt_show_cashier", a.ReceiptShowCashier, b.ReceiptShowCashier)
	add("receipt_show_qr", a.ReceiptShowQR, b.ReceiptShowQR)
	add("receipt_footer", a.ReceiptFooter, b.ReceiptFooter)
	add("receipt_auto_print", a.ReceiptAutoPrint, b.ReceiptAutoPrint)
	add("receipt_show_total_qty", a.ReceiptShowTotalQty, b.ReceiptShowTotalQty)
	add("receipt_hide_tax_percent", a.ReceiptHideTaxPercent, b.ReceiptHideTaxPercent)
	add("receipt_show_customer_address", a.ReceiptShowCustomerAddress, b.ReceiptShowCustomerAddress)
	add("receipt_show_debt_signature", a.ReceiptShowDebtSignature, b.ReceiptShowDebtSignature)
	add("receipt_show_points", a.ReceiptShowPoints, b.ReceiptShowPoints)
	add("receipt_show_sequence", a.ReceiptShowSequence, b.ReceiptShowSequence)
	add("receipt_number_prefix", a.ReceiptNumberPrefix, b.ReceiptNumberPrefix)
	return out
}
