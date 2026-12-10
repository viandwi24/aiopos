package broadcast

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"pos/api/internal/modules/broadcast/api"
	"pos/api/internal/modules/broadcast/provider"
	"pos/api/internal/modules/broadcast/store"
)

// WorkerJob is the name of the job on internal/platform/jobs.
const WorkerJob = "broadcast.send"

// RunWorker is one pass of the job: for every business whose module is on and that has a due scheduled campaign or
// a sending one in mock mode, make the recipients of what is due and send up to SendPerRun per campaign. It
// returns how many messages it handed to the provider. Two workers at once do no harm: recipients are unique per
// (campaign, customer) and a batch is claimed with FOR UPDATE SKIP LOCKED.
func (s *Service) RunWorker(ctx context.Context) (int, error) {
	if s.opt.Provider == nil {
		return 0, nil
	}
	var businesses []uuid.UUID
	err := s.run.ScanBusinessesTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select scan_business_ids()`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			businesses = append(businesses, id)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, fmt.Errorf("broadcast scan businesses: %w", err)
	}
	total := 0
	var firstErr error
	for _, b := range businesses {
		n, err := s.workBusiness(ctx, b)
		total += n
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("broadcast business %s: %w", b, err)
		}
	}
	return total, firstErr
}

func (s *Service) workBusiness(ctx context.Context, businessID uuid.UUID) (int, error) {
	sent := 0
	err := s.tx(ctx, businessID, true, func(ctx context.Context, q *store.Queries) error {
		now := s.now()
		ids, err := q.DueCampaigns(ctx, store.DueCampaignsParams{BusinessID: businessID, Now: now})
		if err != nil {
			return fmt.Errorf("due campaigns: %w", err)
		}
		for _, id := range ids {
			n, err := s.workCampaign(ctx, q, businessID, id)
			if err != nil {
				return err
			}
			sent += n
		}
		if len(ids) > 0 {
			if err := s.finishCampaigns(ctx, q, businessID, now); err != nil {
				return err
			}
		}
		return nil
	})
	if isCode(err, api.ErrNotActive.Code()) {
		return 0, nil // a business that switched the module off is simply not worked
	}
	return sent, err
}

func (s *Service) workCampaign(ctx context.Context, q *store.Queries, businessID, id uuid.UUID) (int, error) {
	c, err := q.LockCampaign(ctx, store.LockCampaignParams{BusinessID: businessID, ID: id})
	if err != nil {
		return 0, fmt.Errorf("lock campaign: %w", err)
	}
	now := s.now()
	if c.Status == api.CampaignScheduled {
		if c.ScheduledAt == nil || c.ScheduledAt.After(now) {
			return 0, nil
		}
		n, err := s.materialize(ctx, q, businessID, id, decodeSegment(c.Segment))
		if isCode(err, api.ErrInvalid.Code()) {
			// The segment grew past the limit since it was scheduled: cancel it rather than retry every pass.
			return 0, q.SetCampaignStatus(ctx, store.SetCampaignStatusParams{BusinessID: businessID, ID: id, Status: api.CampaignCancelled, At: &now})
		}
		if err != nil {
			return 0, err
		}
		next := api.CampaignSending
		if n == 0 {
			next = api.CampaignDone // nobody opted in by the time it was due: nothing to send, nothing to retry
		}
		if err := q.SetCampaignStatus(ctx, store.SetCampaignStatusParams{BusinessID: businessID, ID: id, Status: next, At: &now}); err != nil {
			return 0, fmt.Errorf("start scheduled campaign: %w", err)
		}
	} else if c.Status != api.CampaignSending {
		return 0, nil
	}
	set, err := readSettings(ctx, q, businessID)
	if err != nil {
		return 0, err
	}
	bizName, err := q.BusinessName(ctx, businessID)
	if err != nil {
		return 0, fmt.Errorf("business name: %w", err)
	}
	batch, err := q.ClaimPending(ctx, store.ClaimPendingParams{BusinessID: businessID, CampaignID: id, MaxRows: SendPerRun})
	if err != nil {
		return 0, fmt.Errorf("claim pending: %w", err)
	}
	sent := 0
	for _, r := range batch {
		// Consent is checked again at the moment of sending (spec, principle 1), for the phone the customer has now.
		if r.Archived {
			if _, err := q.MarkRecipientSkipped(ctx, store.MarkRecipientSkippedParams{BusinessID: businessID, ID: r.ID, SkipReason: pgText(api.SkipArchived)}); err != nil {
				return sent, err
			}
			continue
		}
		if r.Consent != api.StatusOptedIn {
			reason := api.SkipNoConsent
			if r.Consent == api.StatusOptedOut {
				reason = api.SkipOptedOut
			}
			if _, err := q.MarkRecipientSkipped(ctx, store.MarkRecipientSkippedParams{BusinessID: businessID, ID: r.ID, SkipReason: pgText(reason)}); err != nil {
				return sent, err
			}
			continue
		}
		phone := waPhone(r.Phone.String)
		if phone == "" {
			if _, err := q.MarkRecipientSkipped(ctx, store.MarkRecipientSkippedParams{BusinessID: businessID, ID: r.ID, SkipReason: pgText(api.SkipNoPhone)}); err != nil {
				return sent, err
			}
			continue
		}
		text := finalText(c.Body, set.Footer, r.CustomerName, bizName, s.tokenURL(businessID, r.CustomerID))
		// The mock does no I/O, so calling it inside the transaction is safe. A real provider must not be called
		// here: split the pass into claim, send and record (docs/specs/modules/crm-broadcast.md).
		ref, err := s.opt.Provider.Send(ctx, provider.Message{RecipientID: r.ID.String(), Phone: phone, Text: text})
		at := s.now()
		if err != nil {
			if _, err := q.MarkRecipientFailed(ctx, store.MarkRecipientFailedParams{BusinessID: businessID, ID: r.ID, ErrorCode: pgText("send_failed"), At: &at}); err != nil {
				return sent, err
			}
			continue
		}
		if _, err := q.MarkRecipientSent(ctx, store.MarkRecipientSentParams{BusinessID: businessID, ID: r.ID, ProviderRef: pgText(ref), At: &at}); err != nil {
			return sent, err
		}
		sent++
	}
	return sent, nil
}
