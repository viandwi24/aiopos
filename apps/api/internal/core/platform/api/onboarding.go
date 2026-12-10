package api

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"pos/api/internal/platform/apperr"
)

// Quick-setup progress (CORE-37, docs/specs/onboarding-quick-setup.md).

// Setup statuses. A business with no row is NotStarted.
const (
	SetupNotStarted = "not_started"
	SetupInProgress = "in_progress"
	SetupDone       = "done"
	SetupDismissed  = "dismissed"
)

// SetupAudit is the audit action written when the setup is completed. Its data holds counts only.
const SetupAudit = "business.setup_applied"

// Problem codes of the quick setup.
var (
	ErrVersionConflict   = apperr.New(apperr.KindConflict, "version_conflict", "Panduan sudah diubah di perangkat lain")
	ErrSetupAnswerBanned = apperr.New(apperr.KindUnprocessable, "setup_answer_forbidden", "Jawaban tidak boleh memuat rahasia")
	ErrSetupAnswerBad    = apperr.New(apperr.KindUnprocessable, "setup_answer_invalid", "Jawaban panduan tidak dikenal")
	ErrSetupEventBad     = apperr.New(apperr.KindUnprocessable, "setup_event_invalid", "Kejadian panduan tidak dikenal")
)

// SetupState is the stored progress. Answers is a JSON object whose keys are validated (see ValidateAnswers).
type SetupState struct {
	Status      string
	Step        *string
	Subtype     *string
	Answers     json.RawMessage
	Version     int32 // 0 when nothing has been saved yet
	StartedAt   *time.Time
	CompletedAt *time.Time
	UpdatedAt   *time.Time
}

// SetupSave is one PUT. Version is the version the client last saw (0 when it saw not_started); the save
// is refused with a VersionConflict when it is behind. Status is in_progress (default) or dismissed.
type SetupSave struct {
	Version int32
	Status  string
	Step    *string
	Subtype *string
	Answers json.RawMessage
}

// SetupCounts are the totals the audit entry of a completion carries. Never answers.
type SetupCounts struct {
	ItemsOK        int
	ItemsFailed    int
	ModulesEnabled int
	// Total is the size of the plan the client applied; 0 when not sent. Counts are clamped to it.
	Total int
}

// VersionConflict is the error of a save that lost to another device; it carries the newest state so the
// client can show it. It matches ErrVersionConflict with errors.Is.
type VersionConflict struct{ Current SetupState }

func (e *VersionConflict) Error() string { return "version_conflict" }
func (e *VersionConflict) Unwrap() error { return ErrVersionConflict }

// Onboarding keeps the progress of the quick setup.
type Onboarding interface {
	// Get returns the progress; a business with no row is not_started with version 0.
	Get(ctx context.Context, businessID uuid.UUID) (SetupState, error)
	// Save stores answers and step. 409 version_conflict (a *VersionConflict) when the version is behind,
	// 422 setup_answer_forbidden for a PIN or password key, 422 setup_answer_invalid for an unknown or
	// oversized answer. Opening a finished or dismissed setup again starts a new round.
	Save(ctx context.Context, businessID uuid.UUID, in SetupSave) (SetupState, error)
	// Complete marks the setup done and writes the audit entry business.setup_applied with the counts.
	// Completing a done setup changes nothing and writes nothing.
	Complete(ctx context.Context, businessID uuid.UUID, c SetupCounts, by Actor) (SetupState, error)
}
