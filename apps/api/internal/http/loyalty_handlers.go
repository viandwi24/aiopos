package http

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	reports "pos/api/internal/core/reports/api"
	"pos/api/internal/http/gen"
	loyalty "pos/api/internal/modules/loyalty/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// loyaltyHandlers serves the admin side of the module loyalty.promo (MOD-05). Who may call is the
// route policy's (loyalty.manage); the module being on is the service's (409 module_not_active).
type loyaltyHandlers struct {
	svc loyalty.Service
	// render writes the loyalty reports as files (PAR-08); nil without the reports service.
	render reports.TableRenderer
}

// apiWithLoyalty puts the loyalty handlers over the rest of the API (see apiWithAuth).
type apiWithLoyalty struct {
	gen.ServerInterface
	*loyaltyHandlers
}

func (h *loyaltyHandlers) actor(w http.ResponseWriter, r *http.Request) (uuid.UUID, loyalty.Actor, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return uuid.Nil, loyalty.Actor{}, false
	}
	return p.BusinessID, loyalty.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: true},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: true},
	}, true
}

func (h *loyaltyHandlers) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

func settingsView(s loyalty.Settings) gen.LoyaltySettings {
	return gen.LoyaltySettings{
		EarnAmount: s.EarnAmount, EarnPoints: int(s.EarnPoints), RedeemValue: s.RedeemValue,
		RedeemMinPoints: int(s.RedeemMinPoints), RedeemMaxBp: int(s.RedeemMaxBP), IsDefault: s.IsDefault, UpdatedAt: s.UpdatedAt,
	}
}

func tierView(t loyalty.Tier) gen.LoyaltyTier {
	return gen.LoyaltyTier{Id: t.ID, Name: t.Name, MinPoints: t.MinPoints, EarnMultiplierBp: int(t.MultiplierBP)}
}

func (a apiWithLoyalty) GetLoyaltySettings(w http.ResponseWriter, r *http.Request, _ gen.GetLoyaltySettingsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	s, err := a.svc.GetSettings(r.Context(), biz)
	a.reply(w, r, http.StatusOK, settingsView(s), err)
}

func (a apiWithLoyalty) PutLoyaltySettings(w http.ResponseWriter, r *http.Request, _ gen.PutLoyaltySettingsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltySettingsInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	s, err := a.svc.SaveSettings(r.Context(), biz, loyalty.Settings{
		EarnAmount: in.EarnAmount, EarnPoints: int32(in.EarnPoints), RedeemValue: in.RedeemValue,
		RedeemMinPoints: int32(in.RedeemMinPoints), RedeemMaxBP: int32(in.RedeemMaxBp),
	}, by)
	a.reply(w, r, http.StatusOK, settingsView(s), err)
}

func (a apiWithLoyalty) GetLoyaltyTiers(w http.ResponseWriter, r *http.Request, _ gen.GetLoyaltyTiersParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	ts, err := a.svc.ListTiers(r.Context(), biz)
	items := make([]gen.LoyaltyTier, 0, len(ts))
	for _, t := range ts {
		items = append(items, tierView(t))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithLoyalty) PostLoyaltyTiers(w http.ResponseWriter, r *http.Request, _ gen.PostLoyaltyTiersParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltyTierCreate
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	t, err := a.svc.CreateTier(r.Context(), biz, in.Id, loyalty.TierInput{
		Name: in.Name, MinPoints: in.MinPoints, MultiplierBP: int32(in.EarnMultiplierBp),
	}, by)
	a.reply(w, r, http.StatusCreated, tierView(t), err)
}

func (a apiWithLoyalty) PatchLoyaltyTiersTierId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchLoyaltyTiersTierIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltyTierInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	t, err := a.svc.UpdateTier(r.Context(), biz, id, loyalty.TierInput{
		Name: in.Name, MinPoints: in.MinPoints, MultiplierBP: int32(in.EarnMultiplierBp), Archived: in.Archived != nil && *in.Archived,
	}, by)
	a.reply(w, r, http.StatusOK, tierView(t), err)
}

func dateIn(d *openapi_types.Date) *string {
	if d == nil {
		return nil
	}
	s := d.Format("2006-01-02")
	return &s
}

func int32In(v *int) *int32 {
	if v == nil {
		return nil
	}
	x := int32(*v)
	return &x
}

func uuidIn(v *openapi_types.UUID) *uuid.UUID {
	if v == nil {
		return nil
	}
	x := uuid.UUID(*v)
	return &x
}

func dateOut(s *string) *openapi_types.Date {
	if s == nil {
		return nil
	}
	d, err := parseDate(*s)
	if err != nil {
		return nil
	}
	return &d
}

func intOut(v *int32) *int {
	if v == nil {
		return nil
	}
	x := int(*v)
	return &x
}

func uuidOut(v *uuid.UUID) *openapi_types.UUID {
	if v == nil {
		return nil
	}
	x := openapi_types.UUID(*v)
	return &x
}

func promoView(p loyalty.Promo) gen.LoyaltyPromo {
	return gen.LoyaltyPromo{
		Id: p.ID, Name: p.Name, Active: p.Active, StartsOn: dateOut(p.StartsOn), EndsOn: dateOut(p.EndsOn),
		DaysMask: int(p.DaysMask), StartMinute: intOut(p.StartMinute), EndMinute: intOut(p.EndMinute),
		MinSubtotal: p.MinSubtotal, MembersOnly: p.MembersOnly, Scope: gen.LoyaltyPromoScope(p.Scope),
		CategoryId: uuidOut(p.CategoryID), ProductId: uuidOut(p.ProductID), RewardKind: gen.LoyaltyPromoRewardKind(p.RewardKind),
		RewardValue: p.RewardValue, CreatedAt: p.CreatedAt,
	}
}

func (a apiWithLoyalty) GetLoyaltyPromos(w http.ResponseWriter, r *http.Request, _ gen.GetLoyaltyPromosParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	ps, err := a.svc.ListPromos(r.Context(), biz)
	items := make([]gen.LoyaltyPromo, 0, len(ps))
	for _, p := range ps {
		items = append(items, promoView(p))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithLoyalty) PostLoyaltyPromos(w http.ResponseWriter, r *http.Request, _ gen.PostLoyaltyPromosParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltyPromoCreate
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	p, err := a.svc.CreatePromo(r.Context(), biz, in.Id, loyalty.PromoInput{
		Name: in.Name, Active: in.Active, StartsOn: dateIn(in.StartsOn), EndsOn: dateIn(in.EndsOn), DaysMask: int32(in.DaysMask),
		StartMinute: int32In(in.StartMinute), EndMinute: int32In(in.EndMinute), MinSubtotal: in.MinSubtotal, MembersOnly: in.MembersOnly,
		Scope: string(in.Scope), CategoryID: uuidIn(in.CategoryId), ProductID: uuidIn(in.ProductId),
		RewardKind: string(in.RewardKind), RewardValue: in.RewardValue,
	}, by)
	a.reply(w, r, http.StatusCreated, promoView(p), err)
}

func (a apiWithLoyalty) PatchLoyaltyPromosPromoId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchLoyaltyPromosPromoIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltyPromoInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	p, err := a.svc.UpdatePromo(r.Context(), biz, id, loyalty.PromoInput{
		Name: in.Name, Active: in.Active, StartsOn: dateIn(in.StartsOn), EndsOn: dateIn(in.EndsOn), DaysMask: int32(in.DaysMask),
		StartMinute: int32In(in.StartMinute), EndMinute: int32In(in.EndMinute), MinSubtotal: in.MinSubtotal, MembersOnly: in.MembersOnly,
		Scope: string(in.Scope), CategoryID: uuidIn(in.CategoryId), ProductID: uuidIn(in.ProductId),
		RewardKind: string(in.RewardKind), RewardValue: in.RewardValue, Archived: in.Archived != nil && *in.Archived,
	}, by)
	a.reply(w, r, http.StatusOK, promoView(p), err)
}

func memberView(m loyalty.Member) gen.LoyaltyMember {
	out := gen.LoyaltyMember{
		CustomerId: m.CustomerID, Name: m.Name, Phone: m.Phone, Points: m.Points, LifetimePoints: m.LifetimePoints, UpdatedAt: m.UpdatedAt, Active: m.Active,
	}
	if m.Tier != nil {
		t := tierView(*m.Tier)
		out.Tier = &t
	}
	return out
}

func (a apiWithLoyalty) GetLoyaltyMembers(w http.ResponseWriter, r *http.Request, p gen.GetLoyaltyMembersParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	q, limit := "", 0
	if p.Q != nil {
		q = *p.Q
	}
	if p.Limit != nil {
		limit = *p.Limit
	}
	ms, err := a.svc.ListMembers(r.Context(), biz, q, limit)
	items := make([]gen.LoyaltyMember, 0, len(ms))
	for _, m := range ms {
		items = append(items, memberView(m))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithLoyalty) GetLoyaltyMembersCustomerId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, p gen.GetLoyaltyMembersCustomerIdParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	var before *time.Time
	if p.Before != nil {
		before = p.Before
	}
	limit := 0
	if p.Limit != nil {
		limit = *p.Limit
	}
	d, err := a.svc.Member(r.Context(), biz, id, before, limit)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	entries := make([]gen.LoyaltyLedgerEntry, 0, len(d.Entries))
	for _, e := range d.Entries {
		entries = append(entries, gen.LoyaltyLedgerEntry{
			Id: e.ID, Kind: gen.LoyaltyLedgerEntryKind(e.Kind), Points: int(e.Points), OrderId: uuidOut(e.OrderID),
			RefundId: uuidOut(e.RefundID), Note: e.Note, CreatedAt: e.CreatedAt,
		})
	}
	a.reply(w, r, http.StatusOK, gen.LoyaltyMemberDetail{Member: memberView(d.Member), Entries: entries, NextBefore: d.NextBefore}, nil)
}

func (a apiWithLoyalty) PostLoyaltyMembersCustomerIdAdjust(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PostLoyaltyMembersCustomerIdAdjustParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltyAdjust
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	m, err := a.svc.Adjust(r.Context(), biz, id, in.Id, int32(in.Points), in.Note, by)
	a.reply(w, r, http.StatusOK, memberView(m), err)
}
