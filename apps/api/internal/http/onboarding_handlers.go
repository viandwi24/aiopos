package http

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"

	platform "pos/api/internal/core/platform/api"
	"pos/api/internal/http/gen"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/httpx"
)

// OnboardingEventLimit is how many analytics events one business may post per minute.
const OnboardingEventLimit = 120

// onboardingHandlers serves the quick-setup progress (CORE-37). Who may call is the route policy
// (settings.manage); the business comes from the session only.
type onboardingHandlers struct {
	svc        platform.Onboarding
	eventLimit *windowLimiter
}

// apiWithOnboarding puts the onboarding handlers over the rest of the API (see apiWithAuth).
type apiWithOnboarding struct {
	gen.ServerInterface
	*onboardingHandlers
}

func (a apiWithOnboarding) GetOnboarding(w http.ResponseWriter, r *http.Request, _ gen.GetOnboardingParams) {
	a.get(w, r)
}
func (a apiWithOnboarding) PutOnboarding(w http.ResponseWriter, r *http.Request, _ gen.PutOnboardingParams) {
	a.save(w, r)
}
func (a apiWithOnboarding) PostOnboardingComplete(w http.ResponseWriter, r *http.Request, _ gen.PostOnboardingCompleteParams) {
	a.complete(w, r)
}
func (a apiWithOnboarding) PostOnboardingEvents(w http.ResponseWriter, r *http.Request, _ gen.PostOnboardingEventsParams) {
	a.event(w, r)
}

func (h *onboardingHandlers) get(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	st, err := h.svc.Get(r.Context(), p.BusinessID)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, onboardingView(st))
}

func (h *onboardingHandlers) save(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	var in gen.OnboardingSave
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	answers, err := json.Marshal(in.Answers)
	if err != nil {
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Jawaban tidak bisa dibaca."))
		return
	}
	save := platform.SetupSave{Version: in.Version, Step: in.Step, Subtype: in.Subtype, Answers: answers}
	if in.Status != nil {
		save.Status = string(*in.Status)
	}
	st, err := h.svc.Save(r.Context(), p.BusinessID, save)
	if err != nil {
		var vc *platform.VersionConflict
		if errors.As(err, &vc) {
			h.writeConflict(w, vc)
			return
		}
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, onboardingView(st))
}

// writeConflict answers 409 version_conflict as a problem that also carries the newest state.
func (h *onboardingHandlers) writeConflict(w http.ResponseWriter, vc *platform.VersionConflict) {
	pr, _ := httpx.ProblemOf(platform.ErrVersionConflict.WithDetail("Panduan diubah di perangkat lain; jawaban terbaru dimuat."))
	body := struct {
		httpx.Problem
		Current gen.OnboardingState `json:"current"`
	}{pr, onboardingView(vc.Current)}
	hd := w.Header()
	hd.Set("Content-Type", httpx.ProblemContentType)
	hd.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(body)
}

func (h *onboardingHandlers) complete(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	var in gen.OnboardingComplete
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteProblem(w, r, err)
			return
		}
		httpx.WriteProblem(w, r, apperr.ErrBadRequest.WithDetail("Isi permintaan harus berupa JSON yang valid."))
		return
	}
	counts := platform.SetupCounts{ItemsOK: intOr0(in.ItemsOk), ItemsFailed: intOr0(in.ItemsFailed), ModulesEnabled: intOr0(in.ModulesEnabled), Total: intOr0(in.ItemsTotal)}
	if counts.ItemsOK < 0 || counts.Total < 0 || counts.ItemsFailed < 0 || counts.ModulesEnabled < 0 {
		httpx.WriteProblem(w, r, apperr.ErrValidation.WithField("items_ok", "invalid", "Jumlah tidak boleh negatif."))
		return
	}
	by := platform.Actor{
		MembershipID: uuid.NullUUID{UUID: p.MembershipID, Valid: true},
		UserID:       uuid.NullUUID{UUID: p.UserID, Valid: true},
	}
	st, err := h.svc.Complete(r.Context(), p.BusinessID, counts, by)
	if err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	noStore(w)
	httpx.WriteJSON(w, r, http.StatusOK, onboardingView(st))
}

func intOr0(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// Analytics events (spec CORE-37, "Analitik"): a fixed list of names, each with its own allowed fields and
// value shapes. Nothing free-form is accepted, so no shop name, PIN or tax rate can reach the log.
type eventField func(v any) bool

var (
	eventWord = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)
	isBool    = eventField(func(v any) bool { _, ok := v.(bool); return ok })
	isCount   = eventField(func(v any) bool {
		f, ok := v.(float64)
		return ok && f >= 0 && f <= 1e9 && f == float64(int64(f))
	})
	isWord = eventField(func(v any) bool { s, ok := v.(string); return ok && eventWord.MatchString(s) })
)

func oneOf(vals ...string) eventField {
	return func(v any) bool { s, ok := v.(string); return ok && slices.Contains(vals, s) }
}

var onboardingEvents = map[string]map[string]eventField{
	"setup_opened":          {"source": oneOf("register", "banner", "settings", "modules"), "resumed": isBool},
	"setup_step_viewed":     {"step": isWord, "index": isCount},
	"setup_step_completed":  {"step": isWord, "duration_ms": isCount, "skipped": isBool},
	"setup_type_chosen":     {"subtype": isWord, "changed_preset": isBool},
	"setup_module_answered": {"module_key": isWord, "answer": oneOf("yes", "later"), "preselected": isBool, "source": oneOf("main", "more")},
	"setup_applied":         {"items_ok": isCount, "items_failed": isCount, "modules_enabled": isCount, "duration_ms": isCount},
	"setup_item_failed":     {"item": isWord, "code": isWord},
	"setup_completed":       {"total_duration_ms": isCount, "steps_skipped": isCount},
	"setup_dismissed":       {"at_step": isWord},
}

func (h *onboardingHandlers) event(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok || p.Kind != auth.KindUser {
		httpx.WriteProblem(w, r, apperr.ErrUnauthenticated)
		return
	}
	var in gen.OnboardingEvent
	if err := decode(r, &in); err != nil {
		httpx.WriteProblem(w, r, err)
		return
	}
	fields, known := onboardingEvents[string(in.Name)]
	if !known {
		httpx.WriteProblem(w, r, platform.ErrSetupEventBad.WithField("name", "unknown", "Nama kejadian tidak dikenal."))
		return
	}
	if wait, ok := h.eventLimit.allow(p.BusinessID.String()); !ok {
		httpx.WriteProblem(w, r, apperr.ErrTooManyRequests.WithRetryAfter(wait))
		return
	}
	data := map[string]any{}
	if in.Data != nil {
		data = *in.Data
	}
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	attrs := []any{"business_id", p.BusinessID.String(), "event", string(in.Name)}
	for _, k := range keys {
		check, allowed := fields[k]
		if !allowed || !check(data[k]) {
			httpx.WriteProblem(w, r, platform.ErrSetupEventBad.WithField("data."+k, "invalid", "Kolom kejadian tidak diizinkan atau nilainya tidak valid."))
			return
		}
		attrs = append(attrs, slog.Any(k, data[k]))
	}
	httpx.LoggerFrom(r.Context()).Info("onboarding_event", attrs...)
	w.WriteHeader(http.StatusNoContent)
}

func onboardingView(s platform.SetupState) gen.OnboardingState {
	answers := map[string]any{}
	if len(s.Answers) > 0 {
		_ = json.Unmarshal(s.Answers, &answers)
	}
	return gen.OnboardingState{
		Status: gen.OnboardingStatus(s.Status), Step: s.Step, Subtype: s.Subtype, Answers: answers,
		Version: s.Version, StartedAt: s.StartedAt, CompletedAt: s.CompletedAt, UpdatedAt: s.UpdatedAt,
	}
}

func newOnboardingHandlers(svc platform.Onboarding) *onboardingHandlers {
	return &onboardingHandlers{svc: svc, eventLimit: newWindowLimiter(OnboardingEventLimit, time.Minute, nil)}
}
