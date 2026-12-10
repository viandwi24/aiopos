package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/platform/api"
	"pos/api/internal/core/platform/store"
	"pos/api/internal/platform/tenant"
)

// SignIns implements api.SignInAudit.
type SignIns struct {
	run *tenant.Runner
}

var _ api.SignInAudit = (*SignIns)(nil)

// NewSignIns returns the sign-in auditor.
func NewSignIns(run *tenant.Runner) *SignIns { return &SignIns{run: run} }

// Record implements api.SignInAudit: one transaction per business (each log is its own tenant). A
// failure in one business does not stop the others; every failure is returned joined.
func (s *SignIns) Record(ctx context.Context, action string, userID uuid.UUID, method string, members []api.SignInMember) error {
	switch action {
	case api.ActionAuthLogin, api.ActionAuthLogout, api.ActionAuthPasswordChanged, api.ActionAuthContactChanged,
		api.ActionAuthSessionsRevoked, api.ActionAuthProfileUpdated:
	default:
		return fmt.Errorf("sign-in audit: unknown action %q", action)
	}
	data := map[string]any{}
	if method != "" {
		data["method"] = method
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var errs []error
	for _, m := range members {
		err := s.run.Tx(ctx, m.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
			_, err := store.New(tx).InsertAuditLog(ctx, store.InsertAuditLogParams{
				BusinessID:        m.BusinessID,
				ActorMembershipID: uuid.NullUUID{UUID: m.MembershipID, Valid: m.MembershipID != uuid.Nil},
				ActorUserID:       uuid.NullUUID{UUID: userID, Valid: userID != uuid.Nil},
				Action:            action,
				TargetType:        pgtype.Text{String: api.AuditTargetUser, Valid: true},
				TargetID:          uuid.NullUUID{UUID: userID, Valid: userID != uuid.Nil},
				Data:              raw,
			})
			return err
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("%s audit in business %s: %w", action, m.BusinessID, err))
		}
	}
	return errors.Join(errs...)
}
