package api

import (
	"context"

	"github.com/google/uuid"
)

// Audit actions of the admin sign-in (CORE-35 rule 1, docs/architecture/security.md section 4).
const (
	ActionAuthLogin  = "auth.login"
	ActionAuthLogout = "auth.logout"
	// Account changes by a signed-in person (PAR-19). Same shape as a sign-in entry: one per business of the
	// account, data only `method` (the kind of contact for a contact change; never a value, password or code).
	ActionAuthPasswordChanged = "auth.password_changed"
	ActionAuthContactChanged  = "auth.contact_changed"
	ActionAuthSessionsRevoked = "auth.sessions_revoked"
	ActionAuthProfileUpdated  = "auth.profile_updated"
	AuditTargetUser           = "user"
)

// Sign-in methods written in the data of auth.login.
const (
	SignInPassword = "password"
	SignInOTP      = "otp"
)

// SignInMember is one business the account works in: the audit entry goes to its log.
type SignInMember struct {
	BusinessID   uuid.UUID
	MembershipID uuid.UUID
}

// SignInAudit writes the admin sign-in and sign-out into the audit log of every business the
// account is an active member of. Signing in happens before a business is chosen, so each business
// gets its own entry (actor = the membership). Entries never hold a password, code, token, session
// id, phone number or e-mail address: only the method.
type SignInAudit interface {
	Record(ctx context.Context, action string, userID uuid.UUID, method string, members []SignInMember) error
}
