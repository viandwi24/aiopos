package broadcast

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/broadcast/api"
	"pos/api/internal/modules/broadcast/store"
)

func statsOf(total, pending, sent, delivered, read, failed, skipped int64) api.Stats {
	return api.Stats{Total: total, Pending: pending, Sent: sent, Delivered: delivered, Read: read, Failed: failed, Skipped: skipped}
}

// Campaigns implements api.Service: the newest 100.
func (s *Service) Campaigns(ctx context.Context, businessID uuid.UUID) ([]api.Campaign, error) {
	out := []api.Campaign{}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		rows, err := q.ListCampaigns(ctx, store.ListCampaignsParams{BusinessID: businessID, MaxRows: 100})
		if err != nil {
			return fmt.Errorf("list campaigns: %w", err)
		}
		for _, r := range rows {
			out = append(out, api.Campaign{
				ID: r.ID, Name: r.Name, Mode: r.Mode, Status: r.Status, ScheduledAt: r.ScheduledAt, StartedAt: r.StartedAt,
				FinishedAt: r.FinishedAt, CreatedAt: r.CreatedAt,
				Stats: statsOf(r.Total, r.Pending, r.Sent, r.Delivered, r.ReadCount, r.Failed, r.Skipped),
			})
		}
		return nil
	})
	return out, err
}

func (s *Service) campaignView(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (api.Campaign, error) {
	r, err := q.GetCampaign(ctx, store.GetCampaignParams{BusinessID: businessID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Campaign{}, api.ErrNotFound.WithDetail("Kampanye tidak ditemukan.")
	}
	if err != nil {
		return api.Campaign{}, fmt.Errorf("get campaign: %w", err)
	}
	st, err := q.CampaignStats(ctx, store.CampaignStatsParams{BusinessID: businessID, CampaignID: id})
	if err != nil {
		return api.Campaign{}, fmt.Errorf("campaign stats: %w", err)
	}
	return api.Campaign{
		ID: r.ID, Name: r.Name, Body: r.Body, Segment: decodeSegment(r.Segment), Mode: r.Mode, Status: r.Status,
		ScheduledAt: r.ScheduledAt, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, CreatedAt: r.CreatedAt,
		Stats: statsOf(st.Total, st.Pending, st.Sent, st.Delivered, st.ReadCount, st.Failed, st.Skipped),
	}, nil
}

// Campaign implements api.Service.
func (s *Service) Campaign(ctx context.Context, businessID, id uuid.UUID) (api.Campaign, error) {
	var out api.Campaign
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		var err error
		out, err = s.campaignView(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// CreateCampaign implements api.Service: a draft. Nothing is sent and no recipient exists yet.
func (s *Service) CreateCampaign(ctx context.Context, businessID uuid.UUID, in api.CampaignInput, by api.Actor) (api.Campaign, error) {
	name, body := strings.TrimSpace(in.Name), strings.TrimSpace(in.Body)
	if in.ID == uuid.Nil {
		return api.Campaign{}, invalid("id", "Id kampanye wajib (UUIDv7 dari klien).")
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > api.MaxNameLen {
		return api.Campaign{}, invalid("name", "Nama kampanye 1 sampai %d karakter.", api.MaxNameLen)
	}
	if n := utf8.RuneCountInString(body); n < 1 || n > api.MaxBodyLen {
		return api.Campaign{}, invalid("body", "Pesan 1 sampai %d karakter.", api.MaxBodyLen)
	}
	if hasControl(name) || hasControl(body) {
		return api.Campaign{}, invalid("body", "Teks memuat karakter yang tidak diizinkan.")
	}
	if in.Mode != api.ModeManual && in.Mode != api.ModeMock {
		return api.Campaign{}, invalid("mode", "Mode harus manual atau mock.")
	}
	if in.ScheduledAt != nil && in.Mode != api.ModeMock {
		return api.Campaign{}, invalid("scheduled_at", "Jadwal hanya untuk pengiriman otomatis; mode manual dikirim sendiri oleh pemilik.")
	}
	if in.ScheduledAt != nil && !in.ScheduledAt.After(s.now()) {
		return api.Campaign{}, invalid("scheduled_at", "Jadwal harus di masa depan.")
	}
	if in.Mode == api.ModeMock && s.opt.Provider == nil {
		return api.Campaign{}, api.ErrProviderOff
	}
	if err := validateSegment(in.Segment); err != nil {
		return api.Campaign{}, err
	}
	seg, err := encodeSegment(in.Segment)
	if err != nil {
		return api.Campaign{}, err
	}
	var out api.Campaign
	err = s.tx(ctx, businessID, true, func(ctx context.Context, q *store.Queries) error {
		if err := q.InsertCampaign(ctx, store.InsertCampaignParams{
			ID: in.ID, BusinessID: businessID, Name: name, Body: body, Segment: seg, Mode: in.Mode,
			ScheduledAt: in.ScheduledAt, CreatedBy: by.MembershipID,
		}); err != nil {
			if isPgCode(err, "23505") { // the client's id was used already: same id, answer the stored one
				var cerr error
				out, cerr = s.campaignView(ctx, q, businessID, in.ID)
				return cerr
			}
			return fmt.Errorf("insert campaign: %w", err)
		}
		if err := audit(ctx, q, businessID, by, "broadcast.campaign_created", in.ID, map[string]any{"mode": in.Mode}); err != nil {
			return err
		}
		var err error
		out, err = s.campaignView(ctx, q, businessID, in.ID)
		return err
	})
	return out, err
}

// Send implements api.Service.
func (s *Service) Send(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.Campaign, error) {
	var out api.Campaign
	err := s.tx(ctx, businessID, true, func(ctx context.Context, q *store.Queries) error {
		c, err := q.LockCampaign(ctx, store.LockCampaignParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Kampanye tidak ditemukan.")
		}
		if err != nil {
			return fmt.Errorf("lock campaign: %w", err)
		}
		switch c.Status {
		case api.CampaignCancelled:
			return api.ErrNotDraft
		case api.CampaignDraft:
		default: // already sent or scheduled: the same answer again, no new recipients, nothing sent twice
			out, err = s.campaignView(ctx, q, businessID, id)
			return err
		}
		if c.Mode == api.ModeMock && s.opt.Provider == nil {
			return api.ErrProviderOff
		}
		now := s.now()
		if c.ScheduledAt != nil && c.ScheduledAt.After(now) {
			if err := q.SetCampaignStatus(ctx, store.SetCampaignStatusParams{BusinessID: businessID, ID: id, Status: api.CampaignScheduled}); err != nil {
				return fmt.Errorf("schedule campaign: %w", err)
			}
		} else {
			n, err := s.materialize(ctx, q, businessID, id, decodeSegment(c.Segment))
			if err != nil {
				return err
			}
			if n == 0 {
				return api.ErrNoRecipients
			}
			if err := q.SetCampaignStatus(ctx, store.SetCampaignStatusParams{BusinessID: businessID, ID: id, Status: api.CampaignSending, At: &now}); err != nil {
				return fmt.Errorf("start campaign: %w", err)
			}
			// A customer who stopped (or changed phone) between the segment read and now must not stay pending.
			if err := s.finishCampaigns(ctx, q, businessID, now); err != nil {
				return err
			}
		}
		if err := audit(ctx, q, businessID, by, "broadcast.campaign_sent", id, map[string]any{"mode": c.Mode}); err != nil {
			return err
		}
		out, err = s.campaignView(ctx, q, businessID, id)
		return err
	})
	return out, err
}

// Cancel implements api.Service: what is still pending is skipped, what was sent stays as it is.
func (s *Service) Cancel(ctx context.Context, businessID, id uuid.UUID, by api.Actor) (api.Campaign, error) {
	var out api.Campaign
	err := s.tx(ctx, businessID, true, func(ctx context.Context, q *store.Queries) error {
		c, err := q.LockCampaign(ctx, store.LockCampaignParams{BusinessID: businessID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Kampanye tidak ditemukan.")
		}
		if err != nil {
			return fmt.Errorf("lock campaign: %w", err)
		}
		switch c.Status {
		case api.CampaignCancelled:
			out, err = s.campaignView(ctx, q, businessID, id)
			return err
		case api.CampaignDone:
			return api.ErrNotDraft.WithDetail("Kampanye ini sudah selesai.")
		}
		now := s.now()
		if _, err := q.SkipPendingForCampaign(ctx, store.SkipPendingForCampaignParams{BusinessID: businessID, CampaignID: id}); err != nil {
			return fmt.Errorf("skip pending: %w", err)
		}
		if err := q.SetCampaignStatus(ctx, store.SetCampaignStatusParams{BusinessID: businessID, ID: id, Status: api.CampaignCancelled, At: &now}); err != nil {
			return fmt.Errorf("cancel campaign: %w", err)
		}
		if err := audit(ctx, q, businessID, by, "broadcast.campaign_cancelled", id, map[string]any{}); err != nil {
			return err
		}
		out, err = s.campaignView(ctx, q, businessID, id)
		return err
	})
	return out, err
}

func encodeCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at.UnixMicro(), 10) + "|" + id.String()))
}

func decodeCursor(c string) (time.Time, uuid.UUID, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	us, idText, ok := strings.Cut(string(raw), "|")
	n, err1 := strconv.ParseInt(us, 10, 64)
	id, err2 := uuid.Parse(idText)
	if !ok || err1 != nil || err2 != nil {
		return time.Time{}, uuid.Nil, false
	}
	return time.UnixMicro(n).UTC(), id, true
}

// Recipients implements api.Service. A wa.me link is made only for a pending recipient of a manual campaign whose
// customer is opted in right now; the phone number itself never leaves in the answer.
func (s *Service) Recipients(ctx context.Context, businessID, campaignID uuid.UUID, status, cursor string, limit int) (api.RecipientPage, error) {
	if limit <= 0 {
		limit = api.DefaultPage
	}
	limit = min(limit, api.MaxPage)
	switch status {
	case "", api.RecipientPending, api.RecipientSent, api.RecipientDelivered, api.RecipientRead, api.RecipientFailed, api.RecipientSkipped:
	default:
		return api.RecipientPage{}, invalid("status", "Status penerima tidak dikenal.")
	}
	params := store.ListRecipientsParams{BusinessID: businessID, CampaignID: campaignID, Status: pgText(status), MaxRows: int32(limit + 1)}
	if cursor != "" {
		at, id, ok := decodeCursor(cursor)
		if !ok {
			return api.RecipientPage{}, invalid("cursor", "Kursor tidak valid.")
		}
		params.AfterCreated, params.AfterID = &at, nullUUID(id)
	}
	out := api.RecipientPage{Items: []api.Recipient{}}
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		camp, err := q.GetCampaign(ctx, store.GetCampaignParams{BusinessID: businessID, ID: campaignID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Kampanye tidak ditemukan.")
		}
		if err != nil {
			return fmt.Errorf("get campaign: %w", err)
		}
		rows, err := q.ListRecipients(ctx, params)
		if err != nil {
			return fmt.Errorf("list recipients: %w", err)
		}
		var set api.Settings
		var bizName string
		manual := camp.Mode == api.ModeManual
		if manual {
			if set, err = readSettings(ctx, q, businessID); err != nil {
				return err
			}
			if bizName, err = q.BusinessName(ctx, businessID); err != nil {
				return fmt.Errorf("business name: %w", err)
			}
		}
		for i, r := range rows {
			if i == limit {
				out.Next = encodeCursor(rows[limit-1].CreatedAt, rows[limit-1].ID)
				break
			}
			rec := api.Recipient{
				ID: r.ID, CustomerID: r.CustomerID, CustomerName: r.CustomerName, Status: r.Status, SkipReason: textPtr(r.SkipReason),
				ErrorCode: textPtr(r.ErrorCode), SentAt: r.SentAt, DeliveredAt: r.DeliveredAt, ReadAt: r.ReadAt, FailedAt: r.FailedAt, CreatedAt: r.CreatedAt,
			}
			if manual && camp.Status == api.CampaignSending && r.Status == api.RecipientPending && r.OptedIn {
				if p := waPhone(r.Phone.String); p != "" {
					text := finalText(camp.Body, set.Footer, r.CustomerName, bizName, s.tokenURL(businessID, r.CustomerID))
					l := waLink(p, text)
					rec.WaLink = &l
				}
			}
			out.Items = append(out.Items, rec)
		}
		return nil
	})
	return out, err
}

// MarkSent implements api.Service: the owner sent the wa.me message by hand. Marking twice changes nothing.
func (s *Service) MarkSent(ctx context.Context, businessID, campaignID, recipientID uuid.UUID, by api.Actor) (api.Recipient, error) {
	var out api.Recipient
	err := s.tx(ctx, businessID, true, func(ctx context.Context, q *store.Queries) error {
		camp, err := q.LockCampaign(ctx, store.LockCampaignParams{BusinessID: businessID, ID: campaignID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Kampanye tidak ditemukan.")
		}
		if err != nil {
			return fmt.Errorf("lock campaign: %w", err)
		}
		if camp.Mode != api.ModeManual {
			return invalid("mode", "Hanya kampanye manual yang ditandai terkirim oleh pemilik.")
		}
		rec, err := q.GetRecipient(ctx, store.GetRecipientParams{BusinessID: businessID, ID: recipientID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && rec.CampaignID != campaignID) {
			return api.ErrNotFound.WithDetail("Penerima tidak ditemukan.")
		}
		if err != nil {
			return fmt.Errorf("get recipient: %w", err)
		}
		now := s.now()
		if camp.Status == api.CampaignSending {
			if _, err := q.MarkRecipientSent(ctx, store.MarkRecipientSentParams{BusinessID: businessID, ID: recipientID, At: &now}); err != nil {
				return fmt.Errorf("mark sent: %w", err)
			}
		}
		if err := s.finishCampaigns(ctx, q, businessID, now); err != nil {
			return err
		}
		out, err = s.oneRecipient(ctx, q, businessID, campaignID, recipientID)
		return err
	})
	return out, err
}

// oneRecipient reads a single recipient row as the API shows it (no link).
func (s *Service) oneRecipient(ctx context.Context, q *store.Queries, businessID, campaignID, id uuid.UUID) (api.Recipient, error) {
	r, err := q.RecipientView(ctx, store.RecipientViewParams{BusinessID: businessID, CampaignID: campaignID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Recipient{}, api.ErrNotFound.WithDetail("Penerima tidak ditemukan.")
	}
	if err != nil {
		return api.Recipient{}, fmt.Errorf("recipient: %w", err)
	}
	return api.Recipient{
		ID: r.ID, CustomerID: r.CustomerID, CustomerName: r.CustomerName, Status: r.Status, SkipReason: textPtr(r.SkipReason),
		ErrorCode: textPtr(r.ErrorCode), SentAt: r.SentAt, DeliveredAt: r.DeliveredAt, ReadAt: r.ReadAt, FailedAt: r.FailedAt, CreatedAt: r.CreatedAt,
	}, nil
}

// RecipientLink implements api.Service: one recipient with its wa.me link made from the consent as it is right now.
// The owner's screen calls it when the link is tapped, so a customer who stopped after the list was read gets no
// link (the list link can be stale; the server cannot stop wa.me, but it can refuse to hand out the text).
func (s *Service) RecipientLink(ctx context.Context, businessID, campaignID, recipientID uuid.UUID) (api.Recipient, error) {
	var out api.Recipient
	err := s.tx(ctx, businessID, false, func(ctx context.Context, q *store.Queries) error {
		camp, err := q.GetCampaign(ctx, store.GetCampaignParams{BusinessID: businessID, ID: campaignID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Kampanye tidak ditemukan.")
		}
		if err != nil {
			return fmt.Errorf("get campaign: %w", err)
		}
		r, err := q.RecipientForLink(ctx, store.RecipientForLinkParams{BusinessID: businessID, CampaignID: campaignID, ID: recipientID})
		if errors.Is(err, pgx.ErrNoRows) {
			return api.ErrNotFound.WithDetail("Penerima tidak ditemukan.")
		}
		if err != nil {
			return fmt.Errorf("recipient for link: %w", err)
		}
		out = api.Recipient{
			ID: r.ID, CustomerID: r.CustomerID, CustomerName: r.CustomerName, Status: r.Status, SkipReason: textPtr(r.SkipReason),
			ErrorCode: textPtr(r.ErrorCode), SentAt: r.SentAt, DeliveredAt: r.DeliveredAt, ReadAt: r.ReadAt, FailedAt: r.FailedAt, CreatedAt: r.CreatedAt,
		}
		if camp.Mode == api.ModeManual && camp.Status == api.CampaignSending && r.Status == api.RecipientPending && r.OptedIn {
			if p := waPhone(r.Phone.String); p != "" {
				set, err := readSettings(ctx, q, businessID)
				if err != nil {
					return err
				}
				bizName, err := q.BusinessName(ctx, businessID)
				if err != nil {
					return fmt.Errorf("business name: %w", err)
				}
				l := waLink(p, finalText(camp.Body, set.Footer, r.CustomerName, bizName, s.tokenURL(businessID, r.CustomerID)))
				out.WaLink = &l
			}
		}
		return nil
	})
	return out, err
}
