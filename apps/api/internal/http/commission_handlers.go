package http

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	commission "pos/api/internal/modules/commission/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// commissionHandlers serves /v1/commission/* of the module staff.commission (PAR-09). Who may call is the
// route policy's (commission.manage); the module being on and every rule are the service's.
type commissionHandlers struct {
	svc commission.Service
}

// apiWithCommission puts the commission handlers over the rest of the API (see apiWithAuth).
type apiWithCommission struct {
	gen.ServerInterface
	*commissionHandlers
}

func commissionCaller(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return p, false
	}
	return p, true
}

func (h *commissionHandlers) reply(w http.ResponseWriter, r *http.Request, status int, body any, err error) {
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, status, body)
}

func commissionGroupView(g commission.Group) gen.CommissionGroup {
	return gen.CommissionGroup{
		Id: g.ID, Name: g.Name, RateBp: int(g.RateBP), Archived: g.Archived, MemberCount: g.MemberCount, RuleCount: g.RuleCount,
		CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
	}
}

func commissionRuleView(r commission.Rule) gen.CommissionRule {
	return gen.CommissionRule{
		Id: r.ID, GroupId: r.GroupID, Scope: gen.CommissionRuleScope(r.Scope), RateBp: int(r.RateBP),
		TargetId: (*openapi_types.UUID)(r.TargetID), TargetName: r.TargetName,
	}
}

func commissionDetailView(d commission.GroupDetail) gen.CommissionGroupDetail {
	out := gen.CommissionGroupDetail{Group: commissionGroupView(d.Group), Rules: make([]gen.CommissionRule, 0, len(d.Rules))}
	for _, r := range d.Rules {
		out.Rules = append(out.Rules, commissionRuleView(r))
	}
	tiers := commissionTierViews(d.Tiers)
	out.Tiers = &tiers
	return out
}

func commissionTierViews(in []commission.Tier) []gen.CommissionTier {
	out := make([]gen.CommissionTier, 0, len(in))
	for _, t := range in {
		out = append(out, gen.CommissionTier{MinBase: t.MinBase, BonusRateBp: int(t.BonusRateBP)})
	}
	return out
}

func commissionDay(s string) *openapi_types.Date {
	if s == "" {
		return nil
	}
	d, err := parseDate(s)
	if err != nil {
		return nil
	}
	return &d
}

func commissionMemberView(m commission.Member) gen.CommissionMember {
	from, _ := parseDate(m.ValidFrom)
	return gen.CommissionMember{
		Id: m.ID, MembershipId: m.MembershipID, StaffName: m.StaffName, StaffRole: gen.CommissionMemberStaffRole(m.StaffRole),
		StaffActive: m.StaffActive, GroupId: m.GroupID, GroupName: m.GroupName, ValidFrom: from, ValidTo: commissionDay(m.ValidTo),
	}
}

func commissionMemberInput(in gen.CommissionMemberInput) commission.MemberInput {
	out := commission.MemberInput{
		ID: derefUUID(in.Id), MembershipID: in.MembershipId, GroupID: in.GroupId, ValidFrom: dayOf(in.ValidFrom),
	}
	if in.ValidTo != nil {
		out.ValidTo = dayOf(*in.ValidTo)
	}
	return out
}

func (a apiWithCommission) GetCommissionGroups(w http.ResponseWriter, r *http.Request, q gen.GetCommissionGroupsParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	list, err := a.svc.ListGroups(r.Context(), p.BusinessID, deref(q.IncludeArchived))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.CommissionGroupList{Items: make([]gen.CommissionGroup, 0, len(list))}
	for _, g := range list {
		out.Items = append(out.Items, commissionGroupView(g))
	}
	a.reply(w, r, http.StatusOK, out, nil)
}

func (a apiWithCommission) PostCommissionGroups(w http.ResponseWriter, r *http.Request, _ gen.PostCommissionGroupsParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	var in gen.CommissionGroupInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	d, err := a.svc.CreateGroup(r.Context(), p.BusinessID, commission.ActorOf(p), commission.GroupInput{ID: derefUUID(in.Id), Name: in.Name, RateBP: int32(in.RateBp)})
	a.reply(w, r, http.StatusCreated, commissionDetailView(d), err)
}

func (a apiWithCommission) GetCommissionGroupsGroupId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.GetCommissionGroupsGroupIdParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	d, err := a.svc.GetGroup(r.Context(), p.BusinessID, id)
	a.reply(w, r, http.StatusOK, commissionDetailView(d), err)
}

func (a apiWithCommission) PutCommissionGroupsGroupId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutCommissionGroupsGroupIdParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	var in gen.CommissionGroupUpdate
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	d, err := a.svc.UpdateGroup(r.Context(), p.BusinessID, commission.ActorOf(p), id, commission.GroupUpdate{Name: in.Name, RateBP: int32(in.RateBp), Archived: in.Archived})
	a.reply(w, r, http.StatusOK, commissionDetailView(d), err)
}

func (a apiWithCommission) PutCommissionGroupsGroupIdRules(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutCommissionGroupsGroupIdRulesParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	var in gen.CommissionRuleInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	rule, err := a.svc.PutRule(r.Context(), p.BusinessID, commission.ActorOf(p), id, commission.RuleInput{
		Scope: string(in.Scope), TargetID: (*uuid.UUID)(in.TargetId), RateBP: int32(in.RateBp),
	})
	a.reply(w, r, http.StatusOK, commissionRuleView(rule), err)
}

func (a apiWithCommission) DeleteCommissionGroupsGroupIdRulesRuleId(w http.ResponseWriter, r *http.Request, id, ruleID openapi_types.UUID, _ gen.DeleteCommissionGroupsGroupIdRulesRuleIdParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	if err := a.svc.DeleteRule(r.Context(), p.BusinessID, commission.ActorOf(p), id, ruleID); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a apiWithCommission) GetCommissionMembers(w http.ResponseWriter, r *http.Request, q gen.GetCommissionMembersParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	list, err := a.svc.ListMembers(r.Context(), p.BusinessID, (*uuid.UUID)(q.GroupId))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.CommissionMemberList{Items: make([]gen.CommissionMember, 0, len(list))}
	for _, m := range list {
		out.Items = append(out.Items, commissionMemberView(m))
	}
	a.reply(w, r, http.StatusOK, out, nil)
}

func (a apiWithCommission) PostCommissionMembers(w http.ResponseWriter, r *http.Request, _ gen.PostCommissionMembersParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	var in gen.CommissionMemberInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	m, err := a.svc.CreateMember(r.Context(), p.BusinessID, commission.ActorOf(p), commissionMemberInput(in))
	a.reply(w, r, http.StatusCreated, commissionMemberView(m), err)
}

func (a apiWithCommission) PutCommissionMembersMemberId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutCommissionMembersMemberIdParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	var in gen.CommissionMemberInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	m, err := a.svc.UpdateMember(r.Context(), p.BusinessID, commission.ActorOf(p), id, commissionMemberInput(in))
	a.reply(w, r, http.StatusOK, commissionMemberView(m), err)
}

func (a apiWithCommission) DeleteCommissionMembersMemberId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.DeleteCommissionMembersMemberIdParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	if err := a.svc.DeleteMember(r.Context(), p.BusinessID, commission.ActorOf(p), id); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// commissionQuery is the report query of a request: the asked outlet must be in the caller's scope.
func commissionQuery(w http.ResponseWriter, r *http.Request, p auth.Principal, from, to openapi_types.Date, member, outlet *openapi_types.UUID, detail *bool) (commission.ReportQuery, bool) {
	var one *uuid.UUID
	if outlet != nil {
		id := uuid.UUID(*outlet)
		one = &id
	}
	outlets, err := p.Scope.Filter(one)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return commission.ReportQuery{}, false
	}
	return commission.ReportQuery{
		From: dayOf(from), To: dayOf(to), MembershipID: (*uuid.UUID)(member), Outlets: outlets, Detail: deref(detail),
	}, true
}

func (a apiWithCommission) GetCommissionReport(w http.ResponseWriter, r *http.Request, q gen.GetCommissionReportParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	query, ok := commissionQuery(w, r, p, q.From, q.To, q.MembershipId, q.OutletId, q.Detail)
	if !ok {
		return
	}
	rep, err := a.svc.Report(r.Context(), p.BusinessID, query)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	from, _ := parseDate(rep.From)
	to, _ := parseDate(rep.To)
	t := rep.Totals
	out := gen.CommissionReport{
		From: from, To: to, Timezone: rep.Timezone, Rows: make([]gen.CommissionReportRow, 0, len(rep.Rows)),
		Totals: gen.CommissionTotals{
			OrderCount: t.OrderCount, SalesBase: t.SalesBase, RefundBase: t.RefundBase, Earned: t.Earned, TakenBack: t.TakenBack, Commission: t.Commission,
		},
	}
	for _, row := range rep.Rows {
		out.Rows = append(out.Rows, gen.CommissionReportRow{
			MembershipId: row.MembershipID, StaffName: row.StaffName, StaffRole: gen.CommissionReportRowStaffRole(row.StaffRole), OrderCount: row.OrderCount,
			SalesBase: row.SalesBase, RefundBase: row.RefundBase, Earned: row.Earned, TakenBack: row.TakenBack, Commission: row.Commission,
		})
	}
	if query.Detail {
		entries := make([]gen.CommissionEntry, 0, len(rep.Entries))
		for _, e := range rep.Entries {
			day, _ := parseDate(e.Date)
			entries = append(entries, gen.CommissionEntry{
				Id: e.ID, Date: day, OccurredAt: e.OccurredAt, MembershipId: e.MembershipID, StaffName: e.StaffName, OrderId: e.OrderID,
				OrderNumber: e.OrderNumber, Kind: gen.CommissionEntryKind(e.Kind), ProductName: e.ProductName, BaseAmount: e.BaseAmount,
				RateBp: int(e.RateBP), Amount: e.Amount,
			})
		}
		out.Entries = &entries
		out.EntriesTruncated = &rep.EntriesTruncated
	}
	a.reply(w, r, http.StatusOK, out, nil)
}

func (a apiWithCommission) GetCommissionReportExport(w http.ResponseWriter, r *http.Request, q gen.GetCommissionReportExportParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	query, ok := commissionQuery(w, r, p, q.From, q.To, q.MembershipId, q.OutletId, q.Detail)
	if !ok {
		return
	}
	f, err := a.svc.Export(r.Context(), p.BusinessID, query, string(deref(q.Format)))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	w.Header().Set("Content-Type", f.ContentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+f.FileName+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.Data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.Data)
}

func (a apiWithCommission) PutCommissionGroupsGroupIdTiers(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PutCommissionGroupsGroupIdTiersParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	var in gen.PutCommissionGroupsGroupIdTiersJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	tiers := make([]commission.Tier, 0, len(in.Tiers))
	for _, t := range in.Tiers {
		tiers = append(tiers, commission.Tier{MinBase: t.MinBase, BonusRateBP: int32(t.BonusRateBp)})
	}
	out, err := a.svc.PutTiers(r.Context(), p.BusinessID, commission.ActorOf(p), id, tiers)
	a.reply(w, r, http.StatusOK, map[string]any{"tiers": commissionTierViews(out)}, err)
}

func (a apiWithCommission) GetCommissionPayable(w http.ResponseWriter, r *http.Request, q gen.GetCommissionPayableParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	// The month adds up every outlet (a target is the staff member's, not one outlet's), so only a caller who sees
	// every outlet may read it.
	if !p.Scope.All() {
		httpx.WriteProblem(w, r, apperr.ErrForbidden.WithDetail("Komisi bulanan menghitung semua outlet; butuh cakupan semua outlet."))
		return
	}
	rep, err := a.svc.Payable(r.Context(), p.BusinessID, q.Month)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out := gen.CommissionPayable{Month: rep.Month, Timezone: rep.Timezone, Due: rep.Due, Paid: rep.Paid, Outstanding: rep.Outstand, Rows: make([]gen.CommissionPayableRow, 0, len(rep.Rows))}
	for _, r := range rep.Rows {
		row := gen.CommissionPayableRow{
			MembershipId: r.MembershipID, StaffName: r.StaffName, StaffRole: r.StaffRole, GroupId: (*openapi_types.UUID)(r.GroupID), GroupName: r.GroupName,
			NetBase: r.NetBase, Commission: r.Commission, TierMinBase: r.TierMinBase, BonusRateBp: int(r.BonusRateBP), Bonus: r.Bonus,
			Due: r.Due, Paid: r.Paid, Outstanding: r.Outstanding, Status: gen.CommissionPayableRowStatus(r.Status),
		}
		if r.NextTier != nil {
			row.NextTier = &gen.CommissionTier{MinBase: r.NextTier.MinBase, BonusRateBp: int(r.NextTier.BonusRateBP)}
		}
		out.Rows = append(out.Rows, row)
	}
	a.reply(w, r, http.StatusOK, out, nil)
}

func commissionPayoutView(p commission.Payout) gen.CommissionPayout {
	paid, _ := parseDate(p.PaidOn)
	return gen.CommissionPayout{
		Id: p.ID, MembershipId: p.MembershipID, StaffName: p.StaffName, Month: p.Month, Amount: p.Amount, PaidOn: paid, Note: p.Note,
		ReversesId: (*openapi_types.UUID)(p.ReversesID), CreatedAt: p.CreatedAt,
	}
}

func (a apiWithCommission) GetCommissionPayouts(w http.ResponseWriter, r *http.Request, q gen.GetCommissionPayoutsParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	list, err := a.svc.ListPayouts(r.Context(), p.BusinessID, deref(q.Month), (*uuid.UUID)(q.MembershipId))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	items := make([]gen.CommissionPayout, 0, len(list))
	for _, x := range list {
		items = append(items, commissionPayoutView(x))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, nil)
}

func (a apiWithCommission) PostCommissionPayouts(w http.ResponseWriter, r *http.Request, _ gen.PostCommissionPayoutsParams) {
	p, ok := commissionCaller(w, r)
	if !ok {
		return
	}
	var in gen.CommissionPayoutInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	out, err := a.svc.RecordPayout(r.Context(), p.BusinessID, commission.ActorOf(p), commission.PayoutInput{
		ID: derefUUID(in.Id), MembershipID: in.MembershipId, Month: in.Month, Amount: in.Amount, PaidOn: dayOf(in.PaidOn),
		Note: deref(in.Note), ReversesID: (*uuid.UUID)(in.ReversesId),
	})
	a.reply(w, r, http.StatusCreated, commissionPayoutView(out), err)
}
