package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/platform/api"
	"pos/api/internal/core/platform/store"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/tenant"
)

// Onboarding is the implementation of api.Onboarding: the progress of the quick setup of a business
// (docs/specs/onboarding-quick-setup.md). It stores answers and nothing else; the wizard applies them
// through the endpoints that already exist, so no other domain is touched from here.
type Onboarding struct {
	run *tenant.Runner
	now func() time.Time
}

var _ api.Onboarding = (*Onboarding)(nil)

// NewOnboarding returns the quick-setup service. now is time.Now in production.
func NewOnboarding(run *tenant.Runner, now func() time.Time) *Onboarding {
	if now == nil {
		now = time.Now
	}
	return &Onboarding{run: run, now: now}
}

// MaxSetupAnswersBytes is the largest compact JSON of the answers.
//
// The check constraint of the table counts octet_length(answers::text), and jsonb prints a space after every
// ':' and ',' (up to about twice the compact size), so the limit here is measured on compact JSON and kept
// well under half of the DB limit (16384): a payload Go accepts can never fail the check as a 500.
const MaxSetupAnswersBytes = 6144

const (
	maxAnswerDepth   = 4
	maxAnswerString  = 80
	maxAnswerListLen = 64
	maxCountValue    = 100000
)

// setupSubtypes are the 16 shop types (the check constraint of business_setup.subtype has the same list).
var setupSubtypes = map[string]bool{
	"warung_makan": true, "kafe": true, "restoran": true, "jajanan": true, "kue_roti": true, "kelontong": true,
	"grosir": true, "fashion": true, "elektronik": true, "kecantikan": true, "toko_online": true, "salon": true,
	"laundry": true, "bengkel": true, "jasa_lain": true, "lainnya": true,
}

// setupAnswerKeys are the top-level answer keys the wizard may store. Adding one is a spec change.
var setupAnswerKeys = map[string]bool{
	"subtype": true, "selling": true, "team": true, "multi_outlet": true, "payments": true, "tax": true,
	"staff": true, "modules": true, "inline": true, "categories": true, "excluded": true, "skipped": true,
	"preset_confirmed": true, "applied": true,
}

// bannedAnswerParts are fragments a key must never contain (after splitting at _ . - and camelCase, then
// joining in lower case): a PIN, a password, a card or an account number never enters the progress (spec
// invariant 7). "pin" itself is matched as a whole word or as the end of the joined key, never in the
// middle, so "shipping" and "mapping" stay allowed.
var bannedAnswerParts = []string{
	"password", "passcode", "passwd", "sandi", "rekening", "secret", "token", "cvv", "cvc", "norek", "nomorrek",
	"cardnumber", "cardno", "cardnum", "nomorkartu", "nokartu", "kartunomor", "accountnumber", "accountno",
	"accountnum", "acctnumber", "pincode", "pinnumber", "pinno",
}

var (
	setupStepRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	answerKeyRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
)

// Get implements api.Onboarding.
func (s *Onboarding) Get(ctx context.Context, businessID uuid.UUID) (api.SetupState, error) {
	var out api.SetupState
	err := s.run.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).GetBusinessSetup(ctx, businessID)
		if errors.Is(err, pgx.ErrNoRows) {
			out = notStarted()
			return nil
		}
		if err != nil {
			return fmt.Errorf("read setup: %w", err)
		}
		out = setupView(row)
		return nil
	})
	return out, err
}

// Save implements api.Onboarding.
func (s *Onboarding) Save(ctx context.Context, businessID uuid.UUID, in api.SetupSave) (api.SetupState, error) {
	status := in.Status
	if status == "" {
		status = api.SetupInProgress
	}
	if status != api.SetupInProgress && status != api.SetupDismissed {
		return api.SetupState{}, apperr.ErrValidation.WithField("status", "invalid", "Status hanya boleh in_progress atau dismissed.")
	}
	if in.Step != nil && !setupStepRe.MatchString(*in.Step) {
		return api.SetupState{}, apperr.ErrValidation.WithField("step", "invalid", "Nama langkah tidak valid.")
	}
	if in.Subtype != nil && !setupSubtypes[*in.Subtype] {
		return api.SetupState{}, apperr.ErrValidation.WithField("subtype", "invalid", "Jenis toko tidak dikenal.")
	}
	if in.Version < 0 {
		return api.SetupState{}, apperr.ErrValidation.WithField("version", "invalid", "Versi tidak valid.")
	}
	answers, err := ValidateSetupAnswers(in.Answers)
	if err != nil {
		return api.SetupState{}, err
	}

	var out api.SetupState
	err = s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		now := s.now().UTC()
		cur, err := q.GetBusinessSetupForUpdate(ctx, businessID)
		exists := !errors.Is(err, pgx.ErrNoRows)
		if err != nil && exists {
			return fmt.Errorf("read setup: %w", err)
		}
		have := notStarted()
		if exists {
			have = setupView(cur)
		}
		if in.Version != have.Version {
			return &api.VersionConflict{Current: have}
		}

		step, subtype := have.Step, have.Subtype
		if in.Step != nil {
			step = in.Step
		}
		if in.Subtype != nil {
			subtype = in.Subtype
		}
		startedAt, completedAt := have.StartedAt, have.CompletedAt
		switch {
		case status == api.SetupInProgress && (!exists || have.Status != api.SetupInProgress):
			startedAt, completedAt = &now, nil // a new round: opened first, or again after done or dismissed
		case status == api.SetupDismissed && startedAt == nil:
			startedAt = &now
		}
		if status == api.SetupDismissed {
			completedAt = nil // a dismissed row is not a finished one
		}

		var row store.BusinessSetup
		if !exists {
			row, err = q.InsertBusinessSetup(ctx, store.InsertBusinessSetupParams{
				BusinessID: businessID, Status: status, Step: text(step), Subtype: text(subtype), Answers: answers,
				StartedAt: startedAt, CompletedAt: completedAt, Now: now,
			})
			if errors.Is(err, pgx.ErrNoRows) { // another device inserted first
				latest, gerr := q.GetBusinessSetup(ctx, businessID)
				if gerr != nil {
					return fmt.Errorf("read setup: %w", gerr)
				}
				return &api.VersionConflict{Current: setupView(latest)}
			}
		} else {
			row, err = q.UpdateBusinessSetup(ctx, store.UpdateBusinessSetupParams{
				BusinessID: businessID, Status: status, Step: text(step), Subtype: text(subtype), Answers: answers,
				StartedAt: startedAt, CompletedAt: completedAt, Now: now,
			})
		}
		if err != nil {
			return fmt.Errorf("save setup: %w", err)
		}
		out = setupView(row)
		return nil
	})
	return out, err
}

// Complete implements api.Onboarding.
func (s *Onboarding) Complete(ctx context.Context, businessID uuid.UUID, c api.SetupCounts, by api.Actor) (api.SetupState, error) {
	var out api.SetupState
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		now := s.now().UTC()
		cur, err := q.GetBusinessSetupForUpdate(ctx, businessID)
		exists := !errors.Is(err, pgx.ErrNoRows)
		if err != nil && exists {
			return fmt.Errorf("read setup: %w", err)
		}
		if exists && cur.Status == api.SetupDone {
			out = setupView(cur)
			return nil // idempotent: no second audit entry
		}
		var row store.BusinessSetup
		if !exists {
			row, err = q.InsertBusinessSetup(ctx, store.InsertBusinessSetupParams{
				BusinessID: businessID, Status: api.SetupDone, Answers: []byte("{}"),
				StartedAt: &now, CompletedAt: &now, Now: now,
			})
			if errors.Is(err, pgx.ErrNoRows) { // another device inserted first: finish its row
				cur, err = q.GetBusinessSetupForUpdate(ctx, businessID)
				if err != nil {
					return fmt.Errorf("read setup: %w", err)
				}
				exists = true
			}
		}
		if exists {
			started := cur.StartedAt
			if started == nil {
				started = &now
			}
			row, err = q.UpdateBusinessSetup(ctx, store.UpdateBusinessSetupParams{
				BusinessID: businessID, Status: api.SetupDone, Step: cur.Step, Subtype: cur.Subtype, Answers: cur.Answers,
				StartedAt: started, CompletedAt: &now, Now: now,
			})
		}
		if err != nil {
			return fmt.Errorf("complete setup: %w", err)
		}
		ok, failed, mods := clampCounts(c)
		data, _ := json.Marshal(map[string]any{"items_ok": ok, "items_failed": failed, "modules_enabled": mods})
		if _, err := q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: businessID, ActorMembershipID: by.MembershipID, ActorUserID: by.UserID, DeviceID: by.DeviceID,
			Action: api.SetupAudit, TargetType: pgtype.Text{String: "business_setup", Valid: true},
			TargetID: uuid.NullUUID{UUID: businessID, Valid: true}, Data: data,
		}); err != nil {
			return fmt.Errorf("audit: %w", err)
		}
		out = setupView(row)
		return nil
	})
	return out, err
}

func clamp(n int) int { return max(0, min(n, maxCountValue)) }

// clampCounts keeps the audit numbers inside the plan size the client sent (items_ok and items_failed together,
// modules_enabled alone). Without a size they only stay in 0..maxCountValue.
func clampCounts(c api.SetupCounts) (ok, failed, mods int) {
	ok, failed, mods = clamp(c.ItemsOK), clamp(c.ItemsFailed), clamp(c.ModulesEnabled)
	if c.Total <= 0 {
		return ok, failed, mods
	}
	total := clamp(c.Total)
	ok = min(ok, total)
	failed = min(failed, total-ok)
	mods = min(mods, total)
	return ok, failed, mods
}

func notStarted() api.SetupState {
	return api.SetupState{Status: api.SetupNotStarted, Answers: json.RawMessage("{}")}
}

func text(p *string) pgtype.Text {
	if p == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *p, Valid: true}
}

func setupView(r store.BusinessSetup) api.SetupState {
	st := api.SetupState{
		Status: r.Status, Answers: json.RawMessage(r.Answers), Version: r.Version,
		StartedAt: r.StartedAt, CompletedAt: r.CompletedAt, UpdatedAt: &r.UpdatedAt,
	}
	if r.Step.Valid {
		v := r.Step.String
		st.Step = &v
	}
	if r.Subtype.Valid {
		v := r.Subtype.String
		st.Subtype = &v
	}
	return st
}

// ValidateSetupAnswers checks the answers of a save and returns them compacted. The top level must be an
// object of known keys; no key may name a PIN, password or account number at any depth; strings are short
// (no free text), lists and nesting are bounded, and the whole stays within 6 KB of compact JSON.
func ValidateSetupAnswers(raw json.RawMessage) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return []byte("{}"), nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, api.ErrSetupAnswerBad.WithField("answers", "invalid", "Jawaban harus berupa objek JSON.")
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, api.ErrSetupAnswerBad.WithField("answers", "invalid", "Jawaban harus berupa objek JSON.")
	}
	for k, val := range obj {
		if bannedKey(k) {
			return nil, api.ErrSetupAnswerBanned.WithField("answers."+k, "forbidden", "PIN, kata sandi, dan nomor rekening tidak disimpan di panduan.")
		}
		if !setupAnswerKeys[k] {
			return nil, api.ErrSetupAnswerBad.WithField("answers."+k, "unknown", "Kunci jawaban tidak dikenal.")
		}
		if err := checkAnswerValue("answers."+k, val, 1); err != nil {
			return nil, err
		}
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return nil, api.ErrSetupAnswerBad.WithField("answers", "invalid", "Jawaban tidak bisa dibaca.")
	}
	if len(out) > MaxSetupAnswersBytes {
		return nil, api.ErrSetupAnswerBad.WithField("answers", "too_large", "Jawaban terlalu besar (paling besar 6 KB).")
	}
	return out, nil
}

func bannedKey(k string) bool {
	words := splitKeyWords(k)
	joined := strings.Join(words, "")
	for _, w := range words {
		if w == "pin" {
			return true
		}
	}
	if strings.HasSuffix(joined, "pin") { // ownerpin, staffpin
		return true
	}
	for _, part := range bannedAnswerParts {
		if strings.Contains(joined, part) {
			return true
		}
	}
	return false
}

// splitKeyWords splits a key at _ . - and at camelCase boundaries and lower-cases the words.
func splitKeyWords(k string) []string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	rs := []rune(k)
	for i, r := range rs {
		switch {
		case r == '_' || r == '.' || r == '-':
			flush()
			continue
		case unicode.IsUpper(r) && len(cur) > 0:
			prevLower := unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1])
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if prevLower || nextLower {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

func checkAnswerValue(path string, v any, depth int) error {
	if depth > maxAnswerDepth {
		return api.ErrSetupAnswerBad.WithField(path, "too_deep", "Jawaban bersarang terlalu dalam.")
	}
	switch x := v.(type) {
	case nil, bool:
	case json.Number:
		if _, err := x.Float64(); err != nil {
			return api.ErrSetupAnswerBad.WithField(path, "invalid", "Angka tidak valid.")
		}
	case string:
		if len([]rune(x)) > maxAnswerString {
			return api.ErrSetupAnswerBad.WithField(path, "too_long", "Teks jawaban terlalu panjang.")
		}
	case []any:
		if len(x) > maxAnswerListLen {
			return api.ErrSetupAnswerBad.WithField(path, "too_many", "Daftar jawaban terlalu panjang.")
		}
		for _, e := range x {
			if err := checkAnswerValue(path+"[]", e, depth+1); err != nil {
				return err
			}
		}
	case map[string]any:
		for k, e := range x {
			if bannedKey(k) {
				return api.ErrSetupAnswerBanned.WithField(path+"."+k, "forbidden", "PIN, kata sandi, dan nomor rekening tidak disimpan di panduan.")
			}
			if !answerKeyRe.MatchString(k) {
				return api.ErrSetupAnswerBad.WithField(path+"."+k, "invalid_key", "Nama kunci jawaban tidak valid.")
			}
			if err := checkAnswerValue(path+"."+k, e, depth+1); err != nil {
				return err
			}
		}
	default:
		return api.ErrSetupAnswerBad.WithField(path, "invalid", "Jenis jawaban tidak dikenal.")
	}
	return nil
}
