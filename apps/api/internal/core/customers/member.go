package customers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/customers/api"
	"pos/api/internal/core/customers/store"
)

// AuditMemberCardIssued is the audit action of a new member card. The token never reaches the entry.
const AuditMemberCardIssued = "customer.member_card_issued"

var _ api.MemberCards = (*Service)(nil)

// memberTokenBytes is the size of the random token: 128 bits, which no one can guess or search for.
const memberTokenBytes = 16

// MemberTokenHash is the stored form of a card token: SHA-256, hex. The tablet computes the same on a scan.
func MemberTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// IssueMemberCard implements api.MemberCards.
func (s *Service) IssueMemberCard(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.MemberCard, error) {
	raw := make([]byte, memberTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return api.MemberCard{}, fmt.Errorf("member token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	var out api.MemberCard
	err := s.run.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		c, err := getCustomer(ctx, q, businessID, id)
		if err != nil {
			return err
		}
		if c.ArchivedAt != nil {
			return badRequest("Pelanggan sudah diarsipkan; kartu member tidak bisa dibuat.")
		}
		now := s.now().UTC()
		n, err := q.SetMemberToken(ctx, store.SetMemberTokenParams{BusinessID: businessID, ID: id, TokenHash: pgtype.Text{String: MemberTokenHash(token), Valid: true}, At: &now})
		if err != nil {
			return fmt.Errorf("set member token: %w", err)
		}
		if n == 0 {
			return api.ErrCustomerNotFound
		}
		if err := s.audit(ctx, q, businessID, by, AuditMemberCardIssued, "customer", id, map[string]any{"replaced": c.MemberCardAt != nil}); err != nil {
			return err
		}
		if err := api.Changed(ctx, tx, businessID, api.EntityCustomer, id, "upsert"); err != nil {
			return err
		}
		out = api.MemberCard{CustomerID: id, Name: c.Name, Token: token, QRText: api.MemberCardPrefix + token, IssuedAt: now}
		return nil
	})
	return out, err
}
