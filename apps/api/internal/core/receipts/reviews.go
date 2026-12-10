package receipts

// Receipt reviews (PAR-10, docs/specs/receipts.md "Ulasan"): a buyer rates the shop from the digital receipt, the
// owner reads and hides. Anonymous by construction: nothing about the buyer is read, stored or shown.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"pos/api/internal/core/receipts/api"
	"pos/api/internal/core/receipts/store"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/tenant"
)

// Audit actions of reviews.
const (
	AuditReviewHidden  = "receipt_review.hidden"
	AuditReviewsToggle = "receipt_review.setting"
)

func reviewInvalid(field, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	return api.ErrReviewInvalid.WithDetail("%s", msg).WithField(field, "invalid", msg)
}

// clean trims the text, drops control characters (a newline stays only when keepLines) and folds runs of blanks,
// so a review cannot carry an invisible payload or a wall of whitespace.
func clean(s string, keepLines bool) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r':
			if keepLines {
				b.WriteRune('\n')
			} else {
				b.WriteRune(' ')
			}
		case unicode.IsControl(r) || r == 0x200b || r == 0x202e || r == 0xfeff:
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	for strings.Contains(out, "\n\n\n") {
		out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
	}
	return out
}

// SubmitReview implements api.Service.
func (s *Service) SubmitReview(ctx context.Context, token string, in api.ReviewInput) error {
	if !api.ParseToken(token) {
		return api.ErrNotFound
	}
	hash := api.HashToken(token)
	var link store.FindLinkRow
	err := s.runner.LookupTx(ctx, tenant.Lookup{ReceiptTokenHash: hash}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		link, err = store.New(tx).FindLink(ctx, hash)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("find receipt link: %w", err)
	}

	if in.Rating < 1 || in.Rating > 5 {
		return reviewInvalid("rating", "Pilih 1 sampai 5 bintang.")
	}
	comment, nick := clean(in.Comment, true), clean(in.Nickname, false)
	if utf8.RuneCountInString(comment) > api.MaxCommentLen {
		return reviewInvalid("comment", "Kritik dan saran paling banyak %d karakter.", api.MaxCommentLen)
	}
	if utf8.RuneCountInString(nick) > api.MaxNicknameLen {
		return reviewInvalid("nickname", "Nama panggilan paling banyak %d karakter.", api.MaxNicknameLen)
	}

	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("review id: %w", err)
	}
	return s.runner.Tx(ctx, link.BusinessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		t, err := q.ReviewTarget(ctx, store.ReviewTargetParams{BusinessID: link.BusinessID, OrderID: link.OrderID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("review target: %w", err)
		}
		if !paidStatuses[t.Status] || t.ClosedAt == nil {
			return api.ErrNotFound
		}
		if s.now().After(t.ClosedAt.UTC().AddDate(0, s.validity, 0)) {
			return api.ErrExpired
		}
		if !t.ReceiptReviewsEnabled {
			return api.ErrReviewsOff
		}
		n, err := q.InsertReview(ctx, store.InsertReviewParams{
			ID: id, BusinessID: link.BusinessID, OrderID: link.OrderID, Rating: int16(in.Rating),
			Comment: comment, Nickname: nick, CreatedAt: s.now().UTC(),
		})
		if err != nil {
			return fmt.Errorf("insert review: %w", err)
		}
		if n == 0 {
			return api.ErrAlreadyReviewed
		}
		return nil
	})
}

// ListReviews implements api.Service.
func (s *Service) ListReviews(ctx context.Context, businessID uuid.UUID, f api.ReviewFilter) (api.ReviewList, error) {
	if f.Rating < 0 || f.Rating > 5 {
		return api.ReviewList{}, reviewInvalid("rating", "Bintang harus 1 sampai 5.")
	}
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 50
	}
	f.Offset = max(f.Offset, 0)
	out := api.ReviewList{Items: []api.Review{}}
	err := s.runner.ReadTx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		var err error
		if out.Enabled, err = q.ReviewsEnabled(ctx, businessID); err != nil {
			return fmt.Errorf("reviews enabled: %w", err)
		}
		sum, err := q.ReviewSummary(ctx, store.ReviewSummaryParams{
			BusinessID: businessID, Since: s.now().UTC().AddDate(0, 0, -api.ReviewRecentDays),
		})
		if err != nil {
			return fmt.Errorf("review summary: %w", err)
		}
		out.Summary = api.ReviewSummary{
			Total: sum.Total, Average: sum.Average, Recent: sum.Recent,
			Distribution: [5]int64{sum.R1, sum.R2, sum.R3, sum.R4, sum.R5},
		}
		if out.Total, err = q.CountReviews(ctx, store.CountReviewsParams{
			BusinessID: businessID, Rating: int32(f.Rating), IncludeHidden: f.IncludeHidden,
		}); err != nil {
			return fmt.Errorf("count reviews: %w", err)
		}
		rows, err := q.ListReviews(ctx, store.ListReviewsParams{
			BusinessID: businessID, Rating: int32(f.Rating), IncludeHidden: f.IncludeHidden,
			MaxRows: int32(f.Limit), SkipRows: int32(f.Offset),
		})
		if err != nil {
			return fmt.Errorf("list reviews: %w", err)
		}
		for _, r := range rows {
			v := api.Review{
				ID: r.ID, OrderID: r.OrderID, OrderNumber: r.OrderNumber, Rating: int(r.Rating),
				Comment: r.Comment, Nickname: r.Nickname, CreatedAt: r.CreatedAt,
			}
			if r.HiddenAt != nil {
				v.HiddenAt = r.HiddenAt
				if r.HiddenReason.Valid {
					reason := r.HiddenReason.String
					v.HiddenReason = &reason
				}
			}
			out.Items = append(out.Items, v)
		}
		return nil
	})
	return out, err
}

func actorOf(p auth.Principal) (m, u uuid.NullUUID) {
	return uuid.NullUUID{UUID: p.MembershipID, Valid: p.MembershipID != uuid.Nil},
		uuid.NullUUID{UUID: p.UserID, Valid: p.UserID != uuid.Nil}
}

// HideReview implements api.Service.
func (s *Service) HideReview(ctx context.Context, businessID, id uuid.UUID, by auth.Principal, reason string) error {
	reason = clean(reason, false)
	if n := utf8.RuneCountInString(reason); n < 3 || n > 200 {
		return reviewInvalid("reason", "Alasan 3 sampai 200 karakter.")
	}
	if by.MembershipID == uuid.Nil {
		return api.ErrReviewNotFound // the route policy requires a member; this only guards a misuse
	}
	return s.runner.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		now := s.now().UTC()
		row, err := q.HideReview(ctx, store.HideReviewParams{
			BusinessID: businessID, ID: id, HiddenAt: &now, HiddenReason: pgtype.Text{String: reason, Valid: true},
			HiddenBy: uuid.NullUUID{UUID: by.MembershipID, Valid: true},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			hidden, err := q.ReviewHidden(ctx, store.ReviewHiddenParams{BusinessID: businessID, ID: id})
			if errors.Is(err, pgx.ErrNoRows) {
				return api.ErrReviewNotFound
			}
			if err != nil {
				return fmt.Errorf("review hidden: %w", err)
			}
			if hidden {
				return api.ErrReviewHidden
			}
			return api.ErrReviewNotFound
		}
		if err != nil {
			return fmt.Errorf("hide review: %w", err)
		}
		data, _ := json.Marshal(map[string]any{"order_id": row.OrderID, "reason": reason})
		mem, usr := actorOf(by)
		return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: businessID, ActorMembershipID: mem, ActorUserID: usr, Action: AuditReviewHidden,
			TargetType: pgtype.Text{String: "receipt_review", Valid: true}, TargetID: uuid.NullUUID{UUID: id, Valid: true}, Data: data,
		})
	})
}

// SetReviewsEnabled implements api.Service.
func (s *Service) SetReviewsEnabled(ctx context.Context, businessID uuid.UUID, by auth.Principal, enabled bool) error {
	return s.runner.Tx(ctx, businessID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		prev, err := q.ReviewsEnabled(ctx, businessID)
		if err != nil {
			return fmt.Errorf("reviews enabled: %w", err)
		}
		if prev == enabled {
			return nil
		}
		if _, err := q.SetReviewsEnabled(ctx, store.SetReviewsEnabledParams{BusinessID: businessID, Enabled: enabled}); err != nil {
			return fmt.Errorf("set reviews enabled: %w", err)
		}
		data, _ := json.Marshal(map[string]any{"receipt_reviews_enabled": map[string]bool{"from": prev, "to": enabled}})
		mem, usr := actorOf(by)
		return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
			BusinessID: businessID, ActorMembershipID: mem, ActorUserID: usr, Action: AuditReviewsToggle,
			TargetType: pgtype.Text{String: "settings", Valid: true}, TargetID: uuid.NullUUID{UUID: businessID, Valid: true}, Data: data,
		})
	})
}
