package api

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// MemberCardPrefix starts the text of a member card QR, so the till can tell a card from a product barcode.
const MemberCardPrefix = "member:"

// MemberCard is a freshly issued card. Token is shown once (it is printed, only its hash is stored).
type MemberCard struct {
	CustomerID uuid.UUID
	Name       string
	Token      string // random, URL-safe; never a phone number
	QRText     string // MemberCardPrefix + Token: the text the QR carries
	IssuedAt   time.Time
}

// MemberCards issues and replaces member cards (POST /customers/{id}/member-card, PAR-23).
type MemberCards interface {
	// IssueMemberCard makes a new random token for the customer and stores its hash, so a card printed
	// before stops working. change_log for the customer (tablets get the new hash) and an audit entry
	// (customer.member_card_issued, without the token). An archived customer is refused.
	IssueMemberCard(ctx context.Context, businessID, id uuid.UUID, by Actor) (MemberCard, error)
}
