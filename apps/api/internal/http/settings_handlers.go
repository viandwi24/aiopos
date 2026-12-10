package http

import (
	"math"
	"net/http"

	"github.com/google/uuid"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// settingsHandlers serves the admin view of the business settings. Who may call is decided by the
// route policy table (settings.manage); validation and the change_log row are the service's.
type settingsHandlers struct {
	svc platform.Settings
}

// apiWithSettings puts the settings handlers over the rest of the API (see apiWithAuth).
type apiWithSettings struct {
	gen.ServerInterface
	*settingsHandlers
}

func (a apiWithSettings) GetSettings(w http.ResponseWriter, r *http.Request, _ gen.GetSettingsParams) {
	a.get(w, r)
}
func (a apiWithSettings) PatchSettings(w http.ResponseWriter, r *http.Request, _ gen.PatchSettingsParams) {
	a.update(w, r)
}

func (h *settingsHandlers) get(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	s, err := h.svc.Get(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenSettings(s))
}

func (h *settingsHandlers) update(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	var in gen.UpdateSettingsRequest
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	patch := platform.SettingsPatch{
		TaxRateBP: i32(in.TaxRateBp), TaxInclusive: in.TaxInclusive, TaxIncludesService: in.TaxIncludesService,
		ServiceChargeBP: i32(in.ServiceChargeBp), OrderTypesEnabled: in.OrderTypesEnabled,
		RequireShift: in.RequireShift, BlindClose: in.BlindClose, AutoLockMinutes: i32(in.AutoLockMinutes),
		ReceiptShowLogo: in.ReceiptShowLogo, ReceiptShowAddress: in.ReceiptShowAddress,
		ReceiptShowCashier: in.ReceiptShowCashier, ReceiptShowQR: in.ReceiptShowQr,
		ReceiptFooter: in.ReceiptFooter, ReceiptAutoPrint: in.ReceiptAutoPrint,
		ReceiptShowTotalQty: in.ReceiptShowTotalQty, ReceiptHideTaxPercent: in.ReceiptHideTaxPercent,
		ReceiptShowCustomerAddress: in.ReceiptShowCustomerAddress, ReceiptShowDebtSignature: in.ReceiptShowDebtSignature,
		ReceiptShowPoints: in.ReceiptShowPoints, ReceiptShowSequence: in.ReceiptShowSequence,
		ReceiptNumberPrefix: in.ReceiptNumberPrefix,
	}
	if in.CashVarianceNoteThreshold != nil {
		v := int64(*in.CashVarianceNoteThreshold)
		patch.CashVarianceNoteThreshold = &v
	}
	if in.RoundingMode != nil {
		v := string(*in.RoundingMode)
		patch.RoundingMode = &v
	}
	if in.RoundingUnit != nil {
		n := int(*in.RoundingUnit)
		patch.RoundingUnit = i32(&n)
	}
	patch.TaxName = in.TaxName
	if in.ExtraTaxes != nil {
		list := make([]platform.TaxRate, 0, len(*in.ExtraTaxes))
		for _, t := range *in.ExtraTaxes {
			x := platform.TaxRate{Name: t.Name, RateBP: int32(max(math.MinInt32, min(math.MaxInt32, t.RateBp))), Compound: t.Compound}
			if t.Id != nil {
				x.ID = *t.Id
			}
			list = append(list, x)
		}
		patch.ExtraTaxes = &list
	}
	if in.Fees != nil {
		list := make([]platform.ExtraFee, 0, len(*in.Fees))
		for _, f := range *in.Fees {
			x := platform.ExtraFee{Name: f.Name, Kind: string(f.Kind), Value: int64(f.Value), Taxable: f.Taxable, OrderTypes: []string{}}
			if f.AppliesTo != nil {
				x.AppliesTo = string(*f.AppliesTo)
			}
			if f.Id != nil {
				x.ID = *f.Id
			}
			for _, t := range f.OrderTypes {
				x.OrderTypes = append(x.OrderTypes, string(t))
			}
			list = append(list, x)
		}
		patch.Fees = &list
	}
	if in.ServiceOrderTypes != nil {
		types := make([]string, 0, len(*in.ServiceOrderTypes))
		for _, t := range *in.ServiceOrderTypes {
			types = append(types, string(t))
		}
		patch.ServiceOrderTypes = &types
	}
	by := platform.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: true},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: true},
	}
	s, err := h.svc.Update(r.Context(), p.BusinessID, patch, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, toGenSettings(s))
}

// i32 narrows a number from the body; one too big for int32 becomes the largest, which the service
// refuses as out of range like any other bad value (instead of wrapping into a valid one).
func i32(p *int) *int32 {
	if p == nil {
		return nil
	}
	v := int32(max(math.MinInt32, min(math.MaxInt32, *p)))
	return &v
}

func toGenSettings(s platform.BusinessSettings) gen.Settings {
	types := make([]gen.SettingsServiceOrderTypes, 0, len(s.ServiceOrderTypes))
	for _, t := range s.ServiceOrderTypes {
		types = append(types, gen.SettingsServiceOrderTypes(t))
	}
	taxes := make([]gen.TaxRate, 0, len(s.ExtraTaxes))
	for _, t := range s.ExtraTaxes {
		id := t.ID
		taxes = append(taxes, gen.TaxRate{Id: &id, Name: t.Name, RateBp: int(t.RateBP), Compound: t.Compound})
	}
	fees := make([]gen.ExtraFee, 0, len(s.Fees))
	for _, f := range s.Fees {
		id := f.ID
		x := gen.ExtraFee{Id: &id, Name: f.Name, Kind: gen.ExtraFeeKind(f.Kind), Value: int(f.Value), Taxable: f.Taxable, OrderTypes: []gen.ExtraFeeOrderTypes{}}
		for _, t := range f.OrderTypes {
			x.OrderTypes = append(x.OrderTypes, gen.ExtraFeeOrderTypes(t))
		}
		if f.AppliesTo != "" {
			at := gen.ExtraFeeAppliesTo(f.AppliesTo)
			x.AppliesTo = &at
		}
		fees = append(fees, x)
	}
	return gen.Settings{
		TaxName: s.TaxName, ExtraTaxes: taxes, Fees: fees,
		TaxRateBp: int(s.TaxRateBP), TaxInclusive: s.TaxInclusive, TaxIncludesService: s.TaxIncludesService,
		ServiceChargeBp: int(s.ServiceChargeBP), ServiceOrderTypes: types,
		RoundingMode: gen.SettingsRoundingMode(s.RoundingMode), RoundingUnit: gen.SettingsRoundingUnit(s.RoundingUnit),
		OrderTypesEnabled: s.OrderTypesEnabled, RequireShift: s.RequireShift, BlindClose: s.BlindClose,
		CashVarianceNoteThreshold: gen.Money(s.CashVarianceNoteThreshold), AutoLockMinutes: int(s.AutoLockMinutes),
		ReceiptShowLogo: s.ReceiptShowLogo, ReceiptShowAddress: s.ReceiptShowAddress,
		ReceiptShowCashier: s.ReceiptShowCashier, ReceiptShowQr: s.ReceiptShowQR,
		ReceiptFooter: s.ReceiptFooter, ReceiptAutoPrint: s.ReceiptAutoPrint, Preset: gen.Preset(s.Preset),
		LogoFileId:          s.LogoFileID,
		ReceiptShowTotalQty: s.ReceiptShowTotalQty, ReceiptHideTaxPercent: s.ReceiptHideTaxPercent,
		ReceiptShowCustomerAddress: s.ReceiptShowCustomerAddress, ReceiptShowDebtSignature: s.ReceiptShowDebtSignature,
		ReceiptShowPoints: s.ReceiptShowPoints, ReceiptShowSequence: s.ReceiptShowSequence,
		ReceiptNumberPrefix: s.ReceiptNumberPrefix,
	}
}
