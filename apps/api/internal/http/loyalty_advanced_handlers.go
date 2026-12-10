package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"pos/api/internal/http/gen"
	loyaltyapi "pos/api/internal/modules/loyalty/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/httpx"
	"pos/api/internal/platform/sheetfile"
)

// Advanced loyalty (PAR-12): point rules, reward items, points import, reset and the member switch. Same
// handlers struct as loyalty_handlers.go; who may call is the route policy's.

func pointRuleView(r loyaltyapi.PointRule) gen.LoyaltyPointRule {
	return gen.LoyaltyPointRule{
		Id: r.ID, Scope: gen.LoyaltyPointRuleScope(r.Scope), ProductId: r.ProductID, CategoryId: r.CategoryID,
		TargetName: r.TargetName, Mode: gen.LoyaltyPointRuleMode(r.Mode), Points: int(r.Points), Amount: r.Amount,
		Active: r.Active, CreatedAt: r.CreatedAt,
	}
}

func rewardView(r loyaltyapi.Reward) gen.LoyaltyReward {
	return gen.LoyaltyReward{
		Id: r.ID, Name: r.Name, VariantId: r.VariantID, ProductId: r.ProductID, ProductName: r.ProductName,
		VariantName: r.VariantName, PointsCost: int(r.PointsCost), Active: r.Active, CreatedAt: r.CreatedAt,
	}
}

func (a apiWithLoyalty) GetLoyaltyPointRules(w http.ResponseWriter, r *http.Request, _ gen.GetLoyaltyPointRulesParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	rules, err := a.svc.ListPointRules(r.Context(), biz)
	items := make([]gen.LoyaltyPointRule, 0, len(rules))
	for _, x := range rules {
		items = append(items, pointRuleView(x))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithLoyalty) PostLoyaltyPointRules(w http.ResponseWriter, r *http.Request, _ gen.PostLoyaltyPointRulesParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltyPointRuleCreate
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	rule, err := a.svc.CreatePointRule(r.Context(), biz, in.Id, loyaltyapi.PointRuleCreate{
		Scope: string(in.Scope), ProductID: in.ProductId, CategoryID: in.CategoryId,
		PointRuleInput: loyaltyapi.PointRuleInput{Mode: string(in.Mode), Points: int32(in.Points), Amount: in.Amount, Active: in.Active},
	}, by)
	a.reply(w, r, http.StatusCreated, pointRuleView(rule), err)
}

func (a apiWithLoyalty) PatchLoyaltyPointRulesRuleId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchLoyaltyPointRulesRuleIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltyPointRuleInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	rule, err := a.svc.UpdatePointRule(r.Context(), biz, id, loyaltyapi.PointRuleInput{
		Mode: string(in.Mode), Points: int32(in.Points), Amount: in.Amount, Active: in.Active, Archived: in.Archived != nil && *in.Archived,
	}, by)
	a.reply(w, r, http.StatusOK, pointRuleView(rule), err)
}

func (a apiWithLoyalty) GetLoyaltyRewards(w http.ResponseWriter, r *http.Request, _ gen.GetLoyaltyRewardsParams) {
	biz, _, ok := a.actor(w, r)
	if !ok {
		return
	}
	rs, err := a.svc.ListRewards(r.Context(), biz)
	items := make([]gen.LoyaltyReward, 0, len(rs))
	for _, x := range rs {
		items = append(items, rewardView(x))
	}
	a.reply(w, r, http.StatusOK, map[string]any{"items": items}, err)
}

func (a apiWithLoyalty) PostLoyaltyRewards(w http.ResponseWriter, r *http.Request, _ gen.PostLoyaltyRewardsParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltyRewardCreate
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	rw, err := a.svc.CreateReward(r.Context(), biz, in.Id, loyaltyapi.RewardInput{
		Name: in.Name, VariantID: in.VariantId, PointsCost: int32(in.PointsCost), Active: in.Active,
	}, by)
	a.reply(w, r, http.StatusCreated, rewardView(rw), err)
}

func (a apiWithLoyalty) PatchLoyaltyRewardsRewardId(w http.ResponseWriter, r *http.Request, id openapi_types.UUID, _ gen.PatchLoyaltyRewardsRewardIdParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltyRewardInput
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	rw, err := a.svc.UpdateReward(r.Context(), biz, id, loyaltyapi.RewardInput{
		Name: in.Name, VariantID: in.VariantId, PointsCost: int32(in.PointsCost), Active: in.Active, Archived: in.Archived != nil && *in.Archived,
	}, by)
	a.reply(w, r, http.StatusOK, rewardView(rw), err)
}

func (a apiWithLoyalty) PostLoyaltyMembersStatus(w http.ResponseWriter, r *http.Request, _ gen.PostLoyaltyMembersStatusParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.PostLoyaltyMembersStatusJSONBody
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	n, err := a.svc.SetMembersActive(r.Context(), biz, in.CustomerIds, in.Active, by)
	a.reply(w, r, http.StatusOK, map[string]any{"changed": n}, err)
}

func (a apiWithLoyalty) PostLoyaltyPointsReset(w http.ResponseWriter, r *http.Request, _ gen.PostLoyaltyPointsResetParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	var in gen.LoyaltyPointsReset
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	var ids []uuid.UUID
	if in.CustomerIds != nil {
		ids = *in.CustomerIds
	}
	res, err := a.svc.ResetPoints(r.Context(), biz, in.Id, ids, in.Note, by)
	a.reply(w, r, http.StatusOK, map[string]any{"customers": res.Customers, "points_removed": res.PointsRemoved}, err)
}

func (a apiWithLoyalty) PostLoyaltyPointsImport(w http.ResponseWriter, r *http.Request, _ gen.PostLoyaltyPointsImportParams) {
	biz, by, ok := a.actor(w, r)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(MaxBodyBytes); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteProblem(w, r, err)
			return
		}
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Kirim berkas sebagai multipart/form-data dengan kolom file."))
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("file", "required", "Pilih berkas .xlsx atau .csv."))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBodyBytes+1))
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	if len(data) > MaxBodyBytes {
		httpx.WriteProblem(w, r, apperr.ErrBodyTooLarge)
		return
	}
	in := loyaltyapi.PointsImportRequest{FileName: hdr.Filename, Data: data, Mode: r.FormValue("mode"), Note: r.FormValue("note")}
	if v := r.FormValue("dry_run"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("dry_run", "invalid", "Isi true atau false."))
			return
		}
		in.DryRun = b
	}
	res, err := a.svc.ImportPoints(r.Context(), biz, in, by)
	out := gen.LoyaltyPointsImportResult{
		DryRun: res.DryRun, Committed: res.Committed, TotalRows: res.TotalRows, Changed: res.Changed, Unchanged: res.Unchanged,
		Points: res.Points, Errors: make([]gen.LoyaltyPointsImportError, 0, len(res.Errors)),
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, gen.LoyaltyPointsImportError{Row: e.Row, Column: e.Column, Code: e.Code, Message: e.Message})
	}
	a.reply(w, r, http.StatusOK, out, err)
}

func (a apiWithLoyalty) GetLoyaltyPointsImportTemplate(w http.ResponseWriter, r *http.Request, p gen.GetLoyaltyPointsImportTemplateParams) {
	if _, _, ok := a.actor(w, r); !ok {
		return
	}
	table := sheetfile.Table{
		Title:   "Poin",
		Headers: loyaltyapi.PointsTemplateHeaders,
		Rows:    [][]any{{"0812 3456 7890", "Budi", int64(150), "Saldo awal dari buku lama"}},
	}
	if p.Format != nil && *p.Format == gen.GetLoyaltyPointsImportTemplateParamsFormatCsv {
		data, err := sheetfile.CSV(table)
		if err != nil {
			httpx.WriteProblem(w, r, err)
			return
		}
		writeFile(w, data, "text/csv; charset=utf-8", "templat-impor-poin.csv")
		return
	}
	data, err := sheetfile.XLSX(table)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	writeFile(w, data, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "templat-impor-poin.xlsx")
}
